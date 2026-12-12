package model

import (
	"errors"
	"time"
)

// ---- 営業フィード（LinkedIn 風の新サービス、sql/011_feed.sql） ----
//
// 投稿は2種類：
//   - want（欲しいもの）：「研究室用のモニターを探しています」のような投稿。商品は付けない。
//   - offer（出品の紹介）：自分の出品中の商品を1つ付けて紹介する投稿。
//
// want の投稿には、ほかの人が自分の出品中の商品で「営業（pitch）」を付けられる。
// 投稿・営業は、本人が画面から書く（via=human）か、本人の AI エージェント（Muse）が
// 個人用トークンで API から書く（via=muse）。購入は必ず本人が画面で確定する（エージェントの API に購入は無い）。

// 投稿の種類。
const (
	FeedWant  = "want"
	FeedOffer = "offer"
)

// だれが書いたか。
const (
	ViaHuman = "human" // 本人が画面から
	ViaMuse  = "muse"  // 本人の AI エージェントが API から
	ViaAI    = "ai"    // アプリに組み込まれた AI 営業担当（Gemini）が、出品者の代わりに
)

// ItemCard は投稿・営業に付ける商品の要約（一覧に出す分だけ）。
type ItemCard struct {
	Id            string `json:"id"`
	Title         string `json:"title"`
	Price         int    `json:"price"`
	Status        string `json:"status"` // on_sale / sold
	PhotoImageId  string `json:"photo_image_id"`
	PhotoAI       bool   `json:"photo_ai"` // 写真を AI が描いたか
	FigureImageId string `json:"figure_image_id"`
	HasFigure     bool   `json:"has_figure"` // 3D 模型の設計図が保存済みか
}

// FeedPost は投稿1件。
type FeedPost struct {
	Id          string    `json:"id"`
	Kind        string    `json:"kind"` // want / offer
	Body        string    `json:"body"`
	Author      Seller    `json:"author"`
	Item        *ItemCard `json:"item"` // offer のときだけ（want は null）
	Via         string    `json:"via"`  // human / muse
	CreatedAt   time.Time `json:"created_at"`
	PitchCount  int       `json:"pitch_count"`
	Pitches     []Pitch   `json:"pitches"`       // 古い順。一覧では新しい3件まで、詳細では全部
	PitchedByMe bool      `json:"pitched_by_me"` // ログイン中の本人がもう営業したか
	Place       string    `json:"place"`         // 受け渡し場所（空なら指定なし）
	Budget      int       `json:"budget"`        // 予算の上限（円、0＝指定なし）
	Tags        []string  `json:"tags"`          // タグ（# なし。無ければ []）
	ViewCount   int       `json:"view_count"`    // 閲覧数（本人以外のログイン中の人、1人1日1回）
	LikeCount   int       `json:"like_count"`
	Liked       bool      `json:"liked"` // ログイン中の本人がいいね済みか
}

// Pitch は want の投稿に付けた営業1件。
type Pitch struct {
	Id        string    `json:"id"`
	PostId    string    `json:"post_id"`
	Body      string    `json:"body"`
	Author    Seller    `json:"author"`
	Item      ItemCard  `json:"item"`
	Via       string    `json:"via"`
	CreatedAt time.Time `json:"created_at"`
	Place     string    `json:"place"` // 受け渡し場所（空なら指定なし）
}

// NewFeedPost は新しい投稿（itemId は offer のときだけ。want は空）。
func NewFeedPost(kind, body string, author Seller, item *ItemCard, via string, at time.Time) FeedPost {
	return FeedPost{
		Id:        NewID(),
		Kind:      kind,
		Body:      body,
		Author:    author,
		Item:      item,
		Via:       via,
		CreatedAt: stamp(at),
		Pitches:   []Pitch{},
		Tags:      []string{},
	}
}

// NewPitch は新しい営業。
func NewPitch(postId, body string, author Seller, item ItemCard, via string, at time.Time) Pitch {
	return Pitch{
		Id:        NewID(),
		PostId:    postId,
		Body:      body,
		Author:    author,
		Item:      item,
		Via:       via,
		CreatedAt: stamp(at),
	}
}

// CardOf は商品から一覧用の要約を作る。
func CardOf(it Item) ItemCard {
	return ItemCard{
		Id:            it.Id,
		Title:         it.Title,
		Price:         it.Price,
		Status:        it.Status,
		PhotoImageId:  it.PhotoImageId,
		PhotoAI:       it.PhotoAI,
		FigureImageId: it.FigureImageId,
		HasFigure:     len(it.Figure) > 0 && string(it.Figure) != "null",
	}
}

// FeedPostReq は POST /feed/posts・POST /agent/posts のリクエストボディ。
type FeedPostReq struct {
	Kind   string   `json:"kind"`    // want / offer
	Body   string   `json:"body"`    // 1〜500文字
	ItemId string   `json:"item_id"` // offer のときだけ（自分の出品中の商品）
	Place  string   `json:"place"`   // 受け渡し場所（0〜50文字）
	Budget int      `json:"budget"`  // 予算の上限（円、0＝指定なし、0〜9,999,999）
	Tags   []string `json:"tags"`    // 0〜5個、各1〜20文字。先頭の # は外し、重複は1つにする
}

// PitchReq は POST /feed/posts/{id}/pitches・POST /agent/posts/{id}/pitches のリクエストボディ。
type PitchReq struct {
	ItemId string `json:"item_id"` // 自分の出品中の商品
	Body   string `json:"body"`    // 1〜300文字
	Place  string `json:"place"`   // 受け渡し場所（0〜50文字）
}

// FeedQuery は GET /feed の条件。
type FeedQuery struct {
	Before   string // この ID より古い投稿（次のページ。空なら最新から）
	Limit    int
	Kind     string // want / offer（空なら両方）
	AuthorId string // この人の投稿だけ（空なら全員）
	Q        string // 本文・タグ・受け渡し場所の部分一致（空なら指定なし）
}

// MemberProfile は GET /members/{id}/profile（LinkedIn のプロフィール風の画面）。
type MemberProfile struct {
	Member        Seller     `json:"member"`
	MuseConnected bool       `json:"muse_connected"`
	Items         []ItemCard `json:"items"` // 出品中（非公開は除く、新しい順）
	Wants         []FeedPost `json:"wants"` // 欲しいものの投稿（新しい順、20件まで）
	SoldCount     int        `json:"sold_count"`
	BoughtCount   int        `json:"bought_count"`

	// LinkMatch の追加（sql/012_linkmatch.sql）
	Headline         string     `json:"headline"`
	Bio              string     `json:"bio"`
	ProfileViewsWeek int        `json:"profile_views_week"` // 直近7日の閲覧数
	PitchCount       int        `json:"pitch_count"`        // 営業した数
	MatchedCount     int        `json:"matched_count"`      // 営業した商品を、その投稿者が実際に買った数
	MatchRate        *float64   `json:"match_rate"`         // matched_count / pitch_count（営業0件なら null）
	RatingAvg        *float64   `json:"rating_avg"`         // 小数1桁（評価が無ければ null）
	RatingCount      int        `json:"rating_count"`
	ConnectionCount  int        `json:"connection_count"`
	ConnectionState  string     `json:"connection_state"` // self / none / pending_out / pending_in / connected
	RecentSold       []string   `json:"recent_sold"`      // 商品名、新しい順に5件まで
	RecentBought     []string   `json:"recent_bought"`
	Agent            *AgentInfo `json:"agent"`          // 連携していなければ null
	AIPitchToday     int        `json:"ai_pitch_today"` // 直近24時間に AI 営業担当がこの人の代わりにした営業の数
}

// AgentTokenStatus は GET /me/agent-token（トークンの値は返さない）。
type AgentTokenStatus struct {
	Connected  bool       `json:"connected"`
	CreatedAt  *time.Time `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

// AgentTokenIssued は POST /me/agent-token（トークンの値はこの1回だけ返す）。
type AgentTokenIssued struct {
	Token     string    `json:"token"`
	CreatedAt time.Time `json:"created_at"`
}

// AgentContext は GET /agent/context。エージェントが「何を投稿し、どこに営業するか」を決めるための材料。
type AgentContext struct {
	Me        Seller        `json:"me"`
	MyItems   []ItemCard    `json:"my_items"`   // 自分の出品中（営業に使える商品）
	MyWants   []FeedPost    `json:"my_wants"`   // 自分の欲しいもの（付いた営業も含む）
	OpenWants []FeedPost    `json:"open_wants"` // ほかの人の欲しいもの（新しい順。pitched_by_me で営業済みか分かる）
	Limits    AgentLimits   `json:"limits"`
	Rules     []string      `json:"rules"`    // エージェントが守ること（人が読める文）
	Settings  AgentSettings `json:"settings"` // 本人が決めた権限スイッチ（GET /me/agent-settings と同じ）
}

// AgentLimits はエージェントの上限（API の 429 の目安）。
type AgentLimits struct {
	PostsPerDay   int `json:"posts_per_day"`
	PitchesPerDay int `json:"pitches_per_day"`
}

// 営業フィードのエラー。
var (
	ErrPitchExists = errors.New("pitch exists") // 同じ投稿に同じ商品で2回営業した（→ 409）
	ErrOwnPost     = errors.New("own post")     // 自分の投稿に営業した（→ 409）
	ErrNotWant     = errors.New("not want")     // 欲しいもの以外の投稿に営業した（→ 409）
	ErrOverBudget  = errors.New("over budget")  // Muse の営業が予算（＋出品者が決めた超過の幅）を超えた（→ 422）
	ErrAIOff       = errors.New("ai off")       // AI 自動営業がオフ（→ 409 ai_off）
)

// ---- AI 営業担当（sql/013_ai_agent.sql） ----

// AIPitchesRes は POST /feed/posts/{id}/ai-match・POST /me/ai-pitch/run（AI が今回つくった営業。無ければ []）。
type AIPitchesRes struct {
	Pitches []Pitch `json:"pitches"`
}

// ComposeReq は POST /feed/compose（走り書き 1〜200文字）。
type ComposeReq struct {
	Text string `json:"text"`
}

// ComposeRes は POST /feed/compose（欲しいものの投稿の下書き）。
type ComposeRes struct {
	Body   string   `json:"body"`
	Budget int      `json:"budget"` // 0＝指定なし
	Tags   []string `json:"tags"`   // 5個まで（# なし）
	Place  string   `json:"place"`
}

// PitchPick は「AI のおすすめ営業」の1件（GET /me/pitch-picks）。
type PitchPick struct {
	Pitch          Pitch  `json:"pitch"`
	Reason         string `json:"reason"`          // 選んだ理由（1文）
	Want           string `json:"want"`            // 営業が届いた欲しいものの本文
	ConversationId string `json:"conversation_id"` // その営業が届いたやりとり（メッセージ）の ID。作れなければ空
}

// PitchPicksRes は GET /me/pitch-picks。
type PitchPicksRes struct {
	Picks []PitchPick `json:"picks"`
	ByAI  bool        `json:"by_ai"` // Gemini が選んだか（false なら決まった規則で並べた）
}

// SentPitch は自分が送った営業1件（GET /me/pitches）。誰の・どの欲しいものに・どの商品で営業したか。
type SentPitch struct {
	Pitch          Pitch  `json:"pitch"`
	To             Seller `json:"to"`              // 営業した相手（欲しいものを投稿した人）
	Want           string `json:"want"`            // 相手の欲しいものの本文
	Budget         int    `json:"budget"`          // 相手の予算（0＝指定なし）
	ConversationId string `json:"conversation_id"` // その営業が届いたやりとり（無ければ空）
}

// SentPitchesRes は GET /me/pitches。新しい順。
type SentPitchesRes struct {
	Pitches []SentPitch `json:"pitches"`
}
