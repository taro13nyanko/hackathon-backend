package dao

import (
	"database/sql"
	"os"
	"strings"
	"testing"
)

// LowerPrice は「出品者・出品中・今より安い」のときだけ1行変える。
func TestItemLowerPrice(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が無いので飛ばす")
	}
	if !strings.Contains(dsn, "/test?") {
		t.Fatal("表を作り直すテストなので、DB 名は test に限る（本番に向けない）")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, q := range []string{
		"SET FOREIGN_KEY_CHECKS = 0",
		"DROP TABLE IF EXISTS item",
		"SET FOREIGN_KEY_CHECKS = 1",
		`CREATE TABLE item (id CHAR(26) NOT NULL PRIMARY KEY, title VARCHAR(40) NOT NULL, price INT NOT NULL,
		  status VARCHAR(16) NOT NULL DEFAULT 'on_sale', seller_id CHAR(26) NULL, created_at DATETIME NOT NULL) DEFAULT CHARSET = utf8mb4`,
		`INSERT INTO item (id, title, price, status, seller_id, created_at) VALUES
		  ('A', 'ライト', 1500, 'on_sale', 'U1', NOW()), ('B', '皿', 900, 'sold', 'U1', NOW())`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	d := &ItemDao{DB: db}
	price := func(id string) int {
		var p int
		if err := db.QueryRow("SELECT price FROM item WHERE id = ?", id).Scan(&p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	cases := []struct {
		name, id, seller string
		price            int
		want             bool
		after            int
	}{
		{"他人", "A", "U2", 1000, false, 1500},
		{"同じ値段", "A", "U1", 1500, false, 1500},
		{"値上げ", "A", "U1", 2000, false, 1500},
		{"売り切れ", "B", "U1", 500, false, 900},
		{"値下げ", "A", "U1", 1200, true, 1200},
	}
	for _, c := range cases {
		ok, err := d.LowerPrice(c.id, c.seller, c.price)
		if err != nil || ok != c.want || price(c.id) != c.after {
			t.Errorf("%s: ok=%v err=%v 値段=%d（%v・%d のはず）", c.name, ok, err, price(c.id), c.want, c.after)
		}
	}
}
