package usecase

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"hackathon-backend/gemini"
	"hackathon-backend/model"
)

// fakeLink は LinkStore と DraftStore の代わり（DB の主キー・UNIQUE と同じ決まりをメモリで真似る）。
type fakeLink struct {
	views        map[string]bool // post|viewer|day
	likes        map[string]bool // post|user
	profiles     map[string]model.ProfileText
	profileViews map[string]bool // member|viewer|day
	pitches      map[string][2]int
	ratings      map[string]model.Rating
	buyers       map[string]string // item → buyer
	sold         map[string][]string
	conns        []model.Connection
	settings     map[string]model.AgentSettings
	logs         []model.AgentLog
	drafts       []model.Draft
	msgs         map[string][]model.Message
}

func newFakeLink() *fakeLink {
	return &fakeLink{
		views: map[string]bool{}, likes: map[string]bool{}, profiles: map[string]model.ProfileText{},
		profileViews: map[string]bool{}, pitches: map[string][2]int{}, ratings: map[string]model.Rating{},
		buyers: map[string]string{}, sold: map[string][]string{}, settings: map[string]model.AgentSettings{},
		msgs: map[string][]model.Message{},
	}
}

func (f *fakeLink) PostStats(ids []string, viewer string) (map[string]model.PostStats, error) {
	out := map[string]model.PostStats{}
	for _, id := range ids {
		s := model.PostStats{}
		for k := range f.views {
			if strings.HasPrefix(k, id+"|") {
				s.ViewCount++
			}
		}
		for k := range f.likes {
			if strings.HasPrefix(k, id+"|") {
				s.LikeCount++
			}
		}
		s.Liked = f.likes[id+"|"+viewer]
		out[id] = s
	}
	return out, nil
}
func (f *fakeLink) RecordPostView(p, v, day string) error {
	f.views[p+"|"+v+"|"+day] = true
	return nil
}
func (f *fakeLink) LikePost(p, u string, _ time.Time) error { f.likes[p+"|"+u] = true; return nil }
func (f *fakeLink) UnlikePost(p, u string) error            { delete(f.likes, p+"|"+u); return nil }
func (f *fakeLink) FindProfiles(ids []string) (map[string]model.ProfileText, error) {
	out := map[string]model.ProfileText{}
	for _, id := range ids {
		if p, ok := f.profiles[id]; ok {
			out[id] = p
		}
	}
	return out, nil
}
func (f *fakeLink) SaveProfile(u string, p model.ProfileText, _ time.Time) error {
	f.profiles[u] = p
	return nil
}
func (f *fakeLink) RecordProfileView(m, v, day string) error {
	f.profileViews[m+"|"+v+"|"+day] = true
	return nil
}
func (f *fakeLink) CountProfileViews(m, since string) (int, error) {
	n := 0
	for k := range f.profileViews {
		parts := strings.Split(k, "|")
		if parts[0] == m && parts[2] >= since {
			n++
		}
	}
	return n, nil
}
func (f *fakeLink) PitchStats(u string) (int, int, error) {
	return f.pitches[u][0], f.pitches[u][1], nil
}
func (f *fakeLink) RatingStats(u string) (int, int, error) {
	sum, n := 0, 0
	for _, r := range f.ratings {
		if r.RateeId == u {
			sum += r.Stars
			n++
		}
	}
	return sum, n, nil
}
func (f *fakeLink) RecentTitles(u string, n int) ([]string, []string, error) {
	return f.sold[u], nil, nil
}
func (f *fakeLink) ItemBuyer(item string) (string, error) { return f.buyers[item], nil }
func (f *fakeLink) InsertRating(r model.Rating) error {
	if _, ok := f.ratings[r.ItemId]; ok {
		return model.ErrAlreadyRated
	}
	f.ratings[r.ItemId] = r
	return nil
}
func (f *fakeLink) FindRating(item string) (model.Rating, error) {
	if r, ok := f.ratings[item]; ok {
		return r, nil
	}
	return model.Rating{}, model.ErrNotFound
}
func (f *fakeLink) FindConnections(a, b string) ([]model.Connection, error) {
	out := []model.Connection{}
	for _, c := range f.conns {
		if (c.RequesterId == a && c.AddresseeId == b) || (c.RequesterId == b && c.AddresseeId == a) {
			out = append(out, c)
		}
	}
	return out, nil
}
func (f *fakeLink) InsertConnection(c model.Connection) error {
	for _, x := range f.conns {
		if x.RequesterId == c.RequesterId && x.AddresseeId == c.AddresseeId {
			return nil
		}
	}
	c.RequesterName, c.AddresseeName = "名:"+c.RequesterId, "名:"+c.AddresseeId
	f.conns = append(f.conns, c)
	return nil
}
func (f *fakeLink) AcceptConnection(r, a string, at time.Time) error {
	for i, c := range f.conns {
		if c.RequesterId == r && c.AddresseeId == a && c.Status == model.ConnPending {
			f.conns[i].Status = model.ConnAccepted
			f.conns[i].AcceptedAt = &at
		}
	}
	return nil
}
func (f *fakeLink) DeleteConnection(a, b string) error {
	out := []model.Connection{}
	for _, c := range f.conns {
		if !((c.RequesterId == a && c.AddresseeId == b) || (c.RequesterId == b && c.AddresseeId == a)) {
			out = append(out, c)
		}
	}
	f.conns = out
	return nil
}
func (f *fakeLink) ListConnections(u string) ([]model.Connection, error) {
	out := []model.Connection{}
	for _, c := range f.conns {
		if c.RequesterId == u || c.AddresseeId == u {
			out = append(out, c)
		}
	}
	return out, nil
}
func (f *fakeLink) AgentSettings(u string) (model.AgentSettings, bool, error) {
	s, ok := f.settings[u]
	return s, ok, nil
}
func (f *fakeLink) SaveAgentSettings(u string, s model.AgentSettings) error {
	f.settings[u] = s
	return nil
}
func (f *fakeLink) InsertAgentLog(l model.AgentLog) error { f.logs = append(f.logs, l); return nil }
func (f *fakeLink) ListAgentLogs(u string, limit int) ([]model.AgentLog, error) {
	out := []model.AgentLog{}
	for i := len(f.logs) - 1; i >= 0 && len(out) < limit; i-- {
		if f.logs[i].UserId == u {
			out = append(out, f.logs[i])
		}
	}
	return out, nil
}

// DraftStore
func (f *fakeLink) InsertDraft(d model.Draft) error { f.drafts = append(f.drafts, d); return nil }
func (f *fakeLink) ListOpenDrafts(c, u string) ([]model.Draft, error) {
	out := []model.Draft{}
	for i := len(f.drafts) - 1; i >= 0; i-- {
		d := f.drafts[i]
		if d.ConversationId == c && d.UserId == u && d.Status == model.DraftOpen {
			out = append(out, d)
		}
	}
	return out, nil
}
func (f *fakeLink) FindDraft(id string) (model.Draft, error) {
	for _, d := range f.drafts {
		if d.Id == id {
			return d, nil
		}
	}
	return model.Draft{}, model.ErrNotFound
}
func (f *fakeLink) SetDraftStatus(id, from, to string) (bool, error) {
	for i, d := range f.drafts {
		if d.Id == id && d.Status == from {
			f.drafts[i].Status = to
			return true, nil
		}
	}
	return false, nil
}
func (f *fakeLink) TrimOpenDrafts(c, u string, keep int) error {
	open, _ := f.ListOpenDrafts(c, u)
	for i := keep; i < len(open); i++ {
		f.SetDraftStatus(open[i].Id, model.DraftOpen, model.DraftDiscarded)
	}
	return nil
}
func (f *fakeLink) LatestMessages(c string, n int) ([]model.Message, error) {
	ms := f.msgs[c]
	if len(ms) > n {
		ms = ms[len(ms)-n:]
	}
	return ms, nil
}

func linkOf(uc *FeedUsecase) *fakeLink { return uc.Link.(*fakeLink) }

func TestNormalizeTags(t *testing.T) {
	got, ok := NormalizeTags([]string{"#モニター", " ＃27インチ ", "モニター", "##研究室"})
	if !ok || strings.Join(got, ",") != "モニター,27インチ,研究室" {
		t.Fatalf("# を外して重複は1つ: %v %v", got, ok)
	}
	if got, ok := NormalizeTags(nil); !ok || got == nil || len(got) != 0 {
		t.Fatalf("nil は []: %#v", got)
	}
	for name, in := range map[string][]string{
		"空のタグ":   {"#"},
		"長すぎ":    {strings.Repeat("あ", TagMax+1)},
		"6個":     {"a", "b", "c", "d", "e", "f"},
		"閉じていない": {"<script"},
	} {
		if _, ok := NormalizeTags(in); ok {
			t.Errorf("%s は通さない", name)
		}
	}
	if got, ok := NormalizeTags([]string{"a", "b", "c", "d", "e", "#a"}); !ok || len(got) != 5 {
		t.Fatalf("重複をまとめて5個なら通す: %v %v", got, ok)
	}
}

func TestPostExtraFields(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, _, _ := newFeedUC(&now)
	p, err := uc.CreatePost(feedMe, model.FeedPostReq{
		Kind: model.FeedWant, Body: "モニター", Place: " 駒場<img src=x onerror=alert(1)> ", Budget: 10000, Tags: []string{"#モニター"},
	}, model.ViaHuman)
	if err != nil || p.Place != "駒場" || p.Budget != 10000 || len(p.Tags) != 1 || p.Tags[0] != "モニター" {
		t.Fatalf("%+v %v", p, err)
	}
	for name, req := range map[string]model.FeedPostReq{
		"場所が長すぎ": {Kind: model.FeedWant, Body: "x", Place: strings.Repeat("あ", PlaceMax+1)},
		"予算が負":   {Kind: model.FeedWant, Body: "x", Budget: -1},
		"予算が大きい": {Kind: model.FeedWant, Body: "x", Budget: BudgetMax + 1},
		"タグが6個":  {Kind: model.FeedWant, Body: "x", Tags: []string{"a", "b", "c", "d", "e", "f"}},
	} {
		if _, err := uc.CreatePost(feedMe, req, model.ViaHuman); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	pt, err := uc.CreatePitch(feedU2, p.Id, model.PitchReq{ItemId: "monitor", Body: "どうぞ", Place: "本郷"}, model.ViaHuman)
	if err != nil || pt.Place != "本郷" {
		t.Fatalf("%+v %v", pt, err)
	}
	if _, err := uc.CreatePitch(feedU3, p.Id, model.PitchReq{ItemId: "monitor2", Body: "x", Place: strings.Repeat("a", PlaceMax+1)}, model.ViaHuman); !errors.Is(err, ErrInvalidInput) {
		t.Fatal(err)
	}
	if _, err := uc.Feed(nil, model.FeedQuery{Q: strings.Repeat("a", FeedQueryMax+1)}); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("q が長すぎ", err)
	}
}

// 閲覧数は本人以外のログイン中の人が1日1回。未ログイン・投稿者本人は数えない。
func TestPostViewsDedupe(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, _, _ := newFeedUC(&now)
	p, _ := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "x"}, model.ViaHuman)
	view := func(v *model.Member) int {
		t.Helper()
		got, err := uc.Post(v, p.Id)
		if err != nil {
			t.Fatal(err)
		}
		return got.ViewCount
	}
	if n := view(nil); n != 0 {
		t.Fatalf("未ログイン: %d", n)
	}
	if n := view(&feedMe); n != 0 {
		t.Fatalf("投稿者本人: %d", n)
	}
	if n := view(&feedU2); n != 1 {
		t.Fatalf("1回目: %d", n)
	}
	if n := view(&feedU2); n != 1 {
		t.Fatalf("同じ日の2回目は数えない: %d", n)
	}
	now = now.Add(15 * time.Hour) // 日本時間で翌日
	if n := view(&feedU2); n != 2 {
		t.Fatalf("翌日: %d", n)
	}
	if n := view(&feedU3); n != 3 {
		t.Fatalf("別の人: %d", n)
	}
	posts, _ := uc.Feed(nil, model.FeedQuery{})
	if posts[0].ViewCount != 3 || posts[0].Tags == nil {
		t.Fatalf("一覧にも付く: %+v", posts[0])
	}
}

func TestPostLikes(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, _, _ := newFeedUC(&now)
	p, _ := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "x"}, model.ViaHuman)
	for i := 0; i < 2; i++ {
		if res, err := uc.LikePost(feedU2, p.Id, true); err != nil || !res.Liked || res.LikeCount != 1 {
			t.Fatalf("いいね（%d回目）: %+v %v", i+1, res, err)
		}
	}
	got, _ := uc.Post(&feedU2, p.Id)
	if !got.Liked || got.LikeCount != 1 {
		t.Fatalf("%+v", got)
	}
	if got, _ := uc.Post(&feedU3, p.Id); got.Liked {
		t.Fatal("ほかの人は liked=false")
	}
	if res, err := uc.LikePost(feedU2, p.Id, false); err != nil || res.Liked || res.LikeCount != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := uc.LikePost(feedU2, "nope", true); !errors.Is(err, model.ErrNotFound) {
		t.Fatal(err)
	}
}

// エージェントの権限スイッチ・1日の営業の上限・行動ログ。
func TestAgentPermissions(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, store, _ := newFeedUC(&now)
	link := linkOf(uc)
	b := func(v bool) *bool { return &v }
	i := func(v int) *int { return &v }
	str := func(v string) *string { return &v }
	req := model.AgentSettingsReq{AllowPost: b(false), AllowPitch: b(false), AllowDraft: b(false), DailyPitchMax: i(2),
		Places: str("駒場<b onclick=x>図書館</b>"), PriceMarginPct: i(20), MinCondition: str(model.ConditionGood), AIAutoPitch: b(true)}
	s, err := uc.SaveAgentSettings(feedMe, req)
	if err != nil || s.Places != "駒場図書館</b>" && s.Places != "駒場図書館" || s.UpdatedAt == nil {
		t.Fatalf("%+v %v", s, err)
	}
	bad := req
	bad.DailyPitchMax = i(16)
	if _, err := uc.SaveAgentSettings(feedMe, bad); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("daily_pitch_max は 1〜15", err)
	}
	bad = req
	bad.MinCondition = nil
	if _, err := uc.SaveAgentSettings(feedMe, bad); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("全項目が要る", err)
	}
	bad = req
	bad.AIAutoPitch = nil
	if _, err := uc.SaveAgentSettings(feedMe, bad); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("ai_auto_pitch も要る", err)
	}
	if !s.AIAutoPitch {
		t.Fatal("ai_auto_pitch を保存する", s)
	}

	want, _ := uc.CreatePost(feedU2, model.FeedPostReq{Kind: model.FeedWant, Body: "ライト"}, model.ViaHuman)
	want2, _ := uc.CreatePost(feedU3, model.FeedPostReq{Kind: model.FeedWant, Body: "ライト"}, model.ViaHuman)
	want3, _ := uc.CreatePost(feedU3, model.FeedPostReq{Kind: model.FeedWant, Body: "ライト2"}, model.ViaHuman)
	if _, err := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "x"}, model.ViaMuse); !errors.Is(err, model.ErrAgentNotAllowed) {
		t.Fatal("allow_post=false", err)
	}
	if _, err := uc.CreatePitch(feedMe, want.Id, model.PitchReq{ItemId: "lamp", Body: "x"}, model.ViaMuse); !errors.Is(err, model.ErrAgentNotAllowed) {
		t.Fatal("allow_pitch=false", err)
	}
	if _, err := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "画面からは書ける"}, model.ViaHuman); err != nil {
		t.Fatal(err)
	}
	if len(link.logs) != 0 {
		t.Fatalf("失敗と画面からの分はログに書かない: %+v", link.logs)
	}

	req.AllowPost, req.AllowPitch = b(true), b(true)
	if _, err := uc.SaveAgentSettings(feedMe, req); err != nil {
		t.Fatal(err)
	}
	p, err := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedOffer, Body: "紹介", ItemId: "lamp"}, model.ViaMuse)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []model.FeedPost{want, want2} {
		if _, err := uc.CreatePitch(feedMe, w.Id, model.PitchReq{ItemId: "lamp", Body: "x"}, model.ViaMuse); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := uc.CreatePitch(feedMe, want3.Id, model.PitchReq{ItemId: "lamp", Body: "x"}, model.ViaMuse); !errors.Is(err, ErrTooMany) {
		t.Fatal("daily_pitch_max=2 の3件目", err)
	}
	if len(store.pitches) != 2 {
		t.Fatal(len(store.pitches))
	}
	logs, err := uc.AgentLog(feedMe, 0)
	if err != nil || len(logs) != 3 {
		t.Fatalf("%+v %v", logs, err)
	}
	if logs[0].Action != model.AgentActionPitch || logs[0].Summary != "鈴木さんの投稿に「デスクライト ¥1,500」を営業" || logs[0].TargetId != want2.Id {
		t.Fatalf("新しい順・summary: %+v", logs[0])
	}
	if logs[2].Action != model.AgentActionPost || logs[2].TargetId != p.Id {
		t.Fatalf("%+v", logs[2])
	}
	if _, err := uc.AgentLog(feedMe, 51); !errors.Is(err, ErrInvalidInput) {
		t.Fatal(err)
	}

	ctx, err := uc.AgentContext(feedMe)
	if err != nil || ctx.Limits.PitchesPerDay != 2 || ctx.Settings.PriceMarginPct != 20 || !strings.Contains(strings.Join(ctx.Rules, "\n"), "20%") {
		t.Fatalf("%+v %v", ctx, err)
	}
	if pitchDayMax(model.AgentSettings{DailyPitchMax: 99}) != AgentPitchDayCap {
		t.Fatal("30 まで")
	}
	if g, _ := uc.AgentSettings(feedU2); !g.AllowPost || g.DailyPitchMax != 10 || g.MinCondition != "any" || g.UpdatedAt != nil {
		t.Fatalf("行が無ければ既定値: %+v", g)
	}
}

func TestRatings(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, _, _ := newFeedUC(&now)
	link := linkOf(uc)
	link.buyers["sold"] = "u2" // me の「皿」を u2 が買った
	if _, err := uc.Rate(feedU2, "lamp", model.RatingReq{Stars: 5}); !errors.Is(err, model.ErrNotSold) {
		t.Fatal("売れていない", err)
	}
	if _, err := uc.Rate(feedU3, "sold", model.RatingReq{Stars: 5}); !errors.Is(err, model.ErrForbidden) {
		t.Fatal("買った人だけ", err)
	}
	if _, err := uc.Rate(feedU2, "sold", model.RatingReq{Stars: 6}); !errors.Is(err, ErrInvalidInput) {
		t.Fatal(err)
	}
	if _, err := uc.Rate(feedU2, "nope", model.RatingReq{Stars: 5}); !errors.Is(err, model.ErrNotFound) {
		t.Fatal(err)
	}
	if r, err := uc.MyRating(feedU2, "sold"); err != nil || r.Rated {
		t.Fatalf("%+v %v", r, err)
	}
	r, err := uc.Rate(feedU2, "sold", model.RatingReq{Stars: 4, Comment: " 丁寧でした<script>x</script> "})
	if err != nil || !r.Rated || r.Stars != 4 || r.Comment != "丁寧でしたx" {
		t.Fatalf("%+v %v", r, err)
	}
	if link.ratings["sold"].RateeId != "me" || link.ratings["sold"].RaterId != "u2" {
		t.Fatalf("ratee は出品者: %+v", link.ratings["sold"])
	}
	if _, err := uc.Rate(feedU2, "sold", model.RatingReq{Stars: 1}); !errors.Is(err, model.ErrAlreadyRated) {
		t.Fatal("2回目", err)
	}
	if got, err := uc.MyRating(feedU2, "sold"); err != nil || !got.Rated || got.Stars != 4 {
		t.Fatalf("%+v %v", got, err)
	}
	for _, who := range []model.Member{feedMe, feedU3} {
		if _, err := uc.MyRating(who, "sold"); !errors.Is(err, model.ErrForbidden) {
			t.Fatalf("%s: %v", who.Id, err)
		}
	}
	if _, err := uc.MyRating(feedU2, "lamp"); !errors.Is(err, model.ErrForbidden) {
		t.Fatal("売れていない商品も 403", err)
	}
}

// つながりの状態は両方の向きから見る。
func TestConnections(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, _, _ := newFeedUC(&now)
	state := func(viewer model.Member, other string) string {
		t.Helper()
		p, err := uc.Profile(&viewer, other)
		if err != nil {
			t.Fatal(err)
		}
		return p.ConnectionState
	}
	if _, err := uc.Connect(feedMe, "me"); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("自分は 400", err)
	}
	if _, err := uc.Connect(feedMe, "nobody"); !errors.Is(err, model.ErrNotFound) {
		t.Fatal(err)
	}
	if state(feedMe, "me") != model.StateSelf || state(feedMe, "u2") != model.StateNone {
		t.Fatal("self / none")
	}
	if p, _ := uc.Profile(nil, "u2"); p.ConnectionState != model.StateNone {
		t.Fatal("未ログインは none")
	}
	if r, err := uc.Connect(feedMe, "u2"); err != nil || r.State != model.StatePendingOut {
		t.Fatalf("申請: %+v %v", r, err)
	}
	if r, _ := uc.Connect(feedMe, "u2"); r.State != model.StatePendingOut {
		t.Fatal("2回目も申請中のまま")
	}
	if state(feedMe, "u2") != model.StatePendingOut || state(feedU2, "me") != model.StatePendingIn {
		t.Fatal("向き")
	}
	in, _ := uc.Connections(feedU2)
	if len(in.Incoming) != 1 || in.Incoming[0].Id != "me" || len(in.Outgoing) != 0 || len(in.Connected) != 0 {
		t.Fatalf("%+v", in)
	}
	now = now.Add(time.Minute)
	if r, err := uc.Connect(feedU2, "me"); err != nil || r.State != model.StateConnected {
		t.Fatalf("相手から来ていれば承認: %+v %v", r, err)
	}
	if state(feedMe, "u2") != model.StateConnected || state(feedU2, "me") != model.StateConnected {
		t.Fatal("両方から connected")
	}
	c, _ := uc.Connections(feedMe)
	if len(c.Connected) != 1 || c.Connected[0].Id != "u2" || !c.Connected[0].Since.Equal(now) || len(c.Incoming)+len(c.Outgoing) != 0 {
		t.Fatalf("%+v", c)
	}
	if p, _ := uc.Profile(nil, "u2"); p.ConnectionCount != 1 {
		t.Fatal("connection_count")
	}
	// 相手の側から外しても消える
	if r, err := uc.Disconnect(feedU2, "me"); err != nil || r.State != model.StateNone {
		t.Fatal(r, err)
	}
	if state(feedMe, "u2") != model.StateNone {
		t.Fatal("外した")
	}
	if _, err := uc.Disconnect(feedU2, "me"); err != nil {
		t.Fatal("無くても成功", err)
	}
	// 同時に両方から申請した（行が2つ）→ もう一度 connect で承認
	link := linkOf(uc)
	link.InsertConnection(model.NewConnection("me", "u3", now))
	link.InsertConnection(model.NewConnection("u3", "me", now))
	if state(feedMe, "u3") != model.StatePendingIn {
		t.Fatal("両方の申請があれば pending_in")
	}
	if r, _ := uc.Connect(feedMe, "u3"); r.State != model.StateConnected {
		t.Fatal(r)
	}
	c, _ = uc.Connections(feedMe)
	if len(c.Connected) != 1 || len(c.Incoming)+len(c.Outgoing) != 0 {
		t.Fatalf("つながった人は申請の一覧に出さない: %+v", c)
	}
}

func TestSuggestions(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, _, _ := newFeedUC(&now)
	mine, _ := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "モニター"}, model.ViaHuman)
	uc.CreatePost(feedU2, model.FeedPostReq{Kind: model.FeedWant, Body: "本"}, model.ViaHuman)
	if _, err := uc.CreatePitch(feedU3, mine.Id, model.PitchReq{ItemId: "monitor2", Body: "どう"}, model.ViaHuman); err != nil {
		t.Fatal(err)
	}
	s, err := uc.Suggestions(feedMe)
	if err != nil || len(s) != 2 || s[0].Id != "u3" || s[0].Reason != "あなたの欲しいものに営業しました" || s[1].Id != "u2" {
		t.Fatalf("%+v %v", s, err)
	}
	uc.Connect(feedMe, "u3")
	if s, _ := uc.Suggestions(feedMe); len(s) != 1 || s[0].Id != "u2" {
		t.Fatalf("申請中は出さない: %+v", s)
	}
}

func TestProfileExtras(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, _, _ := newFeedUC(&now)
	link := linkOf(uc)
	if p, err := uc.Profile(nil, "u3"); err != nil || p.MatchRate != nil || p.RatingAvg != nil || p.RecentSold == nil || p.RecentBought == nil || p.Agent != nil {
		t.Fatalf("営業0件は null、配列は []: %+v %v", p, err)
	}
	link.pitches["u3"] = [2]int{3, 1}
	link.ratings["a"] = model.Rating{ItemId: "a", RateeId: "u3", Stars: 5}
	link.ratings["b"] = model.Rating{ItemId: "b", RateeId: "u3", Stars: 4}
	link.ratings["c"] = model.Rating{ItemId: "c", RateeId: "u3", Stars: 4}
	if _, err := uc.SaveProfile(feedU3, model.ProfileText{Headline: "情報系 B3", Bio: strings.Repeat("あ", BioMax+1)}); !errors.Is(err, ErrInvalidInput) {
		t.Fatal(err)
	}
	if got, err := uc.SaveProfile(feedU3, model.ProfileText{Headline: " 情報系 B3 ", Bio: "よろしく"}); err != nil || got.Headline != "情報系 B3" {
		t.Fatal(got, err)
	}
	uc.Profile(&feedMe, "u3")
	uc.Profile(&feedMe, "u3") // 同じ日は1回
	uc.Profile(&feedU3, "u3") // 本人は数えない
	now = now.Add(24 * time.Hour)
	uc.Profile(&feedMe, "u3")
	uc.IssueToken(feedU3)
	p, err := uc.Profile(&feedU2, "u3")
	if err != nil {
		t.Fatal(err)
	}
	if p.PitchCount != 3 || p.MatchedCount != 1 || p.MatchRate == nil || *p.MatchRate < 0.333 || *p.MatchRate > 0.334 {
		t.Fatalf("match_rate: %+v", p)
	}
	if p.RatingAvg == nil || *p.RatingAvg != 4.3 || p.RatingCount != 3 || p.Headline != "情報系 B3" || p.Bio != "よろしく" {
		t.Fatalf("評価・一言: %+v", p)
	}
	if p.ProfileViewsWeek != 3 {
		t.Fatalf("閲覧数: %d", p.ProfileViewsWeek)
	}
	if p.Agent == nil || !p.Agent.AllowPost || p.Agent.DailyPitchMax != 10 {
		t.Fatalf("連携中なら agent: %+v", p.Agent)
	}
	now = now.Add(7 * 24 * time.Hour)
	if p, _ := uc.Profile(nil, "u3"); p.ProfileViewsWeek != 0 {
		t.Fatalf("7日より前は数えない: %d", p.ProfileViewsWeek)
	}
}

func TestMatchTermsAndMatches(t *testing.T) {
	terms := MatchTerms("27インチのモニターを探しています。Dell が良い", []string{"研究室"})
	sort.Strings(terms)
	if strings.Join(terms, ",") != "27,dell,インチ,モニター,研究室" {
		t.Fatalf("%v", terms)
	}
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, _, _ := newFeedUC(&now)
	items := uc.Items.(*fakeItemStore)
	items.items = append(items.items,
		model.Item{Id: "hidmon", Title: "隠しモニター", Status: model.ItemOnSale, Seller: &model.Seller{Id: "u2"}, ModerationStatus: model.ModerationHidden},
		model.Item{Id: "soldmon", Title: "売れたモニター", Status: model.ItemSold, Seller: &model.Seller{Id: "u2"}, ModerationStatus: model.ModerationOK},
		model.Item{Id: "mymon", Title: "自分のモニター", Status: model.ItemOnSale, Seller: &model.Seller{Id: "me"}, ModerationStatus: model.ModerationOK},
	)
	if m, err := uc.Matches(feedMe); err != nil || m == nil || len(m) != 0 {
		t.Fatalf("欲しいものが無ければ []: %#v %v", m, err)
	}
	uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "モニターがほしい"}, model.ViaHuman)
	m, err := uc.Matches(feedMe)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, c := range m {
		ids = append(ids, c.Id)
		if c.Reason == "" || c.WantId == "" {
			t.Fatalf("%+v", c)
		}
	}
	sort.Strings(ids)
	if strings.Join(ids, ",") != "monitor,monitor2" {
		t.Fatalf("非公開・売れた・自分の商品は出さない: %v", ids)
	}
}

// ---- 返信の下書き ----

type fakeDraftGen struct {
	out string
	err error
}

func (g *fakeDraftGen) GenerateFromImages(context.Context, string, string, []gemini.Image) (string, error) {
	return g.out, g.err
}

func newDraftUC(now *time.Time) (*DraftUsecase, *fakeLink, *fakeDMStore) {
	link := newFakeLink()
	dm := &fakeDMStore{}
	return &DraftUsecase{
		Store: link, Link: link,
		DM:  &DMUsecase{Store: dm, Now: func() time.Time { return *now }},
		Gen: &fakeDraftGen{out: `{"body":"ありがとうございます。<script>x</script>明日はいかがですか"}`},
		Now: func() time.Time { return *now },
	}, link, dm
}

func TestDraftsUseDMRules(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, link, dm := newDraftUC(&now)
	b := model.Member{Id: "b", DisplayName: "買い手"}
	s := model.Member{Id: "s"}
	stranger := model.Member{Id: "x"}

	if _, err := uc.AgentDraft(stranger, "C1", model.DraftReq{Body: "x"}); !errors.Is(err, model.ErrNotFound) {
		t.Fatal("参加者でなければ 404", err)
	}
	if _, err := uc.AgentDraft(b, "C1", model.DraftReq{Body: ""}); !errors.Is(err, ErrInvalidInput) {
		t.Fatal(err)
	}
	var ids []string
	for i := 0; i < 4; i++ {
		now = now.Add(time.Second)
		d, err := uc.AgentDraft(b, "C1", model.DraftReq{Body: "下書き" + string(rune('A'+i))})
		if err != nil || d.Via != model.DraftViaMuse || d.ConversationId != "C1" {
			t.Fatal(d, err)
		}
		ids = append(ids, d.Id)
	}
	open, _ := uc.Drafts(b, "C1")
	if len(open) != DraftOpenMax || open[0].Id != ids[3] || open[2].Id != ids[1] {
		t.Fatalf("開いている下書きは3件まで（古いものから discarded）: %+v", open)
	}
	if len(link.logs) != 4 || link.logs[0].Action != model.AgentActionDraft {
		t.Fatalf("行動ログ: %+v", link.logs)
	}
	if got, _ := uc.Drafts(s, "C1"); len(got) != 0 {
		t.Fatal("相手の下書きは見えない")
	}
	if _, err := uc.Drafts(stranger, "C1"); !errors.Is(err, model.ErrForbidden) {
		t.Fatal(err)
	}
	if _, err := uc.Send(s, "C1", ids[3], model.DraftSendReq{}); !errors.Is(err, model.ErrNotFound) {
		t.Fatal("ほかの人の下書きは送れない", err)
	}
	if _, err := uc.Send(b, "C1", ids[0], model.DraftSendReq{}); !errors.Is(err, model.ErrNotFound) {
		t.Fatal("discarded は送れない", err)
	}
	// 書き換えた本文も DM の決まり（文字数）を通る。送れなければ下書きは open に戻る
	long := strings.Repeat("あ", MessageBodyMax+1)
	if _, err := uc.Send(b, "C1", ids[3], model.DraftSendReq{Body: &long}); !errors.Is(err, ErrInvalidInput) {
		t.Fatal(err)
	}
	if d, _ := link.FindDraft(ids[3]); d.Status != model.DraftOpen {
		t.Fatal("送れなかったら open のまま")
	}
	edited := "直した<img src=x onerror=alert(1)>本文"
	m, err := uc.Send(b, "C1", ids[3], model.DraftSendReq{Body: &edited})
	if err != nil || m.Body != "直した本文" || m.SenderId != "b" || len(dm.msgs) != 1 {
		t.Fatalf("DM と同じく動く HTML は除く: %+v %v", m, err)
	}
	if _, err := uc.Send(b, "C1", ids[3], model.DraftSendReq{}); !errors.Is(err, model.ErrNotFound) {
		t.Fatal("2回は送れない", err)
	}
	// DM の回数制限も効く
	uc.DM.Limit = &Limiter{Max: 1, Window: time.Minute}
	if _, err := uc.Send(b, "C1", ids[2], model.DraftSendReq{}); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.Send(b, "C1", ids[1], model.DraftSendReq{}); !errors.Is(err, ErrTooMany) {
		t.Fatal(err)
	}
	if r, err := uc.Discard(b, "C1", ids[1]); err != nil || r.Status != model.DraftDiscarded {
		t.Fatal(r, err)
	}
	if got, _ := uc.Drafts(b, "C1"); len(got) != 0 {
		t.Fatalf("%+v", got)
	}

	// allow_draft=false なら 403
	set := model.DefaultAgentSettings()
	set.AllowDraft = false
	link.settings["b"] = set
	if _, err := uc.AgentDraft(b, "C1", model.DraftReq{Body: "x"}); !errors.Is(err, model.ErrAgentNotAllowed) {
		t.Fatal(err)
	}
}

func TestGenerateDraftAndAgentConversations(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, link, _ := newDraftUC(&now)
	b := model.Member{Id: "b"}
	link.msgs["C1"] = []model.Message{{Id: "M1", SenderId: "s", Body: "こんにちは"}, {Id: "M2", SenderId: "b", Body: "買いたいです"}}
	d, err := uc.Generate(context.Background(), b, "C1")
	if err != nil || d.Via != model.DraftViaGemini || d.Body != "ありがとうございます。x明日はいかがですか" {
		t.Fatalf("%+v %v", d, err)
	}
	if _, err := uc.Generate(context.Background(), model.Member{Id: "x"}, "C1"); !errors.Is(err, model.ErrForbidden) {
		t.Fatal(err)
	}
	uc.Gen = &fakeDraftGen{out: "not json"}
	if _, err := uc.Generate(context.Background(), b, "C1"); !errors.Is(err, ErrAIOutput) {
		t.Fatal(err)
	}
	uc.GenLimit = &Limiter{Max: 1, Window: time.Minute}
	uc.Generate(context.Background(), b, "C1")
	if _, err := uc.Generate(context.Background(), b, "C1"); !errors.Is(err, ErrTooMany) {
		t.Fatal(err)
	}
	cs, err := uc.AgentConversations(b)
	if err != nil || len(cs) != 1 || len(cs[0].Messages) != 2 || cs[0].Messages[0].Mine || !cs[0].Messages[1].Mine {
		t.Fatalf("%+v %v", cs, err)
	}
	if cs, _ := uc.AgentConversations(model.Member{Id: "x"}); cs == nil || len(cs) != 0 {
		t.Fatal("0件は []")
	}
}
