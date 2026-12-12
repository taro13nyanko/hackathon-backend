package usecase

import (
	"fmt"
	"log"
	"math"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hackathon-backend/model"
)

// LinkMatch の追加（API追加仕様_2026-12-12）：閲覧数・いいね・プロフィール・評価★・つながり・
// Muse の権限スイッチと行動ログ・「あなたの欲しいものに合う出品」。返信の下書きは draft.go。
//
//   - 閲覧数は「本人以外のログイン中の人が、1日（日本時間）1回」。重複は DB の主キーで止める。
//   - 評価はその商品を買った人だけ、1回だけ。評価される人（ratee）は出品者。
//   - つながりは向きが逆の組も同じ1組として扱う（requester→addressee と addressee→requester の両方を見る）。
//   - エージェントの投稿・営業・下書きは本人の権限スイッチ（agent_settings）に従い、成功したら agent_logs に1行書く。
//   - 非公開（hidden）の商品は、合う出品・プロフィールの一覧に出さない。

// 長さ・個数。
const (
	PlaceMax       = 50
	BudgetMax      = 9_999_999
	TagsMax        = 5
	TagMax         = 20
	FeedQueryMax   = 100
	HeadlineMax    = 100
	BioMax         = 300
	RatingMax      = 200
	PlacesMax      = 200
	AgentLogMax    = 50
	AgentLogLimit  = 20
	RecentTitles   = 5
	SuggestionsMax = 5
	MatchesMax     = 5
	AgentLogSumMax = 200
)

// 回数。
const (
	SocialPerMinute   = 20 // つながり・プロフィールの書き込み（1人1分）
	PostLikePerMinute = 60 // 投稿へのいいね（1人1分）
	AgentPitchDayCap  = 30 // daily_pitch_max がいくつでも、1日の営業はこれまで
)

// jst は「1日1回」の日付の区切り（日本時間）。
var jst = time.FixedZone("JST", 9*60*60)

// dayOf は t の日本時間の日付（YYYY-MM-DD）。
func dayOf(t time.Time) string { return t.In(jst).Format("2006-01-02") }

// LinkStore は usecase が DB に求める LinkMatch の操作（本物は dao.LinkDao）。
type LinkStore interface {
	// PostStats は投稿ごとの閲覧数・いいねの数・viewerId がいいね済みか（viewerId が空なら liked は false）。
	PostStats(postIds []string, viewerId string) (map[string]model.PostStats, error)
	// RecordPostView は閲覧を1回記録する（同じ人・同じ投稿・同じ日はもう記録しない）。
	RecordPostView(postId, viewerId, day string) error
	LikePost(postId, userId string, at time.Time) error // もう付いていれば何もしない
	UnlikePost(postId, userId string) error             // 付いていなくても成功

	// FindProfiles は一言と自己紹介（行が無い人は入らない）。
	FindProfiles(userIds []string) (map[string]model.ProfileText, error)
	SaveProfile(userId string, p model.ProfileText, at time.Time) error
	// RecordProfileView はプロフィールの閲覧を1回記録する（同じ人・同じ日はもう記録しない）。
	RecordProfileView(memberId, viewerId, day string) error
	// CountProfileViews は sinceDay（YYYY-MM-DD）以降の閲覧数。
	CountProfileViews(memberId, sinceDay string) (int, error)
	// PitchStats は営業した数と、そのうち投稿者が実際にその商品を買った数。
	PitchStats(userId string) (pitches, matched int, err error)
	// RatingStats は userId が受けた評価の★の合計と件数。
	RatingStats(userId string) (sum, count int, err error)
	// RecentTitles は売った商品・買った商品の名前（新しい順に n 件まで。非公開の商品は除く）。
	RecentTitles(userId string, n int) (sold, bought []string, err error)

	// ItemBuyer は商品を買った人（まだ売れていなければ空）。
	ItemBuyer(itemId string) (string, error)
	// InsertRating は評価を保存する。もうあれば model.ErrAlreadyRated。
	InsertRating(r model.Rating) error
	// FindRating は商品の評価（無ければ model.ErrNotFound）。
	FindRating(itemId string) (model.Rating, error)

	// FindConnections は a と b の間の行（向きはどちらも。0〜2行）。
	FindConnections(a, b string) ([]model.Connection, error)
	// InsertConnection は申請を保存する（同じ向きの行がもうあれば何もしない）。
	InsertConnection(c model.Connection) error
	// AcceptConnection は requester→addressee の申請を承認にする。
	AcceptConnection(requesterId, addresseeId string, at time.Time) error
	// DeleteConnection は a と b の間の行を両方の向きとも消す（無くても成功）。
	DeleteConnection(a, b string) error
	// ListConnections は userId が requester か addressee の行（名前付き）。
	ListConnections(userId string) ([]model.Connection, error)

	// AgentSettings は権限スイッチ（行が無ければ found=false）。
	AgentSettings(userId string) (s model.AgentSettings, found bool, err error)
	SaveAgentSettings(userId string, s model.AgentSettings) error
	InsertAgentLog(l model.AgentLog) error
	// ListAgentLogs は新しい順に limit 件まで。
	ListAgentLogs(userId string, limit int) ([]model.AgentLog, error)
}

// ---- タグ・場所 ----

// NormalizeTags はタグを整える：動く HTML を取り除き、前後の空白と先頭の #（全角の ＃ も）を外し、重複は1つにする。
// 0〜5個、各1〜20文字でなければ ok=false。nil は空の配列にする。
func NormalizeTags(in []string) ([]string, bool) {
	out := []string{}
	seen := map[string]bool{}
	for _, t := range in {
		s, ok := StripTags(t)
		if !ok {
			return nil, false
		}
		s = strings.TrimSpace(strings.TrimLeft(s, "#＃"))
		n := utf8.RuneCountInString(s)
		if n == 0 || n > TagMax {
			return nil, false
		}
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	if len(out) > TagsMax {
		return nil, false
	}
	return out, true
}

// cleanOptional は動く HTML を取り除き、0〜max 文字か確かめる（空でもよい）。
func cleanOptional(s string, max int) (string, bool) {
	out, ok := StripTags(s)
	if !ok || utf8.RuneCountInString(out) > max {
		return "", false
	}
	return out, true
}

// ---- 閲覧数・いいね ----

// attachStats は投稿に閲覧数・いいねを付ける（Link が無ければ 0 のまま）。
func (uc *FeedUsecase) attachStats(posts []model.FeedPost, viewer string) error {
	if uc.Link == nil || len(posts) == 0 {
		return nil
	}
	ids := make([]string, len(posts))
	for i, p := range posts {
		ids[i] = p.Id
	}
	stats, err := uc.Link.PostStats(ids, viewer)
	if err != nil {
		return err
	}
	for i := range posts {
		s := stats[posts[i].Id]
		posts[i].ViewCount, posts[i].LikeCount, posts[i].Liked = s.ViewCount, s.LikeCount, s.Liked
		if posts[i].Tags == nil {
			posts[i].Tags = []string{}
		}
	}
	return nil
}

// LikePost は me が投稿 postId にいいねする（liked=true）か外す（false）。何回呼んでも同じ結果。
func (uc *FeedUsecase) LikePost(me model.Member, postId string, liked bool) (model.PostLikeRes, error) {
	if me.Id == "" || postId == "" {
		return model.PostLikeRes{}, ErrInvalidInput
	}
	if !uc.LikeLimit.Allow(me.Id) {
		return model.PostLikeRes{}, ErrTooMany
	}
	if _, err := uc.Store.FindPost(postId); err != nil { // 無い・非公開の商品の offer は 404
		return model.PostLikeRes{}, err
	}
	var err error
	if liked {
		err = uc.Link.LikePost(postId, me.Id, uc.now().Truncate(time.Second))
	} else {
		err = uc.Link.UnlikePost(postId, me.Id)
	}
	if err != nil {
		return model.PostLikeRes{}, err
	}
	stats, err := uc.Link.PostStats([]string{postId}, me.Id)
	if err != nil {
		return model.PostLikeRes{}, err
	}
	return model.PostLikeRes{Liked: liked, LikeCount: stats[postId].LikeCount}, nil
}

// ---- プロフィール ----

// SaveProfile は一言（0〜100文字）と自己紹介（0〜300文字）を保存し、保存後の値を返す。
func (uc *FeedUsecase) SaveProfile(me model.Member, req model.ProfileText) (model.ProfileText, error) {
	if me.Id == "" {
		return model.ProfileText{}, ErrInvalidInput
	}
	h, ok1 := cleanOptional(req.Headline, HeadlineMax)
	b, ok2 := cleanOptional(req.Bio, BioMax)
	if !ok1 || !ok2 {
		return model.ProfileText{}, ErrInvalidInput
	}
	if !uc.Social.Allow(me.Id) {
		return model.ProfileText{}, ErrTooMany
	}
	p := model.ProfileText{Headline: h, Bio: b}
	if err := uc.Link.SaveProfile(me.Id, p, uc.now().Truncate(time.Second)); err != nil {
		return model.ProfileText{}, err
	}
	return p, nil
}

// fillProfile は LinkMatch の追加分をプロフィールに入れる（viewer の閲覧も記録する）。
func (uc *FeedUsecase) fillProfile(p *model.MemberProfile, viewer *model.Member, memberId string, connected bool) error {
	now := uc.now()
	me := viewerId(viewer)
	if me != "" && me != memberId {
		if err := uc.Link.RecordProfileView(memberId, me, dayOf(now)); err != nil {
			return err
		}
	}
	texts, err := uc.Link.FindProfiles([]string{memberId})
	if err != nil {
		return err
	}
	p.Headline, p.Bio = texts[memberId].Headline, texts[memberId].Bio
	if p.ProfileViewsWeek, err = uc.Link.CountProfileViews(memberId, dayOf(now.AddDate(0, 0, -6))); err != nil {
		return err
	}
	if p.PitchCount, p.MatchedCount, err = uc.Link.PitchStats(memberId); err != nil {
		return err
	}
	p.MatchRate = matchRate(p.MatchedCount, p.PitchCount)
	sum, n, err := uc.Link.RatingStats(memberId)
	if err != nil {
		return err
	}
	p.RatingCount, p.RatingAvg = n, ratingAvg(sum, n)
	conns, err := uc.Link.ListConnections(memberId)
	if err != nil {
		return err
	}
	for _, c := range conns {
		if c.Status == model.ConnAccepted {
			p.ConnectionCount++
		}
	}
	p.ConnectionState = model.StateNone
	if me != "" {
		if p.ConnectionState, err = uc.connectionState(me, memberId); err != nil {
			return err
		}
	}
	if p.RecentSold, p.RecentBought, err = uc.Link.RecentTitles(memberId, RecentTitles); err != nil {
		return err
	}
	if uc.AISales != nil {
		if p.AIPitchToday, err = uc.AISales.CountAIPitches(memberId, now.Add(-24*time.Hour)); err != nil {
			return err
		}
	}
	if p.RecentSold == nil {
		p.RecentSold = []string{}
	}
	if p.RecentBought == nil {
		p.RecentBought = []string{}
	}
	if connected {
		st, err := uc.Tokens.TokenStatus(memberId)
		if err != nil {
			return err
		}
		s, err := uc.agentSettings(memberId)
		if err != nil {
			return err
		}
		p.Agent = &model.AgentInfo{
			AllowPost: s.AllowPost, AllowPitch: s.AllowPitch, DailyPitchMax: s.DailyPitchMax, Places: s.Places, LastUsedAt: st.LastUsedAt,
		}
	}
	return nil
}

// matchRate は matched / pitches（営業0件なら nil）。
func matchRate(matched, pitches int) *float64 {
	if pitches <= 0 {
		return nil
	}
	r := float64(matched) / float64(pitches)
	return &r
}

// ratingAvg は★の平均（小数1桁に丸める。評価が無ければ nil）。
func ratingAvg(sum, n int) *float64 {
	if n <= 0 {
		return nil
	}
	a := math.Round(float64(sum)/float64(n)*10) / 10
	return &a
}

// ---- 評価★ ----

// Rate は me が商品 itemId（自分が買ったもの）の出品者を評価する。
// 売れていなければ 409 not_sold、買った人でなければ 403、2回目は 409 already_rated。
func (uc *FeedUsecase) Rate(me model.Member, itemId string, req model.RatingReq) (model.RatingRes, error) {
	if me.Id == "" || itemId == "" || req.Stars < 1 || req.Stars > 5 {
		return model.RatingRes{}, ErrInvalidInput
	}
	comment, ok := cleanOptional(req.Comment, RatingMax)
	if !ok {
		return model.RatingRes{}, ErrInvalidInput
	}
	it, err := uc.boughtItem(me, itemId)
	if err != nil {
		return model.RatingRes{}, err
	}
	if it.Seller == nil {
		return model.RatingRes{}, model.ErrNoSeller // 見本データ（出品者なし）は評価する相手がいない
	}
	if err := uc.Link.InsertRating(model.NewRating(itemId, me.Id, it.Seller.Id, req.Stars, comment, uc.now())); err != nil {
		return model.RatingRes{}, err
	}
	return model.RatingRes{Rated: true, Stars: req.Stars, Comment: comment}, nil
}

// MyRating は me が商品 itemId に付けた評価（買った本人だけ。それ以外は 403）。
func (uc *FeedUsecase) MyRating(me model.Member, itemId string) (model.RatingRes, error) {
	if me.Id == "" || itemId == "" {
		return model.RatingRes{}, ErrInvalidInput
	}
	if _, err := uc.boughtItem(me, itemId); err != nil {
		if err == model.ErrNotSold {
			return model.RatingRes{}, model.ErrForbidden // 買った人がまだいない＝本人ではない
		}
		return model.RatingRes{}, err
	}
	r, err := uc.Link.FindRating(itemId)
	if err == model.ErrNotFound {
		return model.RatingRes{Rated: false}, nil
	}
	if err != nil {
		return model.RatingRes{}, err
	}
	return model.RatingRes{Rated: true, Stars: r.Stars, Comment: r.Comment}, nil
}

// boughtItem は me が買った商品 itemId。無ければ 404、売れていなければ model.ErrNotSold、ほかの人が買ったなら 403。
func (uc *FeedUsecase) boughtItem(me model.Member, itemId string) (model.Item, error) {
	it, err := uc.Items.FindById(itemId, me.Id)
	if err != nil {
		return model.Item{}, err
	}
	buyer, err := uc.Link.ItemBuyer(itemId)
	if err != nil {
		return model.Item{}, err
	}
	if buyer == "" || it.Status != model.ItemSold {
		return model.Item{}, model.ErrNotSold
	}
	if buyer != me.Id {
		return model.Item{}, model.ErrForbidden
	}
	return it, nil
}

// ---- つながり ----

// stateOf は me から見た other との関係（rows は FindConnections の結果）。
// 両方の向きに申請がある（同時に申請した）ときは pending_in（もう一度 connect すれば承認になる）。
func stateOf(me string, rows []model.Connection) string {
	in, out := false, false
	for _, c := range rows {
		switch {
		case c.Status == model.ConnAccepted:
			return model.StateConnected
		case c.RequesterId == me:
			out = true
		default:
			in = true
		}
	}
	switch {
	case in:
		return model.StatePendingIn
	case out:
		return model.StatePendingOut
	}
	return model.StateNone
}

func (uc *FeedUsecase) connectionState(me, other string) (string, error) {
	if me == other {
		return model.StateSelf, nil
	}
	rows, err := uc.Link.FindConnections(me, other)
	if err != nil {
		return "", err
	}
	return stateOf(me, rows), nil
}

// Connect は相手から申請が来ていれば承認し、無ければ申請する。自分は 400、いない人は 404。
func (uc *FeedUsecase) Connect(me model.Member, otherId string) (model.ConnectionStateRes, error) {
	if me.Id == "" || otherId == "" || otherId == me.Id {
		return model.ConnectionStateRes{}, ErrInvalidInput
	}
	if !uc.Social.Allow(me.Id) {
		return model.ConnectionStateRes{}, ErrTooMany
	}
	if _, err := uc.Store.FindMember(otherId); err != nil {
		return model.ConnectionStateRes{}, err
	}
	state, err := uc.connectionState(me.Id, otherId)
	if err != nil {
		return model.ConnectionStateRes{}, err
	}
	if state == model.StateNone {
		if err := uc.Link.InsertConnection(model.NewConnection(me.Id, otherId, uc.now())); err != nil {
			return model.ConnectionStateRes{}, err
		}
		// 同じ瞬間に相手も申請していたら pending_in になるので、下で承認する
		if state, err = uc.connectionState(me.Id, otherId); err != nil {
			return model.ConnectionStateRes{}, err
		}
	}
	if state == model.StatePendingIn {
		if err := uc.Link.AcceptConnection(otherId, me.Id, uc.now().Truncate(time.Second)); err != nil {
			return model.ConnectionStateRes{}, err
		}
		state = model.StateConnected
	}
	return model.ConnectionStateRes{State: state}, nil
}

// Disconnect は申請の取り消し・断る・つながりを外す（無くても成功）。
func (uc *FeedUsecase) Disconnect(me model.Member, otherId string) (model.ConnectionStateRes, error) {
	if me.Id == "" || otherId == "" || otherId == me.Id {
		return model.ConnectionStateRes{}, ErrInvalidInput
	}
	if !uc.Social.Allow(me.Id) {
		return model.ConnectionStateRes{}, ErrTooMany
	}
	if err := uc.Link.DeleteConnection(me.Id, otherId); err != nil {
		return model.ConnectionStateRes{}, err
	}
	return model.ConnectionStateRes{State: model.StateNone}, nil
}

// Connections は自分のつながり・届いた申請・出した申請。
func (uc *FeedUsecase) Connections(me model.Member) (model.ConnectionsRes, error) {
	res := model.ConnectionsRes{Connected: []model.ConnectionPerson{}, Incoming: []model.ConnectionPerson{}, Outgoing: []model.ConnectionPerson{}}
	rows, err := uc.Link.ListConnections(me.Id)
	if err != nil {
		return res, err
	}
	ids := []string{}
	for _, c := range rows {
		ids = append(ids, c.RequesterId, c.AddresseeId)
	}
	texts, err := uc.Link.FindProfiles(ids)
	if err != nil {
		return res, err
	}
	seen := map[string]bool{}
	for _, c := range rows {
		other, name := c.AddresseeId, c.AddresseeName
		if other == me.Id {
			other, name = c.RequesterId, c.RequesterName
		}
		if seen[other] && c.Status != model.ConnAccepted {
			continue
		}
		p := model.ConnectionPerson{Id: other, DisplayName: name, Headline: texts[other].Headline, Since: c.CreatedAt}
		switch {
		case c.Status == model.ConnAccepted:
			if c.AcceptedAt != nil {
				p.Since = *c.AcceptedAt
			}
			res.Connected = append(res.Connected, p)
		case c.RequesterId == me.Id:
			res.Outgoing = append(res.Outgoing, p)
		default:
			res.Incoming = append(res.Incoming, p)
		}
		seen[other] = true
	}
	// つながっている人は申請の一覧から除く
	conn := map[string]bool{}
	for _, p := range res.Connected {
		conn[p.Id] = true
	}
	res.Incoming = dropPeople(res.Incoming, conn)
	res.Outgoing = dropPeople(res.Outgoing, conn)
	for _, l := range [][]model.ConnectionPerson{res.Connected, res.Incoming, res.Outgoing} {
		sort.SliceStable(l, func(i, j int) bool { return l[i].Since.After(l[j].Since) })
	}
	return res, nil
}

func dropPeople(l []model.ConnectionPerson, drop map[string]bool) []model.ConnectionPerson {
	out := []model.ConnectionPerson{}
	for _, p := range l {
		if !drop[p.Id] {
			out = append(out, p)
		}
	}
	return out
}

// Suggestions は「つながりませんか」の候補（最大5人）。最近投稿・営業した人のうち、自分でもなく、つながり・申請中でもない人。
// 自分の欲しいものに営業してくれた人を先に出す。
func (uc *FeedUsecase) Suggestions(me model.Member) ([]model.ConnectionSuggestion, error) {
	out := []model.ConnectionSuggestion{}
	rows, err := uc.Link.ListConnections(me.Id)
	if err != nil {
		return nil, err
	}
	skip := map[string]bool{me.Id: true}
	for _, c := range rows {
		skip[c.RequesterId], skip[c.AddresseeId] = true, true
	}
	type cand struct {
		id, name, reason string
	}
	var cands []cand
	add := func(s model.Seller, reason string) {
		if s.Id == "" || skip[s.Id] {
			return
		}
		skip[s.Id] = true
		cands = append(cands, cand{s.Id, s.DisplayName, reason})
	}
	// 1. 自分の欲しいものに営業した人（新しい営業から）
	mine, err := uc.Store.ListPosts(model.FeedQuery{AuthorId: me.Id, Kind: model.FeedWant, Limit: ProfileWants})
	if err != nil {
		return nil, err
	}
	if len(mine) > 0 {
		ids := make([]string, len(mine))
		for i, p := range mine {
			ids[i] = p.Id
		}
		byPost, err := uc.Store.ListPitches(ids)
		if err != nil {
			return nil, err
		}
		var pitches []model.Pitch
		for _, ps := range byPost {
			pitches = append(pitches, ps...)
		}
		sort.Slice(pitches, func(i, j int) bool { return pitches[i].Id > pitches[j].Id })
		for _, pt := range pitches {
			add(pt.Author, "あなたの欲しいものに営業しました")
		}
	}
	// 2. 最近投稿した人（新しい順）
	recent, err := uc.Store.ListPosts(model.FeedQuery{Limit: FeedMaxLimit})
	if err != nil {
		return nil, err
	}
	for _, p := range recent {
		if p.Kind == model.FeedWant {
			add(p.Author, "最近、欲しいものを投稿しました")
		} else {
			add(p.Author, "最近、出品を紹介しました")
		}
	}
	// 3. 最近の投稿に営業した人
	if len(recent) > 0 {
		ids := make([]string, len(recent))
		for i, p := range recent {
			ids[i] = p.Id
		}
		byPost, err := uc.Store.ListPitches(ids)
		if err != nil {
			return nil, err
		}
		for _, p := range recent {
			for i := len(byPost[p.Id]) - 1; i >= 0; i-- {
				add(byPost[p.Id][i].Author, "最近、欲しいものに営業しました")
			}
		}
	}
	if len(cands) > SuggestionsMax {
		cands = cands[:SuggestionsMax]
	}
	ids := make([]string, len(cands))
	for i, c := range cands {
		ids[i] = c.id
	}
	texts, err := uc.Link.FindProfiles(ids)
	if err != nil {
		return nil, err
	}
	for _, c := range cands {
		out = append(out, model.ConnectionSuggestion{Id: c.id, DisplayName: c.name, Headline: texts[c.id].Headline, Reason: c.reason})
	}
	return out, nil
}

// ---- Muse の権限スイッチと行動ログ ----

// agentSettings は userId の権限スイッチ（行が無い・Link が無ければ既定値）。
func (uc *FeedUsecase) agentSettings(userId string) (model.AgentSettings, error) {
	if uc.Link == nil {
		return defaultSettings(), nil
	}
	s, found, err := uc.Link.AgentSettings(userId)
	if err != nil {
		return model.AgentSettings{}, err
	}
	if !found {
		return defaultSettings(), nil
	}
	return s, nil
}

// AgentSettings は GET /me/agent-settings。
func (uc *FeedUsecase) AgentSettings(me model.Member) (model.AgentSettings, error) {
	return uc.agentSettings(me.Id)
}

// SaveAgentSettings は PUT /me/agent-settings（全項目が必要）。
func (uc *FeedUsecase) SaveAgentSettings(me model.Member, req model.AgentSettingsReq) (model.AgentSettings, error) {
	if me.Id == "" || req.AllowPost == nil || req.AllowPitch == nil || req.AllowDraft == nil || req.DailyPitchMax == nil ||
		req.Places == nil || req.PriceMarginPct == nil || req.MinCondition == nil || req.AIAutoPitch == nil {
		return model.AgentSettings{}, ErrInvalidInput
	}
	places, ok := cleanOptional(*req.Places, PlacesMax)
	if !ok || *req.DailyPitchMax < 1 || *req.DailyPitchMax > 15 || *req.PriceMarginPct < 0 || *req.PriceMarginPct > 50 {
		return model.AgentSettings{}, ErrInvalidInput
	}
	switch *req.MinCondition {
	case model.ConditionAny, model.ConditionGood, model.ConditionLikeNew:
	default:
		return model.AgentSettings{}, ErrInvalidInput
	}
	if !uc.Social.Allow(me.Id) {
		return model.AgentSettings{}, ErrTooMany
	}
	at := uc.now().Truncate(time.Second)
	s := model.AgentSettings{
		AllowPost: *req.AllowPost, AllowPitch: *req.AllowPitch, AllowDraft: *req.AllowDraft,
		DailyPitchMax: *req.DailyPitchMax, Places: places, PriceMarginPct: *req.PriceMarginPct, MinCondition: *req.MinCondition,
		AIAutoPitch: *req.AIAutoPitch, UpdatedAt: &at,
	}
	if err := uc.Link.SaveAgentSettings(me.Id, s); err != nil {
		return model.AgentSettings{}, err
	}
	return s, nil
}

// AgentLog は GET /me/agent-log（新しい順、limit は 1〜50）。
func (uc *FeedUsecase) AgentLog(me model.Member, limit int) ([]model.AgentLog, error) {
	if limit == 0 {
		limit = AgentLogLimit
	}
	if limit < 1 || limit > AgentLogMax {
		return nil, ErrInvalidInput
	}
	logs, err := uc.Link.ListAgentLogs(me.Id, limit)
	if err != nil {
		return nil, err
	}
	if logs == nil {
		logs = []model.AgentLog{}
	}
	return logs, nil
}

// writeAgentLog はエージェントの行動を1行書く（書けなくても、もう済んだ行動は失敗にしない）。
func writeAgentLog(store LinkStore, userId, action, summary, targetId string, at time.Time) {
	if store == nil {
		return
	}
	if err := store.InsertAgentLog(model.NewAgentLog(userId, action, cutRunes(summary, AgentLogSumMax), targetId, at)); err != nil {
		log.Printf("fail: agent log, %v", err)
	}
}

// yen は 9800 → "¥9,800"。
func yen(n int) string {
	s := fmt.Sprint(n)
	if n < 0 {
		return "¥" + s
	}
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return "¥" + b.String()
}

// agentRulesFor は守ること（共通＋本人の設定から作る分）。
func agentRulesFor(s model.AgentSettings) []string {
	rules := append([]string{}, agentRules...)
	places := s.Places
	if strings.TrimSpace(places) == "" {
		places = "（未設定。場所は本人に確かめる）"
	}
	rules = append(rules,
		"受け渡し場所は places の中から選ぶ："+places,
		fmt.Sprintf("営業する商品は、相手の予算（budget）の %d%% 超までの値段のものだけ（budget が 0 なら指定なし）。", s.PriceMarginPct),
	)
	if s.MinCondition != model.ConditionAny && s.MinCondition != "" {
		rules = append(rules, "商品の状態が min_condition（"+s.MinCondition+"）以上のものだけ営業する。")
	}
	return rules
}

// ---- 右の列「あなたの欲しいものに合う出品」 ----

// MatchTerms は欲しいものの本文とタグから、商品名・説明と照らす語（2文字以上）を取り出す。
// 本文は文字の種類（漢字・カタカナ・英数字）の切れ目で分け、ひらがなと記号は区切りとして捨てる。タグはそのまま1語。
func MatchTerms(body string, tags []string) []string {
	seen := map[string]bool{}
	out := []string{}
	add := func(s string) {
		s = strings.ToLower(strings.TrimSpace(s))
		if utf8.RuneCountInString(s) < 2 || seen[s] {
			return
		}
		seen[s] = true
		out = append(out, s)
	}
	for _, t := range tags {
		add(t)
	}
	class := func(r rune) int {
		switch {
		case r == 'ー' || unicode.In(r, unicode.Katakana):
			return 1
		case unicode.In(r, unicode.Han):
			return 2
		case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			return 3
		case unicode.IsLetter(r) && !unicode.In(r, unicode.Hiragana):
			return 3 // 全角の英字など
		case unicode.IsDigit(r):
			return 3
		}
		return 0
	}
	var cur []rune
	curClass := 0
	flush := func() {
		if len(cur) > 0 {
			add(string(cur))
		}
		cur = cur[:0]
	}
	for _, r := range body {
		c := class(r)
		if c == 0 || c != curClass {
			flush()
		}
		curClass = c
		if c != 0 {
			cur = append(cur, r)
		}
	}
	flush()
	return out
}

// Matches は me の欲しいものに合う、出品中・公開中・自分以外の商品（新しい順に最大5件）。
func (uc *FeedUsecase) Matches(me model.Member) ([]model.MatchCard, error) {
	out := []model.MatchCard{}
	wants, err := uc.Store.ListPosts(model.FeedQuery{AuthorId: me.Id, Kind: model.FeedWant, Limit: ProfileWants})
	if err != nil {
		return nil, err
	}
	type want struct {
		post  model.FeedPost
		terms []string
	}
	var ws []want
	for _, p := range wants {
		if t := MatchTerms(p.Body, p.Tags); len(t) > 0 {
			ws = append(ws, want{p, t})
		}
	}
	if len(ws) == 0 {
		return out, nil
	}
	items, err := uc.Items.FindAll(model.ItemQuery{ViewerId: me.Id}) // 非公開（hidden）は入らない
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		if len(out) >= MatchesMax {
			break
		}
		if it.Status != model.ItemOnSale || it.IsHidden() || (it.Seller != nil && it.Seller.Id == me.Id) {
			continue
		}
		text := strings.ToLower(it.Title + "\n" + it.Description)
	found:
		for _, w := range ws {
			for _, term := range w.terms {
				if strings.Contains(text, term) {
					out = append(out, model.MatchCard{
						ItemCard: model.CardOf(it),
						Reason:   "あなたの欲しいもの「" + cutRunes(w.post.Body, 30) + "」に合う（" + term + "）",
						WantId:   w.post.Id,
					})
					break found
				}
			}
		}
	}
	return out, nil
}
