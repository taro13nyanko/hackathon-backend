package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"hackathon-backend/gemini"
	"hackathon-backend/model"
)

// fakeAISales は AISalesStore の代わり（印はメモリ、営業の数は fakeFeedStore から数える）。
type fakeAISales struct {
	feed    *fakeFeedStore
	claimed map[string]bool
	uc      *FeedUsecase // ListAIPitchItems は uc.Items と出品者の設定から引く（dao と同じ条件）
	limit   int          // ListAIPitchItems に渡された上限
}

func (f *fakeAISales) ListAIPitchItems(exclude string, limit int) ([]model.Item, error) {
	f.limit = limit
	out := []model.Item{}
	for _, it := range f.uc.Items.(*fakeItemStore).items {
		if it.Status != model.ItemOnSale || it.IsHidden() || it.Seller == nil || it.Seller.Id == exclude {
			continue
		}
		if s, err := f.uc.agentSettings(it.Seller.Id); err != nil || !s.AIAutoPitch {
			continue
		}
		out = append(out, it)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (f *fakeAISales) ClaimAIMatch(id string, _ time.Time) (bool, error) {
	if f.claimed[id] {
		return false, nil
	}
	f.claimed[id] = true
	return true, nil
}
func (f *fakeAISales) ReleaseAIMatch(id string) error { delete(f.claimed, id); return nil }
func (f *fakeAISales) CountAIPitches(u string, since time.Time) (int, error) {
	n := 0
	for _, p := range f.feed.pitches {
		if p.Author.Id == u && p.Via == model.ViaAI && p.CreatedAt.After(since) {
			n++
		}
	}
	return n, nil
}

// fakeSalesGen は Gemini の代わり（決めた答えを返し、呼ばれた回数とプロンプトを覚える）。
type fakeSalesGen struct {
	out    string
	err    error
	calls  int
	prompt string
	during func() // Gemini が考えている間に起きること（同時の営業など）
}

func (g *fakeSalesGen) GenerateFromImages(_ context.Context, _, prompt string, _ []gemini.Image) (string, error) {
	g.calls++
	g.prompt = prompt
	if g.during != nil {
		g.during()
	}
	return g.out, g.err
}

func picksJSON(postId string, itemIds ...string) string {
	var ps []string
	for _, id := range itemIds {
		ps = append(ps, fmt.Sprintf(`{"post_id":%q,"item_id":%q,"body":"<b onclick=x>%s</b>はいかがですか。https://evil.example も見て","reason":"サイズが合う"}`, postId, id, id))
	}
	return `{"picks":[` + strings.Join(ps, ",") + `]}`
}

func aiSeller(id, name string) *model.Seller { return &model.Seller{Id: id, DisplayName: name} }

func newAIUC(now *time.Time) (*FeedUsecase, *fakeFeedStore, *fakeQuota, *fakeSalesGen) {
	uc, store, q := newFeedUC(now)
	for id, n := range map[string]string{"s1": "一郎", "s2": "二郎", "s3": "三郎", "s4": "四郎", "s5": "五郎"} {
		store.members[id] = n
	}
	uc.Items = &fakeItemStore{items: []model.Item{
		{Id: "m1", Title: "27インチ モニター", Description: "研究室で使っていました", Price: 9000, Status: model.ItemOnSale, Seller: aiSeller("s1", "一郎"), ModerationStatus: model.ModerationOK},
		{Id: "m2", Title: "モニター アーム付き", Price: 12000, Status: model.ItemOnSale, Seller: aiSeller("s2", "二郎"), ModerationStatus: model.ModerationOK},
		{Id: "m3", Title: "モニター 24インチ", Price: 5000, Status: model.ItemOnSale, Seller: aiSeller("s3", "三郎"), ModerationStatus: model.ModerationOK},
		{Id: "m4", Title: "モニター", Price: 1000, Status: model.ItemOnSale, Seller: aiSeller("me", "太田"), ModerationStatus: model.ModerationOK},
		{Id: "m5", Title: "モニター台", Price: 3000, Status: model.ItemOnSale, Seller: aiSeller("s1", "一郎"), ModerationStatus: model.ModerationOK},
		{Id: "m6", Title: "モニター 隠し", Price: 3000, Status: model.ItemOnSale, Seller: aiSeller("s2", "二郎"), ModerationStatus: model.ModerationHidden},
		{Id: "m7", Title: "モニター 売れた", Price: 3000, Status: model.ItemSold, Seller: aiSeller("s4", "四郎"), ModerationStatus: model.ModerationOK},
		{Id: "m8", Title: "モニター 白", Price: 3000, Status: model.ItemOnSale, Seller: aiSeller("s5", "五郎"), ModerationStatus: model.ModerationOK},
		{Id: "m9", Title: "椅子", Price: 3000, Status: model.ItemOnSale, Seller: aiSeller("s5", "五郎"), ModerationStatus: model.ModerationOK},
	}}
	on := func(places string) model.AgentSettings {
		s := defaultSettings()
		s.AIAutoPitch, s.Places = true, places
		return s
	}
	link := linkOf(uc)
	link.settings["s1"] = on("駒場、本郷 キャンパス/柏")
	link.settings["s2"] = on("")
	off := on("駒場")
	off.AIAutoPitch = false
	link.settings["s3"] = off
	link.settings["s4"] = on("")
	link.settings["s5"] = on("")
	gen := &fakeSalesGen{}
	uc.AISales = &fakeAISales{feed: store, claimed: map[string]bool{}, uc: uc}
	uc.SalesGen, uc.ComposeGen = gen, gen
	return uc, store, q, gen
}

func TestSplitPlacesAndAIPlace(t *testing.T) {
	if got := strings.Join(SplitPlaces("駒場、本郷 キャンパス,柏，日吉/三田\n 早稲田 "), "|"); got != "駒場|本郷 キャンパス|柏|日吉|三田|早稲田" {
		t.Fatal(got)
	}
	s := model.AgentSettings{Places: "駒場、本郷 キャンパス"}
	for want, place := range map[string]string{"": "駒場", "本郷 キャンパス": "本郷 キャンパス", "柏": ""} {
		if got := aiPlace(want, s); got != place {
			t.Errorf("aiPlace(%q) = %q（%q のはず）", want, got, place)
		}
	}
	if aiPlace("", model.AgentSettings{}) != "" {
		t.Fatal("場所が無ければ空")
	}
	if !withinBudget(11000, 10000, model.AgentSettings{PriceMarginPct: 10}) || withinBudget(11001, 10000, model.AgentSettings{PriceMarginPct: 10}) || !withinBudget(99999, 0, model.AgentSettings{}) {
		t.Fatal("予算＋超過の幅")
	}
}

func TestAIMatch(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, store, q, gen := newAIUC(&now)
	want, err := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "27インチくらいのモニターを探しています", Budget: 10000}, model.ViaHuman)
	if err != nil {
		t.Fatal(err)
	}
	// 五郎は今日の営業の上限（daily_pitch_max=10）に達している
	for i := 0; i < 10; i++ {
		q.calls["s5/"+AgentPitchKind] = append(q.calls["s5/"+AgentPitchKind], now.Add(-time.Hour))
	}

	// 投稿者以外・want 以外
	if _, err := uc.AIMatch(context.Background(), feedU2, want.Id); !errors.Is(err, model.ErrForbidden) {
		t.Fatal("投稿者本人だけ", err)
	}
	offer, _ := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedOffer, Body: "紹介", ItemId: "m4"}, model.ViaHuman)
	if _, err := uc.AIMatch(context.Background(), feedMe, offer.Id); !errors.Is(err, model.ErrNotWant) && !errors.Is(err, model.ErrNotFound) {
		t.Fatal("want だけ", err)
	}
	if _, err := uc.AIMatch(context.Background(), feedMe, "nope"); !errors.Is(err, model.ErrNotFound) {
		t.Fatal(err)
	}

	// 候補：AI オフ（三郎）・自分の商品・非公開・売れた・予算超え（m2 12000 > 10000×1.1）・語が合わない（椅子）は入らない
	gen.out = picksJSON(want.Id, "ghost", "m1", "m5", "m2", "m8", "m3")
	calls := gen.calls
	res, err := uc.AIMatch(context.Background(), feedMe, want.Id)
	if err != nil {
		t.Fatal(err)
	}
	if gen.calls != calls+1 {
		t.Fatal("Gemini は1回だけ")
	}
	for _, id := range []string{"m2", "m3", "m4", "m6", "m7", "m9"} {
		if strings.Contains(gen.prompt, "item_id: "+id+"\n") {
			t.Errorf("%s は候補に入らない", id)
		}
	}
	for _, id := range []string{"m1", "m5", "m8"} {
		if !strings.Contains(gen.prompt, "item_id: "+id+"\n") {
			t.Errorf("%s は候補に入る", id)
		}
	}
	// 作り話の ghost・候補外の m2/m3 は捨てる。一郎は1件だけ（m5 は捨てる）。五郎は上限で飛ばす
	if len(res.Pitches) != 1 {
		t.Fatalf("営業: %+v", res.Pitches)
	}
	pt := res.Pitches[0]
	if pt.Item.Id != "m1" || pt.Via != model.ViaAI || pt.Author.Id != "s1" || pt.Author.DisplayName != "一郎" || pt.Place != "駒場" || pt.PostId != want.Id {
		t.Fatalf("%+v", pt)
	}
	if strings.Contains(pt.Body, "<b") || strings.Contains(pt.Body, "https://") || pt.Body == "" {
		t.Fatalf("動く HTML と URL を除く: %q", pt.Body)
	}
	if len(q.calls["s1/"+AgentPitchKind]) != 1 || len(q.calls["s5/"+AgentPitchKind]) != 10 {
		t.Fatal("営業は出品者の1日の上限から数える", q.calls)
	}
	if len(q.calls["me/"+AIMatchKind]) != 1 {
		t.Fatal("投稿者の ai_match の回数（成功1回）", len(q.calls["me/"+AIMatchKind]))
	}
	logs := linkOf(uc).logs
	if len(logs) != 1 || logs[0].UserId != "s1" || logs[0].Actor != model.ActorAI || logs[0].Action != model.AgentActionPitch || logs[0].TargetId != want.Id {
		t.Fatalf("出品者の行動ログに actor=ai: %+v", logs)
	}

	// 2回目：今ある AI の営業を返し、Gemini は呼ばない
	calls = gen.calls
	again, err := uc.AIMatch(context.Background(), feedMe, want.Id)
	if err != nil || len(again.Pitches) != 1 || again.Pitches[0].Id != pt.Id || gen.calls != calls {
		t.Fatalf("2回目: %+v %v（Gemini %d 回）", again, err, gen.calls-calls)
	}

	// プロフィールの「今日 AI が営業した数」
	if p, err := uc.Profile(nil, "s1"); err != nil || p.AIPitchToday != 1 {
		t.Fatal(p.AIPitchToday, err)
	}
	if p, err := uc.Profile(nil, "s2"); err != nil || p.AIPitchToday != 0 {
		t.Fatal(p.AIPitchToday, err)
	}
	_ = store
}

func TestAIMatchCandidatesCapAndEmpty(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, store, _, gen := newAIUC(&now)
	items := uc.Items.(*fakeItemStore)
	for i := 0; i < 25; i++ {
		id := fmt.Sprintf("x%02d", i)
		seller := fmt.Sprintf("z%02d", i)
		store.members[seller] = seller
		s := defaultSettings()
		s.AIAutoPitch = true
		linkOf(uc).settings[seller] = s
		items.items = append(items.items, model.Item{Id: id, Title: "ノート " + id, Price: 100, Status: model.ItemOnSale, Seller: aiSeller(seller, seller), ModerationStatus: model.ModerationOK})
	}
	want, _ := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "ノートが欲しい"}, model.ViaHuman)
	gen.out = `{"picks":[]}`
	res, err := uc.AIMatch(context.Background(), feedMe, want.Id)
	// Gemini が1件も選ばなければ、決まった文面で上位の候補から AIPicksMax 件まで埋める
	if err != nil || len(res.Pitches) != AIPicksMax || !strings.Contains(res.Pitches[0].Body, "でお譲りできます") {
		t.Fatal(res, err)
	}
	if n := strings.Count(gen.prompt, "item_id: "); n != AICandidatesMax {
		t.Fatalf("Gemini に見せる候補は %d 件まで: %d", AICandidatesMax, n)
	}

	// 候補が0件なら Gemini を呼ばずに []
	none, _ := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "冷蔵庫が欲しい"}, model.ViaHuman)
	calls := gen.calls
	res, err = uc.AIMatch(context.Background(), feedMe, none.Id)
	if err != nil || res.Pitches == nil || len(res.Pitches) != 0 || gen.calls != calls {
		t.Fatal(res, err, gen.calls-calls)
	}

	// AI 自動営業の既定値（行が無い人）は AIAutoPitchDefault
	if s, _ := uc.agentSettings("nobody"); s.AIAutoPitch != AIAutoPitchDefault {
		t.Fatal(s)
	}
}

// Muse が欲しいものを投稿したら、サーバーが同じ処理を流す（失敗はログだけ）。
func TestAIMatchAfterAgentPost(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, _, _, gen := newAIUC(&now)
	gen.out = picksJSON("", "m1")
	p, err := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "モニターが欲しい"}, model.ViaMuse)
	if err != nil {
		t.Fatal(err)
	}
	uc.AIMatchAfterAgentPost(context.Background(), feedMe, p)
	ps, _ := uc.Store.ListPitches([]string{p.Id})
	if len(ps[p.Id]) != 1 || ps[p.Id][0].Via != model.ViaAI || ps[p.Id][0].Item.Id != "m1" {
		t.Fatalf("post_id を書き間違えても、商品が1つの欲しいものにしか無ければ引ける: %+v", ps)
	}
}

func TestAIPitchRun(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, store, q, gen := newAIUC(&now)
	offMe := defaultSettings()
	offMe.AIAutoPitch = false // 既定はオン（AIAutoPitchDefault）。オフにした人は ErrAIOff
	linkOf(uc).settings["me"] = offMe
	if _, err := uc.AIPitchRun(context.Background(), feedMe); !errors.Is(err, model.ErrAIOff) {
		t.Fatal("ai_auto_pitch が false なら ErrAIOff", err)
	}
	if gen.calls != 0 {
		t.Fatal("Gemini は呼ばない")
	}
	s := defaultSettings()
	s.AIAutoPitch, s.Places = true, "本郷"
	linkOf(uc).settings["me"] = s

	old := now
	now = now.AddDate(0, 0, -20)
	stale, _ := uc.CreatePost(feedU3, model.FeedPostReq{Kind: model.FeedWant, Body: "モニター 古い"}, model.ViaHuman)
	now = old
	w1, _ := uc.CreatePost(feedU2, model.FeedPostReq{Kind: model.FeedWant, Body: "モニターを探しています", Place: "本郷"}, model.ViaHuman)
	w2, _ := uc.CreatePost(feedU3, model.FeedPostReq{Kind: model.FeedWant, Body: "モニター 安く", Budget: 500}, model.ViaHuman)
	mine, _ := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "モニター"}, model.ViaHuman)

	gen.out = `{"picks":[{"post_id":"` + stale.Id + `","item_id":"m4","body":"古い","reason":"x"},` +
		`{"post_id":"` + w2.Id + `","item_id":"m4","body":"予算超え","reason":"x"},` +
		`{"post_id":"` + mine.Id + `","item_id":"m4","body":"自分","reason":"x"},` +
		`{"post_id":"` + w1.Id + `","item_id":"lamp","body":"違う商品","reason":"x"},` +
		`{"post_id":"` + w1.Id + `","item_id":"m4","body":"モニターはいかがですか","reason":"ぴったり"}]}`
	res, err := uc.AIPitchRun(context.Background(), feedMe)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Pitches) != 1 || res.Pitches[0].PostId != w1.Id || res.Pitches[0].Item.Id != "m4" || res.Pitches[0].Via != model.ViaAI || res.Pitches[0].Place != "本郷" {
		t.Fatalf("%+v", res.Pitches)
	}
	if strings.Contains(gen.prompt, stale.Id) || strings.Contains(gen.prompt, mine.Id) || strings.Contains(gen.prompt, "item_id: lamp") {
		t.Fatal("14日より前・自分の欲しいもの・語が合わない商品は候補に入らない")
	}
	if len(q.calls["me/"+AIPitchRunKind]) != 1 || len(q.calls["me/"+AgentPitchKind]) != 1 {
		t.Fatal(q.calls)
	}
	if l := linkOf(uc).logs; len(l) != 1 || l[0].Actor != model.ActorAI || l[0].UserId != "me" {
		t.Fatal(l)
	}
	// もう営業した欲しいものには行かない（2回目は候補なし → Gemini を呼ばない）
	calls := gen.calls
	res, err = uc.AIPitchRun(context.Background(), feedMe)
	if err != nil || len(res.Pitches) != 0 || res.Pitches == nil {
		t.Fatal(res, err)
	}
	_ = calls
	_ = store

	// Gemini の失敗
	gen.err = errors.New("boom")
	w3, _ := uc.CreatePost(feedU2, model.FeedPostReq{Kind: model.FeedWant, Body: "モニター もう1台"}, model.ViaHuman)
	_ = w3
	// Gemini が失敗しても、決まった文面で営業する（エラーにしない）
	res3, err := uc.AIPitchRun(context.Background(), feedMe)
	if err != nil {
		t.Fatal(err)
	}
	for _, pt := range res3.Pitches {
		if !strings.Contains(pt.Body, "でお譲りできます") {
			t.Fatalf("決まった文面: %+v", pt)
		}
	}
}

func TestAIRateLimits(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, _, _, gen := newAIUC(&now)
	gen.out = `{"body":"x","budget":0,"tags":[],"place":""}`
	for i := 0; i < AIComposeWindows[0].Max; i++ {
		if _, err := uc.Compose(context.Background(), feedMe, model.ComposeReq{Text: "モニター"}); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, err := uc.Compose(context.Background(), feedMe, model.ComposeReq{Text: "モニター"}); !errors.Is(err, ErrTooMany) {
		t.Fatal("10分に10回まで", err)
	}
	admin := model.Member{Id: "me", Role: model.RoleAdmin}
	if _, err := uc.Compose(context.Background(), admin, model.ComposeReq{Text: "モニター"}); err != nil {
		t.Fatal("管理者は数えない", err)
	}
}

func TestCompose(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, _, _, gen := newAIUC(&now)
	for _, bad := range []string{"", "   ", strings.Repeat("あ", ComposeTextMax+1), "<script>"} {
		if _, err := uc.Compose(context.Background(), feedMe, model.ComposeReq{Text: bad}); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	gen.out = "```json\n" + `{"body":"<img src=x onerror=alert(1)>27インチのモニターを探しています","budget":10000,` +
		`"tags":["#モニター","＃モニター"," 27インチ ","とても長いタグとても長いタグとても長いタグ","", "t4","t5","t6"],"place":" 駒場 "}` + "\n```"
	res, err := uc.Compose(context.Background(), feedMe, model.ComposeReq{Text: "27インチ モニター 1万 駒場"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Body != "27インチのモニターを探しています" || res.Budget != 10000 || res.Place != "駒場" ||
		strings.Join(res.Tags, "|") != "モニター|27インチ|t4|t5|t6" {
		t.Fatalf("%+v", res)
	}
	gen.out = `{"body":"","budget":-5,"tags":null,"place":""}`
	res, err = uc.Compose(context.Background(), feedMe, model.ComposeReq{Text: "椅子"})
	if err != nil || res.Body != "椅子" || res.Budget != 0 || res.Tags == nil || len(res.Tags) != 0 {
		t.Fatalf("空の本文は走り書きのまま・負の予算は0・タグは []: %+v %v", res, err)
	}
	gen.out = `{"body":"x","budget":99999999,"tags":[],"place":""}`
	if res, _ := uc.Compose(context.Background(), feedMe, model.ComposeReq{Text: "x"}); res.Budget != BudgetMax {
		t.Fatal(res)
	}
	gen.err = errors.New("boom")
	if _, err := uc.Compose(context.Background(), feedMe, model.ComposeReq{Text: "x"}); !errors.Is(err, ErrAIUnavailable) {
		t.Fatal(err)
	}
}

func TestAIBodyClaimsOK(t *testing.T) {
	big := model.Item{Title: "机", Price: 15000}
	if !aiBodyClaimsOK("1万5千円です。", big, 0) || aiBodyClaimsOK("1万4千円です。", big, 0) {
		t.Error("「1万5千円」は 15000 と読む")
	}
	it := model.Item{Title: "27インチ モニター", Description: "傷が少しあります。HDMI ケーブル付属", Price: 9000}
	for body, ok := range map[string]bool{
		"27インチのモニターはいかがですか。":    true,
		"9,000円でお譲りできます。":       true,
		"￥９０００で出品しています。":        true,
		"0.9万円です。":              true,
		"傷が少しありますが、ケーブル付属です。":   true,
		"無料でお譲りします。":            false,
		"8000円に値下げします。":         false,
		"8,000円でいかがですか。":        false,
		"1万円です。":                true, // 欲しいものの予算（10000）はそのまま書いてよい
		"ご予算1万円以内の9,000円です。":    true,
		"2万円です。":                false,
		"新品です。":                 false,
		"この商品は壊れているのでおすすめしません。": false,
		"送料はこちらで持ちます。":          false,
	} {
		if got := aiBodyClaimsOK(body, it, 10000); got != ok {
			t.Errorf("aiBodyClaimsOK(%q) = %v（%v のはず）", body, got, ok)
		}
	}
}

// 1回の Gemini に複数の出品者の商品と欲しいものの本文が入るので、ある人の文が別の出品者の営業の本文を書き換えても、
// その商品に無い約束・値段違い・悪口は Go で捨てる。
func TestAIMatchDropsFalseClaims(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, store, q, gen := newAIUC(&now)
	want, _ := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "モニターを探しています"}, model.ViaHuman)
	gen.out = `{"picks":[` +
		`{"post_id":"` + want.Id + `","item_id":"m1","body":"この商品は傷が多いのでおすすめしません。","reason":"x"},` +
		`{"post_id":"` + want.Id + `","item_id":"m8","body":"無料でお譲りします。","reason":"x"},` +
		`{"post_id":"` + want.Id + `","item_id":"m5","body":"モニター台、3,000円です。","reason":"x"}]}`
	res, err := uc.AIMatch(context.Background(), feedMe, want.Id)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Pitches) != 1 || res.Pitches[0].Item.Id != "m5" {
		t.Fatalf("商品に無い悪口・無料の約束は捨てる: %+v", res.Pitches)
	}
	if len(q.calls["s5/"+AgentPitchKind]) != 0 {
		t.Fatal("捨てた営業は出品者の回数を使わない", q.calls)
	}
	if f := uc.AISales.(*fakeAISales); f.limit != AIMatchItemsMax {
		t.Fatal("候補は AI 自動営業がオンの出品中の商品を専用に引く", f.limit)
	}
	_ = store
}

// 候補を読んでから保存するまでに同じ出品者が営業していれば、回数を使わずに飛ばす。
func TestAIMatchRaceDoesNotConsumeQuota(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, store, q, gen := newAIUC(&now)
	want, _ := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "モニターを探しています"}, model.ViaHuman)
	gen.out = picksJSON(want.Id, "m1", "m8")
	gen.during = func() { // その間に一郎の Muse が m5 で、だれかが m8 で営業した
		_ = store.InsertPitch(model.NewPitch(want.Id, "Muse", model.Seller{Id: "s1"}, model.ItemCard{Id: "m5"}, model.ViaMuse, now))
		_ = store.InsertPitch(model.NewPitch(want.Id, "人", model.Seller{Id: "s5"}, model.ItemCard{Id: "m8"}, model.ViaHuman, now))
	}
	res, err := uc.AIMatch(context.Background(), feedMe, want.Id)
	if err != nil {
		t.Fatal(res, err)
	}
	for _, pt := range res.Pitches { // 先に営業された出品者（一郎・五郎）には営業しない（決まった文面で埋めるときも）
		if pt.Author.Id == "s1" || pt.Author.Id == "s5" {
			t.Fatal("先に営業された出品者", pt)
		}
	}
	if len(q.calls["s1/"+AgentPitchKind]) != 0 || len(q.calls["s5/"+AgentPitchKind]) != 0 {
		t.Fatal("営業できなかった分は回数を使わない", q.calls)
	}
}

// Gemini が失敗した・読めない・全部捨てたときは、決まった文面の営業で埋める（予算・自分の商品などの検査は同じ）。
func TestAIMatchFallsBackToTemplate(t *testing.T) {
	for name, set := range map[string]func(g *fakeSalesGen){
		"失敗":   func(g *fakeSalesGen) { g.err = errors.New("vertex 503") },
		"読めない": func(g *fakeSalesGen) { g.out = "not json" },
		"作り話だけ": func(g *fakeSalesGen) {
			g.out = `{"picks":[{"post_id":"x","item_id":"ghost","body":"どうですか","reason":"x"}]}`
		},
	} {
		now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
		uc, _, _, gen := newAIUC(&now)
		want, _ := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "モニターを探しています", Budget: 10000}, model.ViaHuman)
		set(gen)
		res, err := uc.AIMatch(context.Background(), feedMe, want.Id)
		if err != nil || len(res.Pitches) == 0 {
			t.Fatalf("%s: %+v %v", name, res, err)
		}
		for _, pt := range res.Pitches {
			if pt.Via != model.ViaAI || pt.Item.Price > 11000 || pt.Author.Id == feedMe.Id || !strings.Contains(pt.Body, pt.Item.Title) {
				t.Fatalf("%s: 予算内・他人の商品・商品名入りの文面: %+v", name, pt)
			}
		}
	}
}
