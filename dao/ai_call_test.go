package dao

import (
	"database/sql"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"hackathon-backend/usecase"
)

// 本物の MySQL で ai_calls の数え方を確かめる（TEST_MYSQL_DSN があるときだけ。CI では MySQL を立てて流す）。
func TestAICallDaoTake(t *testing.T) {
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
	db.SetMaxOpenConns(1) // SET FOREIGN_KEY_CHECKS を同じ接続で効かせる
	for _, q := range []string{
		"SET FOREIGN_KEY_CHECKS = 0", // ほかのテストが残した表（users を参照する）があっても作り直せるように
		"DROP TABLE IF EXISTS ai_calls",
		"DROP TABLE IF EXISTS users",
		"SET FOREIGN_KEY_CHECKS = 1",
		`CREATE TABLE users (id CHAR(26) NOT NULL PRIMARY KEY, firebase_uid VARCHAR(128) NOT NULL UNIQUE,
		  display_name VARCHAR(50) NOT NULL, created_at DATETIME NOT NULL) DEFAULT CHARSET = utf8mb4`,
		"INSERT INTO users VALUES ('U1000000000000000000000001','f1','a',NOW()),('U2000000000000000000000002','f2','b',NOW())",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	if err := EnsureAICalls(db); err != nil {
		t.Fatal(err)
	}
	if err := EnsureAICalls(db); err != nil { // 2回目も通る
		t.Fatal(err)
	}
	d := &AICallDao{DB: db}
	u1, u2 := "U1000000000000000000000001", "U2000000000000000000000002"
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.Local)

	// 同じ人が同時に20回来ても、通るのはちょうど上限まで（2台のサーバーから同時に来ても同じ）
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := d.Take(u1, usecase.FigureKind, now, usecase.FigureWindows)
			if err != nil {
				t.Error(err)
				return
			}
			if got {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != usecase.FigureShortMax {
		t.Fatalf("同時に20回 → 通ったのは %d 回（%d のはず）", ok, usecase.FigureShortMax)
	}
	// 別の人は別に数える
	if got, err := d.Take(u2, usecase.FigureKind, now, usecase.FigureWindows); err != nil || !got {
		t.Fatalf("別の人: %v %v", got, err)
	}
	// 10分たてばまた使える
	later := now.Add(usecase.FigureShortWindow + time.Second)
	if got, err := d.Take(u1, usecase.FigureKind, later, usecase.FigureWindows); err != nil || !got {
		t.Fatalf("10分後: %v %v", got, err)
	}
	// 1日の上限
	n := 0
	for i := 0; i < 100; i++ {
		later = later.Add(usecase.FigureShortWindow / usecase.FigureShortMax)
		if got, _ := d.Take(u1, usecase.FigureKind, later, usecase.FigureWindows); got {
			n++
		}
	}
	var total int
	db.QueryRow("SELECT COUNT(*) FROM ai_calls WHERE user_id = ?", u1).Scan(&total)
	if total != usecase.FigureDayMax {
		t.Fatalf("1日の記録は %d 件（%d のはず）", total, usecase.FigureDayMax)
	}
	// 48時間より古い記録は消える
	if _, err := d.Take(u1, usecase.FigureKind, now.Add(72*time.Hour), usecase.FigureWindows); err != nil {
		t.Fatal(err)
	}
	db.QueryRow("SELECT COUNT(*) FROM ai_calls WHERE user_id = ?", u1).Scan(&total)
	if total != 1 {
		t.Fatalf("古い記録が残っている: %d", total)
	}
}
