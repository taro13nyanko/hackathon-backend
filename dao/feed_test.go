package dao

import (
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"hackathon-backend/model"
)

// 本物の MySQL で営業フィードの表と SQL を確かめる（TEST_MYSQL_DSN があるときだけ。CI では MySQL を立てて流す）。
func TestFeedDao(t *testing.T) {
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
		"SET FOREIGN_KEY_CHECKS = 0",
		"DROP TABLE IF EXISTS feed_pitches",
		"DROP TABLE IF EXISTS feed_posts",
		"DROP TABLE IF EXISTS agent_tokens",
		"DROP TABLE IF EXISTS purchases",
		"DROP TABLE IF EXISTS item",
		"DROP TABLE IF EXISTS users",
		"SET FOREIGN_KEY_CHECKS = 1",
		`CREATE TABLE users (id CHAR(26) NOT NULL PRIMARY KEY, firebase_uid VARCHAR(128) NOT NULL UNIQUE,
		  display_name VARCHAR(50) NOT NULL, role VARCHAR(16) NOT NULL DEFAULT 'member', created_at DATETIME NOT NULL) DEFAULT CHARSET = utf8mb4`,
		`CREATE TABLE item (id CHAR(26) NOT NULL PRIMARY KEY, title VARCHAR(40) NOT NULL, description VARCHAR(1000) NOT NULL DEFAULT '',
		  price INT NOT NULL, status VARCHAR(16) NOT NULL DEFAULT 'on_sale', seller_id CHAR(26) NULL,
		  photo_image_id CHAR(26) NULL, figure_image_id CHAR(26) NULL, figure_caption VARCHAR(200) NOT NULL DEFAULT '',
		  figure_json MEDIUMTEXT NULL, moderation_status VARCHAR(16) NOT NULL DEFAULT 'ok', moderation_reason VARCHAR(500) NULL,
		  created_at DATETIME NOT NULL, CONSTRAINT fk_item_seller FOREIGN KEY (seller_id) REFERENCES users (id)) DEFAULT CHARSET = utf8mb4`,
		`CREATE TABLE purchases (id CHAR(26) NOT NULL PRIMARY KEY, item_id CHAR(26) NOT NULL UNIQUE, buyer_id CHAR(26) NOT NULL,
		  price INT NOT NULL, created_at DATETIME NOT NULL) DEFAULT CHARSET = utf8mb4`,
		"INSERT INTO users (id, firebase_uid, display_name, created_at) VALUES ('U1000000000000000000000001','f1','太田',NOW()),('U2000000000000000000000002','f2','佐藤',NOW())",
		`INSERT INTO item (id, title, price, status, seller_id, figure_json, moderation_status, created_at) VALUES
		  ('I1000000000000000000000001','ライト',1500,'on_sale','U1000000000000000000000001','{"parts":[]}','ok',NOW()),
		  ('I2000000000000000000000002','皿',900,'sold','U1000000000000000000000001',NULL,'ok',NOW()),
		  ('I3000000000000000000000003','隠し',900,'on_sale','U1000000000000000000000001',NULL,'hidden',NOW())`,
		"INSERT INTO purchases VALUES ('P1000000000000000000000001','I2000000000000000000000002','U2000000000000000000000002',900,NOW())",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	if err := EnsureFeed(db); err != nil {
		t.Fatal(err)
	}
	if err := EnsureFeed(db); err != nil { // 2回目も通る
		t.Fatal(err)
	}
	d := &FeedDao{DB: db}
	u1 := model.Seller{Id: "U1000000000000000000000001", DisplayName: "太田"}
	u2 := model.Seller{Id: "U2000000000000000000000002", DisplayName: "佐藤"}
	at := time.Date(2026, 12, 12, 10, 0, 0, 0, time.Local)

	want := model.NewFeedPost(model.FeedWant, "ライトを探しています", u2, nil, model.ViaMuse, at)
	offer := model.NewFeedPost(model.FeedOffer, "ライトを出品", u1, &model.ItemCard{Id: "I1000000000000000000000001"}, model.ViaHuman, at.Add(time.Second))
	hiddenOffer := model.NewFeedPost(model.FeedOffer, "隠し", u1, &model.ItemCard{Id: "I3000000000000000000000003"}, model.ViaHuman, at.Add(2*time.Second))
	for _, p := range []model.FeedPost{want, offer, hiddenOffer} {
		if err := d.InsertPost(p); err != nil {
			t.Fatal(err)
		}
	}
	pitch := model.NewPitch(want.Id, "どうですか", u1, model.ItemCard{Id: "I1000000000000000000000001"}, model.ViaMuse, at)
	if err := d.InsertPitch(pitch); err != nil {
		t.Fatal(err)
	}
	again := model.NewPitch(want.Id, "もう一度", u1, model.ItemCard{Id: "I1000000000000000000000001"}, model.ViaHuman, at)
	if err := d.InsertPitch(again); !errors.Is(err, model.ErrPitchExists) {
		t.Fatalf("同じ投稿に同じ商品: %v", err)
	}
	hiddenPitch := model.NewPitch(want.Id, "隠し", u1, model.ItemCard{Id: "I3000000000000000000000003"}, model.ViaHuman, at)
	if err := d.InsertPitch(hiddenPitch); err != nil {
		t.Fatal(err)
	}

	posts, err := d.ListPosts(model.FeedQuery{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(posts) != 2 || posts[0].Id != offer.Id || posts[1].Id != want.Id {
		t.Fatalf("新しい順・非公開の商品の offer は出さない: %+v", posts)
	}
	if posts[0].Item == nil || posts[0].Item.Title != "ライト" || posts[0].Item.Price != 1500 || !posts[0].Item.HasFigure {
		t.Fatalf("offer の商品: %+v", posts[0].Item)
	}
	if posts[1].Item != nil || posts[1].Via != model.ViaMuse || posts[1].Author.DisplayName != "佐藤" {
		t.Fatalf("want: %+v", posts[1])
	}
	if p, _ := d.ListPosts(model.FeedQuery{Before: offer.Id, Limit: 10}); len(p) != 1 || p[0].Id != want.Id {
		t.Fatalf("before: %+v", p)
	}
	if p, _ := d.ListPosts(model.FeedQuery{Kind: model.FeedWant, AuthorId: u2.Id, Limit: 10}); len(p) != 1 {
		t.Fatalf("kind+author: %+v", p)
	}
	if _, err := d.FindPost(hiddenOffer.Id); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("非公開の商品の offer: %v", err)
	}
	if p, err := d.FindPost(want.Id); err != nil || p.Body != "ライトを探しています" {
		t.Fatal(p, err)
	}

	byPost, err := d.ListPitches([]string{want.Id, offer.Id})
	if err != nil {
		t.Fatal(err)
	}
	if ps := byPost[want.Id]; len(ps) != 1 || ps[0].Item.Title != "ライト" || !ps[0].Item.HasFigure || ps[0].Author.DisplayName != "太田" || ps[0].Via != model.ViaMuse {
		t.Fatalf("営業（非公開の商品は除く）: %+v", ps)
	}
	if m, _ := d.ListPitches(nil); len(m) != 0 {
		t.Fatal("空")
	}

	if s, err := d.FindMember(u1.Id); err != nil || s.DisplayName != "太田" {
		t.Fatal(s, err)
	}
	if _, err := d.FindMember("nope"); !errors.Is(err, model.ErrNotFound) {
		t.Fatal(err)
	}
	if sold, bought, err := d.CountTrades(u1.Id); err != nil || sold != 1 || bought != 0 {
		t.Fatal(sold, bought, err)
	}
	if sold, bought, err := d.CountTrades(u2.Id); err != nil || sold != 0 || bought != 1 {
		t.Fatal(sold, bought, err)
	}

	// トークン：置き換え・照合・最後に使った時刻・削除
	if st, err := d.TokenStatus(u1.Id); err != nil || st.Connected {
		t.Fatal(st, err)
	}
	if err := d.SaveToken(u1.Id, strings.Repeat("a", 64), at); err != nil {
		t.Fatal(err)
	}
	if err := d.SaveToken(u1.Id, strings.Repeat("b", 64), at); err != nil {
		t.Fatal(err)
	}
	if _, err := d.MemberByTokenHash(strings.Repeat("a", 64), at); !errors.Is(err, model.ErrNotFound) {
		t.Fatal("置き換えた古いハッシュは使えない", err)
	}
	m, err := d.MemberByTokenHash(strings.Repeat("b", 64), at.Add(time.Hour))
	if err != nil || m.Id != u1.Id || m.Role != "member" {
		t.Fatal(m, err)
	}
	st, err := d.TokenStatus(u1.Id)
	if err != nil || !st.Connected || st.LastUsedAt == nil || !st.LastUsedAt.Equal(at.Add(time.Hour)) {
		t.Fatalf("最後に使った時刻: %+v %v", st, err)
	}
	if err := d.DeleteToken(u1.Id); err != nil {
		t.Fatal(err)
	}
	if _, err := d.MemberByTokenHash(strings.Repeat("b", 64), at); !errors.Is(err, model.ErrNotFound) {
		t.Fatal(err)
	}
}
