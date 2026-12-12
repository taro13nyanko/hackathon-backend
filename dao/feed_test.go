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
		"DROP TABLE IF EXISTS message_drafts",
		"DROP TABLE IF EXISTS agent_logs",
		"DROP TABLE IF EXISTS agent_settings",
		"DROP TABLE IF EXISTS connections",
		"DROP TABLE IF EXISTS ratings",
		"DROP TABLE IF EXISTS profile_views",
		"DROP TABLE IF EXISTS member_profiles",
		"DROP TABLE IF EXISTS feed_post_likes",
		"DROP TABLE IF EXISTS feed_post_views",
		"DROP TABLE IF EXISTS messages",
		"DROP TABLE IF EXISTS conversations",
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
		  figure_json MEDIUMTEXT NULL, moderation_status VARCHAR(16) NOT NULL DEFAULT 'ok', moderation_reason VARCHAR(300) NOT NULL DEFAULT '',
		  created_at DATETIME NOT NULL, CONSTRAINT fk_item_seller FOREIGN KEY (seller_id) REFERENCES users (id)) DEFAULT CHARSET = utf8mb4`,
		`CREATE TABLE purchases (id CHAR(26) NOT NULL PRIMARY KEY, item_id CHAR(26) NOT NULL UNIQUE, buyer_id CHAR(26) NOT NULL,
		  price INT NOT NULL, created_at DATETIME NOT NULL) DEFAULT CHARSET = utf8mb4`,
		"INSERT INTO users (id, firebase_uid, display_name, created_at) VALUES ('U1000000000000000000000001','f1','太田',NOW()),('U2000000000000000000000002','f2','佐藤',NOW())",
		`INSERT INTO item (id, title, price, status, seller_id, figure_json, moderation_status, created_at) VALUES
		  ('I1000000000000000000000001','ライト',1500,'on_sale','U1000000000000000000000001','{"parts":[]}','ok',NOW()),
		  ('I2000000000000000000000002','皿',900,'sold','U1000000000000000000000001',NULL,'ok',NOW()),
		  ('I3000000000000000000000003','隠し',900,'on_sale','U1000000000000000000000001',NULL,'hidden',NOW())`,
		"INSERT INTO purchases VALUES ('P1000000000000000000000001','I2000000000000000000000002','U2000000000000000000000002',900,NOW())",
		`CREATE TABLE conversations (id CHAR(26) NOT NULL PRIMARY KEY, item_id CHAR(26) NOT NULL, buyer_id CHAR(26) NOT NULL,
		  created_at DATETIME NOT NULL) DEFAULT CHARSET = utf8mb4`,
		`CREATE TABLE messages (id CHAR(26) NOT NULL PRIMARY KEY, conversation_id CHAR(26) NOT NULL, sender_id CHAR(26) NOT NULL,
		  body VARCHAR(1000) NOT NULL, created_at DATETIME NOT NULL) DEFAULT CHARSET = utf8mb4`,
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
	for i := 0; i < 2; i++ { // 列の追加は2回目に 1060（Duplicate column）になるが、無視して通る
		if err := EnsureLinkMatch(db); err != nil {
			t.Fatal(i, err)
		}
		if err := EnsureAIAgent(db); err != nil { // 1060・1061 を無視して2回目も通る
			t.Fatal(i, err)
		}
	}
	d := &FeedDao{DB: db}
	u1 := model.Seller{Id: "U1000000000000000000000001", DisplayName: "太田"}
	u2 := model.Seller{Id: "U2000000000000000000000002", DisplayName: "佐藤"}
	at := time.Date(2026, 12, 12, 10, 0, 0, 0, time.Local)

	want := model.NewFeedPost(model.FeedWant, "ライトを探しています", u2, nil, model.ViaMuse, at)
	want.Place, want.Budget, want.Tags = "駒場", 2000, []string{"照明<A>", "研究室"}
	offer := model.NewFeedPost(model.FeedOffer, "ライトを出品", u1, &model.ItemCard{Id: "I1000000000000000000000001"}, model.ViaHuman, at.Add(time.Second))
	hiddenOffer := model.NewFeedPost(model.FeedOffer, "隠し", u1, &model.ItemCard{Id: "I3000000000000000000000003"}, model.ViaHuman, at.Add(2*time.Second))
	for _, p := range []model.FeedPost{want, offer, hiddenOffer} {
		if err := d.InsertPost(p); err != nil {
			t.Fatal(err)
		}
	}
	pitch := model.NewPitch(want.Id, "どうですか", u1, model.ItemCard{Id: "I1000000000000000000000001"}, model.ViaMuse, at)
	pitch.Place = "本郷"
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
	if posts[1].Item != nil || posts[1].Via != model.ViaMuse || posts[1].Author.DisplayName != "佐藤" ||
		posts[1].Place != "駒場" || posts[1].Budget != 2000 || strings.Join(posts[1].Tags, ",") != "照明<A>,研究室" {
		t.Fatalf("want: %+v", posts[1])
	}
	if posts[0].Tags == nil || len(posts[0].Tags) != 0 {
		t.Fatalf("タグが無ければ []: %#v", posts[0].Tags)
	}
	for q, n := range map[string]int{"照明<A": 1, "駒場": 1, "出品": 1, "ライト": 2, "100%": 0, "無い": 0} {
		if p, err := d.ListPosts(model.FeedQuery{Q: q, Limit: 10}); err != nil || len(p) != n {
			t.Errorf("q=%q: %d 件 %v（%d 件のはず）", q, len(p), err, n)
		}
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
	if ps := byPost[want.Id]; len(ps) != 1 || ps[0].Item.Title != "ライト" || !ps[0].Item.HasFigure || ps[0].Author.DisplayName != "太田" || ps[0].Via != model.ViaMuse || ps[0].Place != "本郷" {
		t.Fatalf("営業（非公開の商品は除く）: %+v", ps)
	}
	if m, _ := d.ListPitches(nil); len(m) != 0 {
		t.Fatal("空")
	}

	// 自分が送った営業：非公開の商品の営業も出す・新しい順・相手と欲しいもの・やりとりがあればその ID
	if _, err := db.Exec("INSERT INTO conversations VALUES ('C1000000000000000000000001', 'I1000000000000000000000001', ?, ?)", u2.Id, at); err != nil {
		t.Fatal(err)
	}
	sent, err := d.ListSentPitches(u1.Id, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(sent) != 2 || sent[0].Pitch.Id != hiddenPitch.Id || sent[1].Pitch.Id != pitch.Id {
		t.Fatalf("自分の営業（新しい順、非公開の商品も）: %+v", sent)
	}
	if s := sent[1]; s.To.Id != u2.Id || s.To.DisplayName != "佐藤" || s.Want != "ライトを探しています" || s.Budget != 2000 ||
		s.Pitch.Item.Title != "ライト" || s.Pitch.Item.Price != 1500 || s.Pitch.Place != "本郷" || s.Pitch.Via != model.ViaMuse ||
		s.ConversationId != "C1000000000000000000000001" || s.Pitch.Author.Id != u1.Id {
		t.Fatalf("営業の中身: %+v", s)
	}
	if sent[0].ConversationId != "" {
		t.Fatalf("やりとりが無ければ空: %+v", sent[0])
	}
	if one, _ := d.ListSentPitches(u1.Id, 1); len(one) != 1 {
		t.Fatal("limit", one)
	}
	if none, err := d.ListSentPitches(u2.Id, 10); err != nil || none == nil || len(none) != 0 {
		t.Fatal("営業していない人は []", none, err)
	}
	if _, err := db.Exec("DELETE FROM conversations WHERE id = 'C1000000000000000000000001'"); err != nil {
		t.Fatal(err)
	}

	// AI 営業担当：1投稿1回の印・via=ai の営業の数
	if ok, err := d.ClaimAIMatch(want.Id, at); err != nil || !ok {
		t.Fatal("1回目は印が付く", ok, err)
	}
	if ok, err := d.ClaimAIMatch(want.Id, at); err != nil || ok {
		t.Fatal("2回目は付かない", ok, err)
	}
	if err := d.ReleaseAIMatch(want.Id); err != nil {
		t.Fatal(err)
	}
	if ok, err := d.ClaimAIMatch(want.Id, at); err != nil || !ok {
		t.Fatal("外したらまた付く", ok, err)
	}
	aiPitch := model.NewPitch(offer.Id, "AI の営業", u2, model.ItemCard{Id: "I2000000000000000000000002"}, model.ViaAI, at)
	if err := d.InsertPitch(aiPitch); err != nil {
		t.Fatal(err)
	}
	if n, err := d.CountAIPitches(u2.Id, at.Add(-time.Hour)); err != nil || n != 1 {
		t.Fatal("via=ai の営業", n, err)
	}
	if n, err := d.CountAIPitches(u1.Id, at.Add(-time.Hour)); err != nil || n != 0 {
		t.Fatal("via=muse は数えない", n, err)
	}
	if n, err := d.CountAIPitches(u2.Id, at); err != nil || n != 0 {
		t.Fatal("since より後だけ", n, err)
	}
	// 同じ出品者の via=ai は1投稿に1件まで（別の商品でも DB が止める）。via=muse は数えない
	aiPitch2 := model.NewPitch(offer.Id, "AI の営業2", u2, model.ItemCard{Id: "I1000000000000000000000001"}, model.ViaAI, at)
	if err := d.InsertPitch(aiPitch2); !errors.Is(err, model.ErrPitchExists) {
		t.Fatal("同じ出品者の2件目の via=ai", err)
	}
	musePitch := model.NewPitch(offer.Id, "Muse の営業", u2, model.ItemCard{Id: "I1000000000000000000000001"}, model.ViaMuse, at)
	if err := d.InsertPitch(musePitch); err != nil {
		t.Fatal("via=muse は別", err)
	}
	if _, err := db.Exec("DELETE FROM feed_pitches WHERE id IN (?, ?)", aiPitch.Id, musePitch.Id); err != nil {
		t.Fatal(err)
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

	testLinkDao(t, db, want.Id, offer.Id, u1.Id, u2.Id, at)
}

// testLinkDao は LinkMatch の SQL（sql/012_linkmatch.sql）を確かめる。TestFeedDao の続き（u1 が u2 の want に I1 で営業済み）。
func testLinkDao(t *testing.T, db *sql.DB, wantId, offerId, u1, u2 string, at time.Time) {
	t.Helper()
	l := &LinkDao{DB: db}

	// 閲覧（同じ人・同じ日は1回）・いいね（2回付けても1つ）
	for _, v := range []struct{ post, viewer, day string }{{wantId, u1, "2026-12-12"}, {wantId, u1, "2026-12-12"}, {wantId, u1, "2026-12-13"}} {
		if err := l.RecordPostView(v.post, v.viewer, v.day); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		if err := l.LikePost(wantId, u1, at); err != nil {
			t.Fatal(err)
		}
	}
	stats, err := l.PostStats([]string{wantId, offerId}, u1)
	if err != nil || stats[wantId] != (model.PostStats{ViewCount: 2, LikeCount: 1, Liked: true}) || stats[offerId] != (model.PostStats{}) {
		t.Fatalf("stats: %+v %v", stats, err)
	}
	if s, _ := l.PostStats([]string{wantId}, ""); s[wantId].Liked {
		t.Fatal("未ログインは liked=false")
	}
	if err := l.UnlikePost(wantId, u1); err != nil {
		t.Fatal(err)
	}
	if s, _ := l.PostStats([]string{wantId}, u1); s[wantId].LikeCount != 0 || s[wantId].Liked {
		t.Fatal(s)
	}

	// プロフィール・閲覧数
	if err := l.SaveProfile(u1, model.ProfileText{Headline: "一言", Bio: "自己紹介"}, at); err != nil {
		t.Fatal(err)
	}
	if err := l.SaveProfile(u1, model.ProfileText{Headline: "直した", Bio: ""}, at); err != nil {
		t.Fatal(err)
	}
	if p, err := l.FindProfiles([]string{u1, u2}); err != nil || len(p) != 1 || p[u1].Headline != "直した" {
		t.Fatal(p, err)
	}
	for _, day := range []string{"2026-12-01", "2026-12-12", "2026-12-12"} {
		if err := l.RecordProfileView(u1, u2, day); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := l.CountProfileViews(u1, "2026-12-06"); err != nil || n != 1 {
		t.Fatal("直近7日", n, err)
	}

	// 営業の成約：u2 が営業された I1 を買った
	// 並び順を NOW() で入れた P1 より確実に新しくする
	if _, err := db.Exec("INSERT INTO purchases VALUES ('P2000000000000000000000002','I1000000000000000000000001',?,1500,'2099-01-01 00:00:00')", u2); err != nil {
		t.Fatal(err)
	}
	if p, m, err := l.PitchStats(u1); err != nil || p != 2 || m != 1 {
		t.Fatalf("営業2件（非公開の商品の営業も数える）・成約1件: %d %d %v", p, m, err)
	}
	if p, m, err := l.PitchStats(u2); err != nil || p != 0 || m != 0 {
		t.Fatal(p, m, err)
	}
	sold, bought, err := l.RecentTitles(u1, 5)
	if err != nil || strings.Join(sold, ",") != "ライト,皿" || len(bought) != 0 {
		t.Fatalf("売った商品（新しい順）: %v %v %v", sold, bought, err)
	}
	if _, b, _ := l.RecentTitles(u2, 1); strings.Join(b, ",") != "ライト" {
		t.Fatal("n 件まで", b)
	}

	// 評価
	if b, err := l.ItemBuyer("I2000000000000000000000002"); err != nil || b != u2 {
		t.Fatal(b, err)
	}
	if b, err := l.ItemBuyer("I3000000000000000000000003"); err != nil || b != "" {
		t.Fatal("売れていなければ空", b, err)
	}
	if _, err := l.FindRating("I2000000000000000000000002"); !errors.Is(err, model.ErrNotFound) {
		t.Fatal(err)
	}
	r := model.NewRating("I2000000000000000000000002", u2, u1, 4, "よかった", at)
	if err := l.InsertRating(r); err != nil {
		t.Fatal(err)
	}
	if err := l.InsertRating(r); !errors.Is(err, model.ErrAlreadyRated) {
		t.Fatal("2回目", err)
	}
	if err := l.InsertRating(model.NewRating("I1000000000000000000000001", u2, u1, 5, "", at)); err != nil {
		t.Fatal(err)
	}
	if got, err := l.FindRating("I2000000000000000000000002"); err != nil || got.Stars != 4 || got.Comment != "よかった" || got.RateeId != u1 {
		t.Fatal(got, err)
	}
	if sum, n, err := l.RatingStats(u1); err != nil || sum != 9 || n != 2 {
		t.Fatal(sum, n, err)
	}

	// つながり（両方の向き）
	if err := l.InsertConnection(model.NewConnection(u1, u2, at)); err != nil {
		t.Fatal(err)
	}
	if err := l.InsertConnection(model.NewConnection(u1, u2, at)); err != nil {
		t.Fatal("同じ向きの2回目は何もしない", err)
	}
	if cs, err := l.FindConnections(u2, u1); err != nil || len(cs) != 1 || cs[0].Status != model.ConnPending || cs[0].RequesterName != "太田" || cs[0].AcceptedAt != nil {
		t.Fatalf("%+v %v", cs, err)
	}
	if err := l.AcceptConnection(u1, u2, at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	cs, err := l.ListConnections(u2)
	if err != nil || len(cs) != 1 || cs[0].Status != model.ConnAccepted || cs[0].AcceptedAt == nil || !cs[0].AcceptedAt.Equal(at.Add(time.Hour)) {
		t.Fatalf("%+v %v", cs, err)
	}
	if err := l.DeleteConnection(u2, u1); err != nil {
		t.Fatal(err)
	}
	if cs, _ := l.ListConnections(u1); len(cs) != 0 {
		t.Fatal("逆の向きからも消える", cs)
	}

	// Muse の権限スイッチと行動ログ
	if _, found, err := l.AgentSettings(u1); err != nil || found {
		t.Fatal(found, err)
	}
	s := model.DefaultAgentSettings()
	s.AllowPitch, s.DailyPitchMax, s.Places, s.MinCondition, s.AIAutoPitch = false, 3, "駒場", model.ConditionLikeNew, true
	s.UpdatedAt = &at
	for i := 0; i < 2; i++ {
		if err := l.SaveAgentSettings(u1, s); err != nil {
			t.Fatal(err)
		}
	}
	if got, found, err := l.AgentSettings(u1); err != nil || !found || got.AllowPitch || !got.AllowPost || got.DailyPitchMax != 3 ||
		got.Places != "駒場" || got.MinCondition != model.ConditionLikeNew || !got.AIAutoPitch || got.UpdatedAt == nil || !got.UpdatedAt.Equal(at) {
		t.Fatalf("%+v %v %v", got, found, err)
	}
	// AI 自動営業がオンの出品者の、出品中・公開中の商品（売れた・非公開・本人は除く）
	fd := &FeedDao{DB: db}
	if its, err := fd.ListAIPitchItems(u2, 10); err != nil || len(its) != 1 || its[0].Id != "I1000000000000000000000001" || its[0].Seller == nil || its[0].Seller.Id != u1 {
		t.Fatalf("ai items: %+v %v", its, err)
	}
	if its, err := fd.ListAIPitchItems(u1, 10); err != nil || len(its) != 0 {
		t.Fatalf("本人の商品は除く: %+v %v", its, err)
	}
	var logIds []string
	for i, a := range []string{model.AgentActionPost, model.AgentActionPitch, model.AgentActionDraft} {
		lg := model.NewAgentLog(u1, a, "ログ"+a, wantId, at.Add(time.Duration(i)*time.Second))
		logIds = append(logIds, lg.Id)
		if err := l.InsertAgentLog(lg); err != nil {
			t.Fatal(err)
		}
	}
	if logs, err := l.ListAgentLogs(u1, 2); err != nil || len(logs) != 2 || logs[0].Id != logIds[2] || logs[0].Action != model.AgentActionDraft || logs[1].TargetId != wantId ||
		logs[0].Actor != model.ActorMuse {
		t.Fatalf("新しい順に limit 件: %+v %v", logs, err)
	}
	aiLog := model.NewAgentLogBy(model.ActorAI, u1, model.AgentActionPitch, "AI の営業", wantId, at.Add(time.Minute))
	if err := l.InsertAgentLog(aiLog); err != nil {
		t.Fatal(err)
	}
	if logs, err := l.ListAgentLogs(u1, 1); err != nil || len(logs) != 1 || logs[0].Id != aiLog.Id || logs[0].Actor != model.ActorAI {
		t.Fatalf("actor=ai: %+v %v", logs, err)
	}
	// 列の既定値（AI 自動営業の列を足す前からある行・actor を書かない行）
	if _, err := db.Exec("INSERT INTO agent_logs (id, user_id, action, summary, created_at) VALUES ('L0000000000000000000000001', ?, 'post', 'x', ?)", u1, at.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	var actor string
	if err := db.QueryRow("SELECT actor FROM agent_logs WHERE id = 'L0000000000000000000000001'").Scan(&actor); err != nil || actor != model.ActorMuse {
		t.Fatal("actor の既定は muse", actor, err)
	}

	// 返信の下書き
	const conv = "C1000000000000000000000001"
	if _, err := db.Exec("INSERT INTO conversations VALUES (?, 'I1000000000000000000000001', ?, ?)", conv, u2, at); err != nil {
		t.Fatal(err)
	}
	for i, body := range []string{"一", "二", "三"} {
		m := model.NewMessage(u2, body, at.Add(time.Duration(i)*time.Second))
		if _, err := db.Exec("INSERT INTO messages VALUES (?, ?, ?, ?, ?)", m.Id, conv, m.SenderId, m.Body, m.CreatedAt); err != nil {
			t.Fatal(err)
		}
	}
	if ms, err := l.LatestMessages(conv, 2); err != nil || len(ms) != 2 || ms[0].Body != "二" || ms[1].Body != "三" {
		t.Fatalf("最新2件を古い順: %+v %v", ms, err)
	}
	var ids []string
	for i := 0; i < 4; i++ {
		dr := model.NewDraft(conv, u2, "下書き", model.DraftViaMuse, at)
		ids = append(ids, dr.Id)
		if err := l.InsertDraft(dr); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.TrimOpenDrafts(conv, u2, 3); err != nil {
		t.Fatal(err)
	}
	open, err := l.ListOpenDrafts(conv, u2)
	if err != nil || len(open) != 3 || open[0].Id != ids[3] || open[2].Id != ids[1] {
		t.Fatalf("新しい3件だけ open: %+v %v", open, err)
	}
	if d, err := l.FindDraft(ids[0]); err != nil || d.Status != model.DraftDiscarded || d.UserId != u2 || d.ConversationId != conv {
		t.Fatal(d, err)
	}
	if ok, err := l.SetDraftStatus(ids[3], model.DraftOpen, model.DraftSent); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if ok, err := l.SetDraftStatus(ids[3], model.DraftOpen, model.DraftSent); err != nil || ok {
		t.Fatal("2回目は変えない", ok, err)
	}
	if _, err := l.FindDraft("nope"); !errors.Is(err, model.ErrNotFound) {
		t.Fatal(err)
	}
}
