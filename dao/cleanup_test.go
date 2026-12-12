package dao

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// execFile は SQL ファイルを1文ずつ流す（行頭が -- の行は飛ばし、; で区切る）。
func execFile(t *testing.T, db *sql.DB, path string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "--") {
			lines = append(lines, l)
		}
	}
	for _, q := range strings.Split(strings.Join(lines, "\n"), ";") {
		if strings.TrimSpace(q) == "" {
			continue
		}
		rows, err := db.Query(q)
		if err != nil {
			t.Fatalf("%s: %v\n%s", filepath.Base(path), err, q)
		}
		rows.Close()
	}
}

// 本物の MySQL で、マイグレーションを全部流した DB に sql/ops/cleanup_sectest.sql を流し、
// テスト用の人とその商品などだけが消え、本物の人・商品は残ることを確かめる（TEST_MYSQL_DSN があるときだけ）。
func TestCleanupSectest(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が無いので飛ばす")
	}
	if !strings.Contains(dsn, "/test?") {
		t.Fatal("表を作り直すテストなので、DB 名は test に限る（本番に向けない）")
	}
	db, err := sql.Open("mysql", dsn+"&multiStatements=false")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	db.Exec("SET FOREIGN_KEY_CHECKS = 0")
	for _, tbl := range []string{"message_drafts", "agent_logs", "agent_settings", "connections", "ratings", "profile_views", "member_profiles", "feed_post_likes", "feed_post_views", "feed_pitches", "feed_posts", "agent_tokens", "ai_calls", "conversation_reads", "likes", "garden_spots", "messages", "conversations", "purchases", "item", "images", "users", "user"} {
		if _, err := db.Exec("DROP TABLE IF EXISTS " + tbl); err != nil {
			t.Fatal(err)
		}
	}
	db.Exec("SET FOREIGN_KEY_CHECKS = 1")
	files, _ := filepath.Glob("../sql/0*.sql")
	execFile(t, db, "../sql/schema.sql")
	for _, f := range files {
		execFile(t, db, f)
	}

	const (
		real  = "R0000000000000000000000001"
		admin = "A0000000000000000000000001"
		test1 = "T0000000000000000000000001"
		test2 = "T0000000000000000000000002" // 表示名では拾えない（UID で足す想定。ここでは足さない＝残る）
	)
	seed := []string{
		`INSERT INTO users (id, firebase_uid, display_name, role, created_at) VALUES
		  ('` + real + `','f-real','本物の人','member',NOW()),
		  ('` + admin + `','f-admin','sectest 管理者','admin',NOW()),
		  ('` + test1 + `','f-t1','sectest.ota.a','member',NOW()),
		  ('` + test2 + `','f-t2','テスト2','member',NOW())`,
		`INSERT INTO images (id, owner_id, content_type, data, created_at) VALUES
		  ('IMGT000000000000000000001','` + test1 + `','image/png','x',NOW()),
		  ('IMGT000000000000000000002','` + test1 + `','image/png','x',NOW()),
		  ('IMGR000000000000000000001','` + real + `','image/png','x',NOW())`,
		`INSERT INTO item (id, title, price, status, seller_id, photo_image_id, created_at) VALUES
		  ('ITR00000000000000000000001','本物の本',1000,'sold','` + real + `','IMGR000000000000000000001',NOW()),
		  ('ITT00000000000000000000001','<script>',1000,'sold','` + test1 + `','IMGT000000000000000000001',NOW()),
		  ('ITX00000000000000000000001','sectest の商品',1000,'on_sale','` + real + `',NULL,NOW())`,
		// テスト用の人が本物の商品を買い、模型を保存した／本物の人がテスト用の商品を買った
		`UPDATE item SET figure_image_id = 'IMGT000000000000000000002' WHERE id = 'ITR00000000000000000000001'`,
		`INSERT INTO purchases (id, item_id, buyer_id, price, created_at) VALUES
		  ('P1000000000000000000000001','ITR00000000000000000000001','` + test1 + `',1000,NOW()),
		  ('P2000000000000000000000002','ITT00000000000000000000001','` + real + `',1000,NOW())`,
		`INSERT INTO conversations (id, item_id, buyer_id, created_at) VALUES
		  ('C1000000000000000000000001','ITR00000000000000000000001','` + test1 + `',NOW()),
		  ('C2000000000000000000000002','ITT00000000000000000000001','` + real + `',NOW())`,
		`INSERT INTO messages (id, conversation_id, sender_id, body, created_at) VALUES
		  ('M1000000000000000000000001','C1000000000000000000000001','` + test1 + `','hi',NOW()),
		  ('M1000000000000000000000002','C1000000000000000000000001','` + real + `','hi',NOW()),
		  ('M2000000000000000000000001','C2000000000000000000000002','` + real + `','hi',NOW())`,
		`INSERT INTO conversation_reads VALUES ('` + real + `','C1000000000000000000000001','M1000000000000000000000002',NOW())`,
		`INSERT INTO likes VALUES ('` + test1 + `','ITR00000000000000000000001',NOW()),('` + real + `','ITT00000000000000000000001',NOW())`,
		`INSERT INTO garden_spots VALUES ('` + real + `','ITT00000000000000000000001',0,0,NOW())`,
		`INSERT INTO ai_calls (user_id, kind, created_at) VALUES ('` + test1 + `','figure',NOW()),('` + real + `','figure',NOW())`,
		// 営業フィード：本物の人の欲しいもの（残る）にテスト用の人が営業／テスト用の人の欲しいものに本物の人が営業（投稿ごと消える）
		`INSERT INTO feed_posts (id, author_id, kind, body, item_id, via, created_at) VALUES
		  ('FPR0000000000000000000001','` + real + `','want','本がほしい',NULL,'human',NOW()),
		  ('FPT0000000000000000000001','` + test1 + `','want','x',NULL,'muse',NOW()),
		  ('FPX0000000000000000000001','` + real + `','offer','sectest の商品',` + "'ITX00000000000000000000001'" + `,'human',NOW())`,
		`INSERT INTO feed_pitches (id, post_id, author_id, item_id, body, via, created_at) VALUES
		  ('PTT0000000000000000000001','FPR0000000000000000000001','` + test1 + `','ITT00000000000000000000001','x','muse',NOW()),
		  ('PTR0000000000000000000001','FPT0000000000000000000001','` + real + `','ITR00000000000000000000001','x','human',NOW())`,
		`INSERT INTO agent_tokens (user_id, token_hash, created_at) VALUES ('` + test1 + `','` + strings.Repeat("a", 64) + `',NOW()),('` + real + `','` + strings.Repeat("b", 64) + `',NOW())`,
		// LinkMatch（sql/012）：テスト用の人がどの新しい表にも行を持つ。本物の人どうしの行（FPR への閲覧・いいねなど）は残る
		`INSERT INTO users (id, firebase_uid, display_name, role, created_at) VALUES ('R0000000000000000000000002','f-real2','本物の人2','member',NOW())`,
		`INSERT INTO feed_post_views (post_id, viewer_id, day) VALUES
		  ('FPR0000000000000000000001','` + test1 + `','2026-12-12'),
		  ('FPT0000000000000000000001','` + real + `','2026-12-12'),
		  ('FPR0000000000000000000001','R0000000000000000000000002','2026-12-12')`,
		`INSERT INTO feed_post_likes (post_id, user_id, created_at) VALUES
		  ('FPR0000000000000000000001','` + test1 + `',NOW()),
		  ('FPX0000000000000000000001','` + real + `',NOW()),
		  ('FPR0000000000000000000001','R0000000000000000000000002',NOW())`,
		`INSERT INTO member_profiles (user_id, headline, bio, updated_at) VALUES ('` + test1 + `','x','x',NOW()),('` + real + `','本物','',NOW())`,
		`INSERT INTO profile_views (member_id, viewer_id, day) VALUES
		  ('` + test1 + `','` + real + `','2026-12-12'),('` + real + `','` + test1 + `','2026-12-12'),('` + real + `','R0000000000000000000000002','2026-12-12')`,
		`INSERT INTO ratings (item_id, rater_id, ratee_id, stars, comment, created_at) VALUES
		  ('ITR00000000000000000000001','` + test1 + `','` + real + `',5,'',NOW()),
		  ('ITT00000000000000000000001','` + real + `','` + test1 + `',1,'',NOW())`,
		`INSERT INTO connections (requester_id, addressee_id, status, created_at) VALUES
		  ('` + test1 + `','` + real + `','pending',NOW()),('` + real + `','R0000000000000000000000002','accepted',NOW())`,
		`INSERT INTO agent_settings (user_id, updated_at) VALUES ('` + test1 + `',NOW()),('` + real + `',NOW())`,
		`INSERT INTO agent_logs (id, user_id, action, summary, target_id, created_at) VALUES
		  ('LGT0000000000000000000001','` + test1 + `','post','x','',NOW()),('LGR0000000000000000000001','` + real + `','post','x','',NOW())`,
		`INSERT INTO message_drafts (id, conversation_id, user_id, body, via, status, created_at) VALUES
		  ('DRT0000000000000000000001','C1000000000000000000000001','` + test1 + `','x','muse','open',NOW()),
		  ('DRR0000000000000000000001','C1000000000000000000000001','` + real + `','x','gemini','open',NOW()),
		  ('DRR0000000000000000000002','C2000000000000000000000002','` + real + `','x','muse','open',NOW())`,
	}
	for _, q := range seed {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err, q)
		}
	}

	execFile(t, db, "../sql/ops/cleanup_sectest.sql")

	count := func(q string) int {
		var n int
		if err := db.QueryRow(q).Scan(&n); err != nil {
			t.Fatal(q, err)
		}
		return n
	}
	checks := map[string]int{
		"SELECT COUNT(*) FROM users WHERE id = '" + test1 + "'":                                                                0,
		"SELECT COUNT(*) FROM users WHERE id IN ('" + real + "','" + admin + "','" + test2 + "','R0000000000000000000000002')": 4, // 管理者は表示名に sectest があっても残す
		"SELECT COUNT(*) FROM item WHERE id = 'ITR00000000000000000000001' AND status = 'on_sale' AND figure_image_id IS NULL": 1,
		"SELECT COUNT(*) FROM item WHERE id IN ('ITT00000000000000000000001','ITX00000000000000000000001')":                    0,
		"SELECT COUNT(*) FROM images":             1,
		"SELECT COUNT(*) FROM purchases":          0,
		"SELECT COUNT(*) FROM conversations":      0,
		"SELECT COUNT(*) FROM messages":           0,
		"SELECT COUNT(*) FROM conversation_reads": 0,
		"SELECT COUNT(*) FROM likes":              0,
		"SELECT COUNT(*) FROM garden_spots":       0,
		"SELECT COUNT(*) FROM ai_calls":           1,
		"SELECT COUNT(*) FROM feed_posts":         1,
		"SELECT COUNT(*) FROM feed_pitches":       0,
		"SELECT COUNT(*) FROM agent_tokens":       1,
		"SELECT COUNT(*) FROM feed_post_views":    1, // 本物の人2 → 本物の投稿
		"SELECT COUNT(*) FROM feed_post_likes":    1,
		"SELECT COUNT(*) FROM member_profiles":    1,
		"SELECT COUNT(*) FROM profile_views":      1,
		"SELECT COUNT(*) FROM ratings":            0,
		"SELECT COUNT(*) FROM connections":        1, // 本物の人どうし
		"SELECT COUNT(*) FROM agent_settings":     1,
		"SELECT COUNT(*) FROM agent_logs":         1,
		"SELECT COUNT(*) FROM message_drafts":     0,
		"SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name LIKE '!_cleanup%' ESCAPE '!'": 0,
	}
	for q, want := range checks {
		if got := count(q); got != want {
			t.Errorf("%s → %d（%d のはず）", q, got, want)
		}
	}
}
