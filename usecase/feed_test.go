package usecase

import (
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"hackathon-backend/model"
)

// fakeFeedStore は FeedStore と AgentTokenStore の代わり（DB の代わりにメモリに持つ）。
type fakeFeedStore struct {
	posts   []model.FeedPost
	pitches []model.Pitch
	members map[string]string // id → 表示名
	tokens  map[string]string // user_id → hash
	used    map[string]time.Time
}

func newFakeFeed() *fakeFeedStore {
	return &fakeFeedStore{
		members: map[string]string{"me": "太田", "u2": "佐藤", "u3": "鈴木"},
		tokens:  map[string]string{},
		used:    map[string]time.Time{},
	}
}

func (f *fakeFeedStore) InsertPost(p model.FeedPost) error { f.posts = append(f.posts, p); return nil }

func (f *fakeFeedStore) InsertPitch(p model.Pitch) error {
	for _, q := range f.pitches {
		if q.PostId == p.PostId && q.Item.Id == p.Item.Id {
			return model.ErrPitchExists
		}
	}
	f.pitches = append(f.pitches, p)
	return nil
}

func (f *fakeFeedStore) FindPost(id string) (model.FeedPost, error) {
	for _, p := range f.posts {
		if p.Id == id {
			return p, nil
		}
	}
	return model.FeedPost{}, model.ErrNotFound
}

func (f *fakeFeedStore) ListPosts(q model.FeedQuery) ([]model.FeedPost, error) {
	out := []model.FeedPost{}
	for i := len(f.posts) - 1; i >= 0; i-- {
		p := f.posts[i]
		if (q.Kind == "" || p.Kind == q.Kind) && (q.AuthorId == "" || p.Author.Id == q.AuthorId) {
			out = append(out, p)
		}
	}
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

func (f *fakeFeedStore) ListPitches(ids []string) (map[string][]model.Pitch, error) {
	out := map[string][]model.Pitch{}
	for _, p := range f.pitches {
		for _, id := range ids {
			if p.PostId == id {
				out[id] = append(out[id], p)
			}
		}
	}
	return out, nil
}

func (f *fakeFeedStore) FindMember(id string) (model.Seller, error) {
	if n, ok := f.members[id]; ok {
		return model.Seller{Id: id, DisplayName: n}, nil
	}
	return model.Seller{}, model.ErrNotFound
}

func (f *fakeFeedStore) CountTrades(string) (int, int, error) { return 1, 2, nil }

func (f *fakeFeedStore) SaveToken(u, h string, _ time.Time) error { f.tokens[u] = h; return nil }
func (f *fakeFeedStore) DeleteToken(u string) error               { delete(f.tokens, u); return nil }
func (f *fakeFeedStore) TokenStatus(u string) (model.AgentTokenStatus, error) {
	_, ok := f.tokens[u]
	return model.AgentTokenStatus{Connected: ok}, nil
}
func (f *fakeFeedStore) MemberByTokenHash(h string, at time.Time) (model.Member, error) {
	for u, x := range f.tokens {
		if x == h {
			f.used[u] = at
			return model.Member{Id: u, DisplayName: f.members[u]}, nil
		}
	}
	return model.Member{}, model.ErrNotFound
}

var (
	feedMe = model.Member{Id: "me", DisplayName: "太田"}
	feedU2 = model.Member{Id: "u2", DisplayName: "佐藤"}
	feedU3 = model.Member{Id: "u3", DisplayName: "鈴木"}
)

func feedItems() *fakeItemStore {
	seller := func(id string) *model.Seller { return &model.Seller{Id: id} }
	return &fakeItemStore{items: []model.Item{
		{Id: "lamp", Title: "デスクライト", Price: 1500, Status: model.ItemOnSale, Seller: seller("me"), ModerationStatus: model.ModerationOK},
		{Id: "monitor", Title: "モニター", Price: 9800, Status: model.ItemOnSale, Seller: seller("u2"), ModerationStatus: model.ModerationOK},
		{Id: "calc", Title: "関数電卓", Price: 1200, Status: model.ItemOnSale, Seller: seller("u3"), ModerationStatus: model.ModerationReview},
		{Id: "sold", Title: "皿", Price: 900, Status: model.ItemSold, Seller: seller("me"), ModerationStatus: model.ModerationOK},
		{Id: "hidden", Title: "非公開", Price: 900, Status: model.ItemOnSale, Seller: seller("me"), ModerationStatus: model.ModerationHidden},
		{Id: "monitor2", Title: "モニター2", Price: 8000, Status: model.ItemOnSale, Seller: seller("u3"), ModerationStatus: model.ModerationOK, Figure: []byte(`{"parts":[]}`)},
	}}
}

func newFeedUC(now *time.Time) (*FeedUsecase, *fakeFeedStore, *fakeQuota) {
	store := newFakeFeed()
	q := &fakeQuota{calls: map[string][]time.Time{}}
	return &FeedUsecase{
		Store: store, Tokens: store, Items: feedItems(), Quota: q,
		Limit: NewLimiter(FeedHumanPerMinute, time.Minute),
		Now:   func() time.Time { return *now },
		Link:  newFakeLink(),
	}, store, q
}

func TestCreatePostRules(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, _, _ := newFeedUC(&now)

	p, err := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "  27インチのモニターを探しています<script>alert(1)</script>  "}, model.ViaHuman)
	if err != nil {
		t.Fatal(err)
	}
	if p.Body != "27インチのモニターを探していますalert(1)" || p.Item != nil || p.Via != model.ViaHuman || p.Author.Id != "me" || p.Id == "" {
		t.Fatalf("want の投稿: %+v", p)
	}

	cases := []struct {
		name string
		req  model.FeedPostReq
		want error
	}{
		{"want に商品", model.FeedPostReq{Kind: model.FeedWant, Body: "x", ItemId: "lamp"}, ErrInvalidInput},
		{"本文が空", model.FeedPostReq{Kind: model.FeedWant, Body: "   "}, ErrInvalidInput},
		{"本文が長すぎ", model.FeedPostReq{Kind: model.FeedWant, Body: strings.Repeat("あ", FeedBodyMax+1)}, ErrInvalidInput},
		{"種類が違う", model.FeedPostReq{Kind: "ad", Body: "x"}, ErrInvalidInput},
		{"閉じていない script", model.FeedPostReq{Kind: model.FeedWant, Body: "<script"}, ErrInvalidInput},
		{"offer に商品なし", model.FeedPostReq{Kind: model.FeedOffer, Body: "x"}, ErrInvalidInput},
		{"offer に他人の商品", model.FeedPostReq{Kind: model.FeedOffer, Body: "x", ItemId: "monitor"}, model.ErrForbidden},
		{"offer に売れた商品", model.FeedPostReq{Kind: model.FeedOffer, Body: "x", ItemId: "sold"}, model.ErrAlreadySold},
		{"offer に非公開の商品", model.FeedPostReq{Kind: model.FeedOffer, Body: "x", ItemId: "hidden"}, model.ErrNotFound},
		{"offer に無い商品", model.FeedPostReq{Kind: model.FeedOffer, Body: "x", ItemId: "nope"}, model.ErrNotFound},
	}
	for _, c := range cases {
		if _, err := uc.CreatePost(feedMe, c.req, model.ViaHuman); !errors.Is(err, c.want) {
			t.Errorf("%s: %v（%v のはず）", c.name, err, c.want)
		}
	}
	if _, err := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "x"}, "robot"); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("via が不明: %v", err)
	}

	o, err := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedOffer, Body: "ライトを出品しました", ItemId: "lamp"}, model.ViaMuse)
	if err != nil || o.Item == nil || o.Item.Id != "lamp" || o.Item.Price != 1500 || o.Via != model.ViaMuse {
		t.Fatalf("offer の投稿: %+v %v", o, err)
	}
}

func TestCreatePitchRules(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, _, _ := newFeedUC(&now)
	want, _ := uc.CreatePost(feedU2, model.FeedPostReq{Kind: model.FeedWant, Body: "ライトを探しています"}, model.ViaHuman)
	offer, _ := uc.CreatePost(feedU2, model.FeedPostReq{Kind: model.FeedOffer, Body: "モニター出品", ItemId: "monitor"}, model.ViaHuman)

	pt, err := uc.CreatePitch(feedMe, want.Id, model.PitchReq{ItemId: "lamp", Body: "このライトはどうですか"}, model.ViaMuse)
	if err != nil || pt.Item.Id != "lamp" || pt.PostId != want.Id || pt.Via != model.ViaMuse || pt.Author.Id != "me" {
		t.Fatalf("営業: %+v %v", pt, err)
	}
	cases := []struct {
		name string
		who  model.Member
		post string
		req  model.PitchReq
		want error
	}{
		{"同じ商品で2回", feedMe, want.Id, model.PitchReq{ItemId: "lamp", Body: "再び"}, model.ErrPitchExists},
		{"自分の投稿", feedU2, want.Id, model.PitchReq{ItemId: "monitor", Body: "x"}, model.ErrOwnPost},
		{"offer の投稿", feedMe, offer.Id, model.PitchReq{ItemId: "lamp", Body: "x"}, model.ErrNotWant},
		{"他人の商品", feedMe, want.Id, model.PitchReq{ItemId: "calc", Body: "x"}, model.ErrForbidden},
		{"売れた商品", feedMe, want.Id, model.PitchReq{ItemId: "sold", Body: "x"}, model.ErrAlreadySold},
		{"非公開の商品", feedMe, want.Id, model.PitchReq{ItemId: "hidden", Body: "x"}, model.ErrNotFound},
		{"無い投稿", feedMe, "nope", model.PitchReq{ItemId: "lamp", Body: "x"}, model.ErrNotFound},
		{"本文が空", feedMe, want.Id, model.PitchReq{ItemId: "lamp", Body: ""}, ErrInvalidInput},
		{"本文が長すぎ", feedMe, want.Id, model.PitchReq{ItemId: "lamp", Body: strings.Repeat("a", PitchBodyMax+1)}, ErrInvalidInput},
	}
	for _, c := range cases {
		if _, err := uc.CreatePitch(c.who, c.post, c.req, model.ViaHuman); !errors.Is(err, c.want) {
			t.Errorf("%s: %v（%v のはず）", c.name, err, c.want)
		}
	}
}

// エージェントの回数は DB（CallQuota）で数え、上限を超えると ErrTooMany。画面からの分は数えない。
func TestAgentQuota(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, _, q := newFeedUC(&now)
	for i := 0; i < AgentPostWindows[0].Max; i++ {
		if _, err := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "x"}, model.ViaMuse); err != nil {
			t.Fatalf("%d 件目: %v", i+1, err)
		}
	}
	if _, err := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "x"}, model.ViaMuse); !errors.Is(err, ErrTooMany) {
		t.Fatalf("上限を超えた: %v", err)
	}
	if _, err := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "x"}, model.ViaHuman); err != nil {
		t.Fatalf("画面からは別に数える: %v", err)
	}
	if n := len(q.calls["me/"+AgentPostKind]); n != AgentPostWindows[0].Max {
		t.Fatalf("記録 %d 件", n)
	}
	// 入力が間違っている要求は数えない
	now = now.Add(11 * time.Minute)
	before := len(q.calls["me/"+AgentPitchKind])
	if _, err := uc.CreatePitch(feedMe, "nope", model.PitchReq{ItemId: "lamp", Body: "x"}, model.ViaMuse); !errors.Is(err, model.ErrNotFound) {
		t.Fatal(err)
	}
	if len(q.calls["me/"+AgentPitchKind]) != before {
		t.Fatal("失敗した営業を数えた")
	}
	// 同じ商品での2回目の営業は 409 で、回数は減らさない
	want, _ := uc.CreatePost(feedU2, model.FeedPostReq{Kind: model.FeedWant, Body: "ライト"}, model.ViaHuman)
	if _, err := uc.CreatePitch(feedMe, want.Id, model.PitchReq{ItemId: "lamp", Body: "x"}, model.ViaMuse); err != nil {
		t.Fatal(err)
	}
	n := len(q.calls["me/"+AgentPitchKind])
	if _, err := uc.CreatePitch(feedMe, want.Id, model.PitchReq{ItemId: "lamp", Body: "x"}, model.ViaMuse); !errors.Is(err, model.ErrPitchExists) {
		t.Fatal(err)
	}
	if len(q.calls["me/"+AgentPitchKind]) != n {
		t.Fatal("重複の営業で回数を減らした")
	}
	q.err = errors.New("db down")
	if _, err := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "x"}, model.ViaMuse); err == nil {
		t.Fatal("DB の失敗は通さない")
	}
}

func TestFeedAttachesPitches(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, store, _ := newFeedUC(&now)
	want, _ := uc.CreatePost(feedU2, model.FeedPostReq{Kind: model.FeedWant, Body: "何でも"}, model.ViaHuman)
	// 4件の営業（me のライト、u3 の電卓・モニター2、さらに me 名義の手書き分）
	for _, p := range []model.Pitch{
		model.NewPitch(want.Id, "1", model.Seller{Id: "me"}, model.ItemCard{Id: "lamp"}, model.ViaMuse, now),
		model.NewPitch(want.Id, "2", model.Seller{Id: "u3"}, model.ItemCard{Id: "calc"}, model.ViaHuman, now),
		model.NewPitch(want.Id, "3", model.Seller{Id: "u3"}, model.ItemCard{Id: "monitor2"}, model.ViaMuse, now),
		model.NewPitch(want.Id, "4", model.Seller{Id: "u3"}, model.ItemCard{Id: "x"}, model.ViaMuse, now),
	} {
		store.pitches = append(store.pitches, p)
	}
	posts, err := uc.Feed(&feedMe, model.FeedQuery{})
	if err != nil || len(posts) != 1 {
		t.Fatal(posts, err)
	}
	p := posts[0]
	// 営業はメッセージで届くので、ほかの人の営業は見えない（me には自分の1件だけ）
	if p.PitchCount != 4 || len(p.Pitches) != 1 || p.Pitches[0].Body != "1" {
		t.Fatalf("ほかの人の営業は見せない: count=%d %+v", p.PitchCount, p.Pitches)
	}
	// 投稿した本人には全部（一覧は新しい3件、古い順）
	mine, _ := uc.Feed(&feedU2, model.FeedQuery{})
	if q := mine[0]; len(q.Pitches) != FeedPitchesInList || q.Pitches[0].Body != "2" || q.Pitches[2].Body != "4" {
		t.Fatalf("投稿した本人には新しい3件（古い順）: %+v", q.Pitches)
	}
	if posts, _ := uc.Feed(nil, model.FeedQuery{}); len(posts[0].Pitches) != 0 {
		t.Fatal("未ログインには営業を見せない")
	}
	if !p.PitchedByMe {
		t.Fatal("一覧に出ない古い営業でも、自分の営業があれば pitched_by_me")
	}
	if posts, _ := uc.Feed(nil, model.FeedQuery{}); posts[0].PitchedByMe {
		t.Fatal("未ログインは false")
	}
	full, err := uc.Post(&feedU3, want.Id)
	if err != nil || len(full.Pitches) != 3 || !full.PitchedByMe {
		t.Fatalf("詳細は自分の営業だけ全部: %+v %v", full, err)
	}
	if _, err := uc.Feed(nil, model.FeedQuery{Kind: "x"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatal(err)
	}
	empty, err := uc.Feed(nil, model.FeedQuery{AuthorId: "nobody"})
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("0件は空の配列（null ではない）: %#v %v", empty, err)
	}
}

func TestAgentContextAndProfile(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, _, _ := newFeedUC(&now)
	mine, _ := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "教科書がほしい"}, model.ViaMuse)
	other, _ := uc.CreatePost(feedU2, model.FeedPostReq{Kind: model.FeedWant, Body: "ライトがほしい"}, model.ViaHuman)
	_, _ = uc.CreatePost(feedU2, model.FeedPostReq{Kind: model.FeedOffer, Body: "モニター", ItemId: "monitor"}, model.ViaHuman)
	if _, err := uc.CreatePitch(feedMe, other.Id, model.PitchReq{ItemId: "lamp", Body: "どうですか"}, model.ViaMuse); err != nil {
		t.Fatal(err)
	}

	ctx, err := uc.AgentContext(feedMe)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, it := range ctx.MyItems {
		ids = append(ids, it.Id)
	}
	sort.Strings(ids)
	if strings.Join(ids, ",") != "lamp" {
		t.Fatalf("営業に使えるのは出品中・公開中だけ: %v", ids)
	}
	if len(ctx.MyWants) != 1 || ctx.MyWants[0].Id != mine.Id {
		t.Fatalf("自分の欲しいもの: %+v", ctx.MyWants)
	}
	if len(ctx.OpenWants) != 1 || ctx.OpenWants[0].Id != other.Id || !ctx.OpenWants[0].PitchedByMe || len(ctx.OpenWants[0].Pitches) != 1 {
		t.Fatalf("ほかの人の欲しいもの（offer は入れない）: %+v", ctx.OpenWants)
	}
	if len(ctx.Rules) == 0 || ctx.Limits.PostsPerDay != 20 || ctx.Limits.PitchesPerDay != 10 || ctx.Settings.DailyPitchMax != 10 || ctx.Me.Id != "me" {
		t.Fatalf("守ること・上限: %+v", ctx)
	}

	prof, err := uc.Profile(nil, "u3")
	if err != nil {
		t.Fatal(err)
	}
	if len(prof.Items) != 2 || prof.SoldCount != 1 || prof.BoughtCount != 2 || prof.MuseConnected || prof.Member.DisplayName != "鈴木" {
		t.Fatalf("プロフィール: %+v", prof)
	}
	for _, it := range prof.Items {
		if it.Id == "monitor2" && !it.HasFigure {
			t.Fatal("模型の有無")
		}
	}
	if _, err := uc.Profile(nil, "nobody"); !errors.Is(err, model.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestAgentToken(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, store, _ := newFeedUC(&now)
	a, err := uc.IssueToken(feedMe)
	if err != nil || !strings.HasPrefix(a.Token, AgentTokenPrefix) || len(a.Token) < 45 {
		t.Fatalf("発行: %+v %v", a, err)
	}
	if store.tokens["me"] == a.Token || store.tokens["me"] != HashAgentToken(a.Token) {
		t.Fatal("保存するのはハッシュだけ")
	}
	m, err := uc.AgentMember(a.Token)
	if err != nil || m.Id != "me" {
		t.Fatalf("認証: %+v %v", m, err)
	}
	b, _ := uc.IssueToken(feedMe)
	if _, err := uc.AgentMember(a.Token); !errors.Is(err, model.ErrNotFound) {
		t.Fatal("発行し直したら古いトークンは使えない")
	}
	if a.Token == b.Token {
		t.Fatal("毎回違う値")
	}
	for _, bad := range []string{"", "muse_", "muse_short", "Bearer " + b.Token, strings.TrimPrefix(b.Token, AgentTokenPrefix), b.Token + "x"} {
		if _, err := uc.AgentMember(bad); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	st, _ := uc.TokenStatus(feedMe)
	if !st.Connected {
		t.Fatal("連携中")
	}
	if err := uc.RevokeToken(feedMe); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.AgentMember(b.Token); !errors.Is(err, model.ErrNotFound) {
		t.Fatal("切ったら使えない")
	}
}
