package usecase

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"time"
	"unicode/utf8"

	"hackathon-backend/model"
)

// 営業フィード（LinkedIn 風の新サービス）。model/feed.go に全体の説明がある。
//
// だれが書いても決まりは同じ（画面から＝via human、エージェントの API から＝via muse）：
//   - want（欲しいもの）は商品を付けない。offer（出品の紹介）は自分の出品中・公開中の商品を1つ付ける。
//   - 営業（pitch）は、ほかの人の want の投稿にだけ、自分の出品中・公開中の商品で付けられる。同じ投稿に同じ商品は1回まで。
//   - 本文は動く HTML を取り除いてから数える（投稿 500 文字・営業 300 文字まで）。
//   - エージェントの回数は DB（ai_calls）で数える（Cloud Run が何台でも同じ上限）。画面からはメモリで数える。

// 本文の長さ（文字数）。
const (
	FeedBodyMax  = 500
	PitchBodyMax = 300
)

// 一覧の件数。
const (
	FeedDefaultLimit  = 20
	FeedMaxLimit      = 50
	FeedPitchesInList = 3 // 一覧の各投稿に付ける営業（新しい方から）
	AgentOpenWants    = 50
	ProfileWants      = 20
)

// エージェントの上限（ai_calls の kind は16文字まで）。
const (
	AgentPostKind  = "feed_post"
	AgentPitchKind = "feed_pitch"
)

var (
	AgentPostWindows = []CallWindow{
		{Max: 5, Window: 10 * time.Minute},
		{Max: 20, Window: 24 * time.Hour},
	}
	AgentPitchWindows = []CallWindow{
		{Max: 10, Window: 10 * time.Minute},
		{Max: 30, Window: 24 * time.Hour},
	}
)

// FeedHumanPerMinute は画面から書くときの1人1分あたりの回数（投稿と営業を合わせて）。
const FeedHumanPerMinute = 20

// AgentTokenPrefix はエージェント用トークンの頭（Firebase の ID トークンと見分ける）。
const AgentTokenPrefix = "muse_"

// agentRules は GET /agent/context で返す、エージェントが守ること。
var agentRules = []string{
	"購入・支払い・受け渡しの約束はしない。決めるのは必ず本人。",
	"営業は相手の欲しいものに本当に合う商品だけ。合わなければ営業しない。",
	"同じ投稿に同じ商品で2回営業しない（API が 409 pitch_exists を返す）。",
	"商品の状態・値段は出品の内容と食い違うことを書かない。",
	"個人情報（電話番号・住所・メールアドレス）を書かない。",
}

// FeedStore は usecase が DB に求める操作（本物は dao.FeedDao）。
type FeedStore interface {
	InsertPost(p model.FeedPost) error
	// InsertPitch は営業を保存する。同じ投稿に同じ商品が既にあれば model.ErrPitchExists。
	InsertPitch(p model.Pitch) error
	// FindPost は投稿1件（営業は付けない）。無い・offer の商品が非公開なら model.ErrNotFound。
	FindPost(id string) (model.FeedPost, error)
	// ListPosts は投稿の一覧（新しい順。営業は付けない。offer の商品が非公開の投稿は除く）。
	ListPosts(q model.FeedQuery) ([]model.FeedPost, error)
	// ListPitches は投稿ごとの営業（古い順。商品が非公開の営業は除く）。
	ListPitches(postIds []string) (map[string][]model.Pitch, error)
	// FindMember はプロフィールに出す人（無ければ model.ErrNotFound）。
	FindMember(id string) (model.Seller, error)
	// CountTrades は売った数と買った数。
	CountTrades(userId string) (sold, bought int, err error)
}

// AgentTokenStore はエージェント用トークン（agent_tokens、1人1つ）。保存するのはハッシュだけ。
type AgentTokenStore interface {
	// SaveToken は userId のトークンを置き換える（前のトークンは使えなくなる）。
	SaveToken(userId, hash string, at time.Time) error
	DeleteToken(userId string) error
	TokenStatus(userId string) (model.AgentTokenStatus, error)
	// MemberByTokenHash はトークンの持ち主。使った時刻も記録する。無ければ model.ErrNotFound。
	MemberByTokenHash(hash string, at time.Time) (model.Member, error)
}

type FeedUsecase struct {
	Store  FeedStore
	Sent   SentPitchStore // 自分の営業の一覧（mypitches.go）。nil なら空
	Tokens AgentTokenStore
	Items  ItemStore
	Quota  CallQuota        // エージェントの回数（nil なら数えない）
	Limit  *Limiter         // 画面からの回数（nil なら無し）
	Now    func() time.Time // テストで時刻を固定するため
	// TextMod は投稿・営業の文の確認（textmod.go）。明らかに不適切な文は保存しない。nil なら確認しない
	TextMod TextModerator
	// Creator は Muse からの出品（agentitem.go。本物は ItemUsecase）。nil なら出品できない
	Creator ItemCreator

	// LinkMatch の追加（linkmatch.go）。Link が nil なら閲覧数・いいねは 0、権限スイッチは既定値（テスト用）
	Link      LinkStore
	LikeLimit *Limiter // 投稿へのいいね（nil なら無し）
	Social    *Limiter // つながり・プロフィール・権限スイッチの書き込み（nil なら無し）

	// AI 営業担当（aisales.go）。AISales が nil なら ai-match は 502、ai_pitch_today は 0
	AISales    AISalesStore
	SalesGen   ImageGenerator // 営業する商品を選ぶ（AISalesSchema）
	ComposeGen ImageGenerator // 走り書きを整える（ComposeSchema）

	// 営業をメッセージで届ける・AI のおすすめ営業（pitchdm.go）。DMs が nil なら届けない、PickGen が nil なら規則で並べる
	DMs     DMStore
	PickGen ImageGenerator // PitchPickSchema
}

func (uc *FeedUsecase) now() time.Time {
	if uc.Now != nil {
		return uc.Now()
	}
	return time.Now()
}

// ---- 読む ----

// Feed は投稿の一覧（新しい順）。各投稿に新しい方から3件の営業を付ける。viewer は pitched_by_me の計算に使う（nil なら false）。
func (uc *FeedUsecase) Feed(viewer *model.Member, q model.FeedQuery) ([]model.FeedPost, error) {
	if q.Kind != "" && q.Kind != model.FeedWant && q.Kind != model.FeedOffer {
		return nil, ErrInvalidInput
	}
	q.Q = strings.TrimSpace(q.Q)
	if utf8.RuneCountInString(q.Q) > FeedQueryMax {
		return nil, ErrInvalidInput
	}
	if q.Limit <= 0 {
		q.Limit = FeedDefaultLimit
	}
	if q.Limit > FeedMaxLimit {
		q.Limit = FeedMaxLimit
	}
	posts, err := uc.Store.ListPosts(q)
	if err != nil {
		return nil, err
	}
	return uc.attachPitches(posts, viewerId(viewer), FeedPitchesInList)
}

// Post は投稿1件と、付いた営業の全部（古い順）。
func (uc *FeedUsecase) Post(viewer *model.Member, id string) (model.FeedPost, error) {
	if id == "" {
		return model.FeedPost{}, ErrInvalidInput
	}
	p, err := uc.Store.FindPost(id)
	if err != nil {
		return model.FeedPost{}, err
	}
	// ログイン中で投稿者本人以外が開いたら閲覧数を+1（同じ人は同じ投稿に1日1回まで。重複は DB の主キーが止める）
	if me := viewerId(viewer); me != "" && me != p.Author.Id && uc.Link != nil {
		if err := uc.Link.RecordPostView(p.Id, me, dayOf(uc.now())); err != nil {
			return model.FeedPost{}, err
		}
	}
	out, err := uc.attachPitches([]model.FeedPost{p}, viewerId(viewer), 0)
	if err != nil {
		return model.FeedPost{}, err
	}
	return out[0], nil
}

// attachPitches は営業を付ける。keep が 0 なら全部、そうでなければ新しい方から keep 件（並びは古い順のまま）。
func (uc *FeedUsecase) attachPitches(posts []model.FeedPost, me string, keep int) ([]model.FeedPost, error) {
	if len(posts) == 0 {
		return []model.FeedPost{}, nil
	}
	ids := make([]string, len(posts))
	for i, p := range posts {
		ids[i] = p.Id
	}
	byPost, err := uc.Store.ListPitches(ids)
	if err != nil {
		return nil, err
	}
	for i := range posts {
		ps := byPost[posts[i].Id]
		posts[i].PitchCount = len(ps)
		posts[i].PitchedByMe = false
		for _, pt := range ps {
			if me != "" && pt.Author.Id == me {
				posts[i].PitchedByMe = true
			}
		}
		// 営業はメッセージで届くので、ほかの人の営業はフィードに出さない（投稿した本人と、営業した本人の分だけ）
		ps = visiblePitches(posts[i], ps, me)
		if keep > 0 && len(ps) > keep {
			ps = ps[len(ps)-keep:]
		}
		if ps == nil {
			ps = []model.Pitch{}
		}
		posts[i].Pitches = ps
	}
	if err := uc.attachStats(posts, me); err != nil {
		return nil, err
	}
	return posts, nil
}

// Profile は LinkedIn のプロフィール風の画面の中身。
func (uc *FeedUsecase) Profile(viewer *model.Member, memberId string) (model.MemberProfile, error) {
	if memberId == "" {
		return model.MemberProfile{}, ErrInvalidInput
	}
	m, err := uc.Store.FindMember(memberId)
	if err != nil {
		return model.MemberProfile{}, err
	}
	items, err := uc.sellable(memberId)
	if err != nil {
		return model.MemberProfile{}, err
	}
	wants, err := uc.Store.ListPosts(model.FeedQuery{AuthorId: memberId, Kind: model.FeedWant, Limit: ProfileWants})
	if err != nil {
		return model.MemberProfile{}, err
	}
	wants, err = uc.attachPitches(wants, viewerId(viewer), FeedPitchesInList)
	if err != nil {
		return model.MemberProfile{}, err
	}
	sold, bought, err := uc.Store.CountTrades(memberId)
	if err != nil {
		return model.MemberProfile{}, err
	}
	st, err := uc.Tokens.TokenStatus(memberId)
	if err != nil {
		return model.MemberProfile{}, err
	}
	p := model.MemberProfile{
		Member: m, MuseConnected: st.Connected, Items: items, Wants: wants, SoldCount: sold, BoughtCount: bought,
		ConnectionState: model.StateNone, RecentSold: []string{}, RecentBought: []string{},
	}
	if uc.Link != nil {
		if err := uc.fillProfile(&p, viewer, memberId, st.Connected); err != nil {
			return model.MemberProfile{}, err
		}
	}
	return p, nil
}

// sellable は userId の出品中・公開中の商品（新しい順）。営業・出品の紹介に使える商品。
func (uc *FeedUsecase) sellable(userId string) ([]model.ItemCard, error) {
	items, err := uc.Items.FindBySeller(userId)
	if err != nil {
		return nil, err
	}
	out := []model.ItemCard{}
	for _, it := range items {
		if it.Status == model.ItemOnSale && !it.IsHidden() {
			out = append(out, model.CardOf(it))
		}
	}
	return out, nil
}

// AgentContext はエージェントが次の行動を決めるための材料。
func (uc *FeedUsecase) AgentContext(me model.Member) (model.AgentContext, error) {
	items, err := uc.sellable(me.Id)
	if err != nil {
		return model.AgentContext{}, err
	}
	mine, err := uc.Store.ListPosts(model.FeedQuery{AuthorId: me.Id, Kind: model.FeedWant, Limit: ProfileWants})
	if err != nil {
		return model.AgentContext{}, err
	}
	mine, err = uc.attachPitches(mine, me.Id, 0)
	if err != nil {
		return model.AgentContext{}, err
	}
	all, err := uc.Store.ListPosts(model.FeedQuery{Kind: model.FeedWant, Limit: AgentOpenWants})
	if err != nil {
		return model.AgentContext{}, err
	}
	others := []model.FeedPost{}
	for _, p := range all {
		if p.Author.Id != me.Id {
			others = append(others, p)
		}
	}
	others, err = uc.attachPitches(others, me.Id, 0)
	if err != nil {
		return model.AgentContext{}, err
	}
	s, err := uc.agentSettings(me.Id)
	if err != nil {
		return model.AgentContext{}, err
	}
	return model.AgentContext{
		Me:        model.Seller{Id: me.Id, DisplayName: me.DisplayName},
		MyItems:   items,
		MyWants:   mine,
		OpenWants: others,
		Limits:    model.AgentLimits{PostsPerDay: AgentPostWindows[1].Max, PitchesPerDay: pitchDayMax(s)},
		Rules:     agentRulesFor(s),
		Settings:  s,
	}, nil
}

// ---- 書く ----

// CreatePost は投稿する。via は model.ViaHuman（画面）か model.ViaMuse（エージェント）。
func (uc *FeedUsecase) CreatePost(me model.Member, req model.FeedPostReq, via string) (model.FeedPost, error) {
	if me.Id == "" {
		return model.FeedPost{}, ErrInvalidInput
	}
	body, ok := cleanBody(req.Body, FeedBodyMax)
	if !ok {
		return model.FeedPost{}, ErrInvalidInput
	}
	place, okPlace := cleanOptional(req.Place, PlaceMax)
	tags, okTags := NormalizeTags(req.Tags)
	if !okPlace || !okTags || req.Budget < 0 || req.Budget > BudgetMax {
		return model.FeedPost{}, ErrInvalidInput
	}
	if err := uc.allowAgent(me, via, func(s model.AgentSettings) bool { return s.AllowPost }); err != nil {
		return model.FeedPost{}, err
	}
	var card *model.ItemCard
	switch req.Kind {
	case model.FeedWant:
		if strings.TrimSpace(req.ItemId) != "" {
			return model.FeedPost{}, ErrInvalidInput
		}
	case model.FeedOffer:
		c, err := uc.ownSellable(me, req.ItemId)
		if err != nil {
			return model.FeedPost{}, err
		}
		card = &c
	default:
		return model.FeedPost{}, ErrInvalidInput
	}
	if err := uc.take(me, via, AgentPostKind, AgentPostWindows); err != nil {
		return model.FeedPost{}, err
	}
	kind := "欲しいもの"
	if req.Kind == model.FeedOffer {
		kind = "出品の紹介"
	}
	if err := uc.checkText(kind, body, place, strings.Join(tags, " ")); err != nil {
		return model.FeedPost{}, err
	}
	p := model.NewFeedPost(req.Kind, body, model.Seller{Id: me.Id, DisplayName: me.DisplayName}, card, via, uc.now())
	p.Place, p.Budget, p.Tags = place, req.Budget, tags
	if err := uc.Store.InsertPost(p); err != nil {
		return model.FeedPost{}, err
	}
	if via == model.ViaMuse {
		summary := "欲しいもの「" + cutRunes(body, 40) + "」を投稿"
		if card != nil {
			summary = "「" + card.Title + " " + yen(card.Price) + "」を紹介する投稿"
		}
		writeAgentLog(uc.Link, me.Id, model.AgentActionPost, summary, p.Id, p.CreatedAt)
	}
	return p, nil
}

// CreatePitch は want の投稿 postId に、自分の出品中の商品で営業する。
func (uc *FeedUsecase) CreatePitch(me model.Member, postId string, req model.PitchReq, via string) (model.Pitch, error) {
	if me.Id == "" || postId == "" {
		return model.Pitch{}, ErrInvalidInput
	}
	body, ok := cleanBody(req.Body, PitchBodyMax)
	if !ok {
		return model.Pitch{}, ErrInvalidInput
	}
	place, ok := cleanOptional(req.Place, PlaceMax)
	if !ok {
		return model.Pitch{}, ErrInvalidInput
	}
	// 予算の超過の幅（price_margin_pct）は出品者の設定（無ければ既定の 10%）。Muse の書き込みは本人の許可も要る
	settings, err := uc.agentSettings(me.Id)
	if err != nil {
		return model.Pitch{}, err
	}
	if via == model.ViaMuse && !settings.AllowPitch {
		return model.Pitch{}, model.ErrAgentNotAllowed
	}
	post, err := uc.Store.FindPost(postId)
	if err != nil {
		return model.Pitch{}, err
	}
	if post.Kind != model.FeedWant {
		return model.Pitch{}, model.ErrNotWant
	}
	if post.Author.Id == me.Id {
		return model.Pitch{}, model.ErrOwnPost
	}
	card, err := uc.ownSellable(me, req.ItemId)
	if err != nil {
		return model.Pitch{}, err
	}
	// 営業できるのは「予算＋出品者が決めた超過の幅」までの商品だけ（Muse も画面からの人も。モデルに任せず Go で止める）
	if !withinBudget(card.Price, post.Budget, settings) {
		return model.Pitch{}, model.ErrOverBudget
	}
	// 同じ商品でもう営業していれば、回数を減らさずに 409（ループするエージェントが 429 に化けないように）。
	// 同時に来た分は DB の UNIQUE が止める
	existing, err := uc.Store.ListPitches([]string{postId})
	if err != nil {
		return model.Pitch{}, err
	}
	for _, pt := range existing[postId] {
		if pt.Item.Id == card.Id {
			return model.Pitch{}, model.ErrPitchExists
		}
	}
	// 1日の上限は本人が決めた daily_pitch_max（30 まで）。DB（ai_calls）で数える
	windows := AgentPitchWindows
	if via == model.ViaMuse {
		windows = []CallWindow{AgentPitchWindows[0], {Max: pitchDayMax(settings), Window: 24 * time.Hour}}
	}
	if err := uc.take(me, via, AgentPitchKind, windows); err != nil {
		return model.Pitch{}, err
	}
	if err := uc.checkText("営業", body, place); err != nil {
		return model.Pitch{}, err
	}
	pt := model.NewPitch(postId, body, model.Seller{Id: me.Id, DisplayName: me.DisplayName}, card, via, uc.now())
	pt.Place = place
	if err := uc.Store.InsertPitch(pt); err != nil {
		return model.Pitch{}, err
	}
	uc.deliverPitch(post, pt) // 営業はメッセージで届ける（pitchdm.go）
	if via == model.ViaMuse {
		summary := post.Author.DisplayName + "さんの投稿に「" + card.Title + " " + yen(card.Price) + "」を営業"
		writeAgentLog(uc.Link, me.Id, model.AgentActionPitch, summary, postId, pt.CreatedAt)
	}
	return pt, nil
}

// allowAgent は、エージェント（via=muse）の書き込みを本人が許しているか確かめる（画面からは何もしない）。
func (uc *FeedUsecase) allowAgent(me model.Member, via string, allowed func(model.AgentSettings) bool) error {
	if via != model.ViaMuse {
		return nil
	}
	s, err := uc.agentSettings(me.Id)
	if err != nil {
		return err
	}
	if !allowed(s) {
		return model.ErrAgentNotAllowed
	}
	return nil
}

// pitchDayMax はエージェントの1日の営業の上限（min(30, daily_pitch_max)）。
func pitchDayMax(s model.AgentSettings) int {
	return min(AgentPitchDayCap, max(1, s.DailyPitchMax))
}

// ownSellable は me の出品中・公開中の商品 itemId。
// 無い・非公開は 404、他人の商品は 403、売り切れは 409 already_sold。
func (uc *FeedUsecase) ownSellable(me model.Member, itemId string) (model.ItemCard, error) {
	it, err := findActive(uc.Items, strings.TrimSpace(itemId), me.Id)
	if err != nil {
		return model.ItemCard{}, err
	}
	if it.Seller == nil || it.Seller.Id != me.Id {
		return model.ItemCard{}, model.ErrForbidden
	}
	if it.Status != model.ItemOnSale {
		return model.ItemCard{}, model.ErrAlreadySold
	}
	return model.CardOf(it), nil
}

// take は回数を数える。エージェントは DB で、画面からはメモリで数える。管理者も数える（エージェントの暴走を止めるため）。
func (uc *FeedUsecase) take(me model.Member, via, kind string, windows []CallWindow) error {
	switch via {
	case model.ViaMuse:
		if uc.Quota == nil {
			return nil
		}
		ok, err := uc.Quota.Take(me.Id, kind, uc.now(), windows)
		if err != nil {
			return err
		}
		if !ok {
			return ErrTooMany
		}
		return nil
	case model.ViaHuman:
		if !uc.Limit.Allow(me.Id) {
			return ErrTooMany
		}
		return nil
	default:
		return ErrInvalidInput
	}
}

// cleanBody は動く HTML を取り除き、前後の空白を落として、1〜max 文字か確かめる。
func cleanBody(s string, max int) (string, bool) {
	out, ok := StripTags(s)
	if !ok {
		return "", false
	}
	n := utf8.RuneCountInString(out)
	if n == 0 || n > max {
		return "", false
	}
	return out, true
}

// ---- エージェント用トークン ----

// IssueToken は me のエージェント用トークンを新しく作る（前のトークンは使えなくなる）。値を返すのはこの1回だけ。
func (uc *FeedUsecase) IssueToken(me model.Member) (model.AgentTokenIssued, error) {
	if me.Id == "" {
		return model.AgentTokenIssued{}, ErrInvalidInput
	}
	if !uc.Limit.Allow("token:" + me.Id) {
		return model.AgentTokenIssued{}, ErrTooMany
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return model.AgentTokenIssued{}, err
	}
	token := AgentTokenPrefix + base64.RawURLEncoding.EncodeToString(b)
	at := uc.now().Truncate(time.Second)
	if err := uc.Tokens.SaveToken(me.Id, HashAgentToken(token), at); err != nil {
		return model.AgentTokenIssued{}, err
	}
	return model.AgentTokenIssued{Token: token, CreatedAt: at}, nil
}

// TokenStatus は連携しているか（トークンの値は返さない）。
func (uc *FeedUsecase) TokenStatus(me model.Member) (model.AgentTokenStatus, error) {
	return uc.Tokens.TokenStatus(me.Id)
}

// RevokeToken は連携を切る（トークンを消す）。
func (uc *FeedUsecase) RevokeToken(me model.Member) error {
	return uc.Tokens.DeleteToken(me.Id)
}

// AgentMember はエージェント用トークンの持ち主。形が違う・見つからないなら model.ErrNotFound。
func (uc *FeedUsecase) AgentMember(token string) (model.Member, error) {
	if !strings.HasPrefix(token, AgentTokenPrefix) || len(token) < len(AgentTokenPrefix)+40 || len(token) > 200 {
		return model.Member{}, model.ErrNotFound
	}
	return uc.Tokens.MemberByTokenHash(HashAgentToken(token), uc.now().Truncate(time.Second))
}

// HashAgentToken は保存・照合に使うトークンのハッシュ（SHA-256 の16進）。
func HashAgentToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
