package model

import (
	"errors"
	"time"
)

// ---- LinkMatch の追加（sql/012_linkmatch.sql、API追加仕様_2026-12-12） ----
//
// 営業フィードに、閲覧数・いいね・プロフィール・評価★・つながり・Muse の権限スイッチと行動ログ・返信の下書き・
// 「あなたの欲しいものに合う出品」を足す。

// PostStats は投稿ごとの閲覧数・いいね（一覧と詳細に付ける）。
type PostStats struct {
	ViewCount int
	LikeCount int
	Liked     bool
}

// PostLikeRes は PUT/DELETE /feed/posts/{id}/like。
type PostLikeRes struct {
	Liked     bool `json:"liked"`
	LikeCount int  `json:"like_count"`
}

// ProfileText は member_profiles の一言と自己紹介（PUT /me/profile のリクエストとレスポンス）。
type ProfileText struct {
	Headline string `json:"headline"` // 0〜100文字
	Bio      string `json:"bio"`      // 0〜300文字
}

// ---- 評価★ ----

// Rating は ratings の1行（1つの商品に1回、買った人が出品者を評価する）。
type Rating struct {
	ItemId    string
	RaterId   string
	RateeId   string
	Stars     int
	Comment   string
	CreatedAt time.Time
}

// NewRating は買った人 raterId から出品者 rateeId への評価。
func NewRating(itemId, raterId, rateeId string, stars int, comment string, at time.Time) Rating {
	return Rating{ItemId: itemId, RaterId: raterId, RateeId: rateeId, Stars: stars, Comment: comment, CreatedAt: stamp(at)}
}

// RatingReq は POST /items/{id}/rating。
type RatingReq struct {
	Stars   int    `json:"stars"`   // 1〜5
	Comment string `json:"comment"` // 0〜200文字
}

// RatingRes は GET/POST /items/{id}/rating（まだ評価していなければ rated=false・stars=0・comment=""）。
type RatingRes struct {
	Rated   bool   `json:"rated"`
	Stars   int    `json:"stars"`
	Comment string `json:"comment"`
}

// ---- つながり ----

// connections.status。
const (
	ConnPending  = "pending"
	ConnAccepted = "accepted"
)

// 見ている人から見た関係（MemberProfile.connection_state・POST /members/{id}/connect の state）。
const (
	StateSelf       = "self"
	StateNone       = "none"
	StatePendingOut = "pending_out" // 見ている人が申請中
	StatePendingIn  = "pending_in"  // 相手から申請が来ている
	StateConnected  = "connected"
)

// Connection は connections の1行（requester → addressee）。名前は dao が users から付ける。
type Connection struct {
	RequesterId   string
	AddresseeId   string
	Status        string
	CreatedAt     time.Time
	AcceptedAt    *time.Time
	RequesterName string
	AddresseeName string
}

// NewConnection は requester から addressee への申請。
func NewConnection(requesterId, addresseeId string, at time.Time) Connection {
	return Connection{RequesterId: requesterId, AddresseeId: addresseeId, Status: ConnPending, CreatedAt: stamp(at)}
}

// ConnectionStateRes は POST/DELETE /members/{id}/connect。
type ConnectionStateRes struct {
	State string `json:"state"`
}

// ConnectionPerson は GET /me/connections の各要素。
type ConnectionPerson struct {
	Id          string    `json:"id"`
	DisplayName string    `json:"display_name"`
	Headline    string    `json:"headline"`
	Since       time.Time `json:"since"` // connected は承認した時刻、申請中は申請した時刻
}

// ConnectionsRes は GET /me/connections。
type ConnectionsRes struct {
	Connected []ConnectionPerson `json:"connected"` // 承認時刻の新しい順
	Incoming  []ConnectionPerson `json:"incoming"`  // 相手からの申請（新しい順）
	Outgoing  []ConnectionPerson `json:"outgoing"`  // 自分の申請（新しい順）
}

// ConnectionSuggestion は GET /me/connection-suggestions の各要素。
type ConnectionSuggestion struct {
	Id          string `json:"id"`
	DisplayName string `json:"display_name"`
	Headline    string `json:"headline"`
	Reason      string `json:"reason"`
}

// ---- Muse の権限スイッチと行動ログ ----

// agent_settings.min_condition。
const (
	ConditionAny     = "any"
	ConditionGood    = "good"
	ConditionLikeNew = "like_new"
)

// AgentSettings は agent_settings（行が無ければ DefaultAgentSettings）。GET/PUT /me/agent-settings。
type AgentSettings struct {
	AllowPost      bool       `json:"allow_post"`
	AllowPitch     bool       `json:"allow_pitch"`
	AllowDraft     bool       `json:"allow_draft"`
	DailyPitchMax  int        `json:"daily_pitch_max"`  // 1〜15
	Places         string     `json:"places"`           // 受け渡しできる場所（0〜200文字）
	PriceMarginPct int        `json:"price_margin_pct"` // 相手の予算の何% 超までの商品を営業してよいか（0〜50）
	MinCondition   string     `json:"min_condition"`    // any / good / like_new
	AIAutoPitch    bool       `json:"ai_auto_pitch"`    // アプリの AI 営業担当が自動で営業してよいか
	UpdatedAt      *time.Time `json:"updated_at"`       // まだ保存していなければ null
}

// DefaultAgentSettings は行が無いときの既定値。
func DefaultAgentSettings() AgentSettings {
	return AgentSettings{
		AllowPost: true, AllowPitch: true, AllowDraft: true,
		DailyPitchMax: 10, Places: "", PriceMarginPct: 10, MinCondition: ConditionAny,
	}
}

// AgentSettingsReq は PUT /me/agent-settings（全項目を送る。足りなければ 400）。
type AgentSettingsReq struct {
	AllowPost      *bool   `json:"allow_post"`
	AllowPitch     *bool   `json:"allow_pitch"`
	AllowDraft     *bool   `json:"allow_draft"`
	DailyPitchMax  *int    `json:"daily_pitch_max"`
	Places         *string `json:"places"`
	PriceMarginPct *int    `json:"price_margin_pct"`
	MinCondition   *string `json:"min_condition"`
	AIAutoPitch    *bool   `json:"ai_auto_pitch"`
}

// AgentInfo は MemberProfile.agent（連携中のときだけ）。
type AgentInfo struct {
	AllowPost     bool       `json:"allow_post"`
	AllowPitch    bool       `json:"allow_pitch"`
	DailyPitchMax int        `json:"daily_pitch_max"`
	Places        string     `json:"places"`
	LastUsedAt    *time.Time `json:"last_used_at"`
}

// agent_logs.action。
const (
	AgentActionPost  = "post"
	AgentActionPitch = "pitch"
	AgentActionDraft = "draft"
)

// agent_logs.actor（だれが動いたか）。
const (
	ActorMuse = "muse" // 本人の Muse（外部のエージェント）
	ActorAI   = "ai"   // アプリの AI 営業担当
)

// AgentLog は agent_logs の1行（GET /me/agent-log の各要素）。
type AgentLog struct {
	Id        string    `json:"id"`
	UserId    string    `json:"-"`
	Actor     string    `json:"actor"` // muse / ai
	Action    string    `json:"action"`
	Summary   string    `json:"summary"`
	TargetId  string    `json:"target_id"`
	CreatedAt time.Time `json:"created_at"`
}

// NewAgentLog は Muse の行動1件。
func NewAgentLog(userId, action, summary, targetId string, at time.Time) AgentLog {
	return NewAgentLogBy(ActorMuse, userId, action, summary, targetId, at)
}

// NewAgentLogBy は actor（muse / ai）の行動1件。
func NewAgentLogBy(actor, userId, action, summary, targetId string, at time.Time) AgentLog {
	return AgentLog{Id: NewID(), UserId: userId, Actor: actor, Action: action, Summary: summary, TargetId: targetId, CreatedAt: stamp(at)}
}

// ---- 返信の下書き ----

// message_drafts.via・status。
const (
	DraftViaMuse   = "muse"
	DraftViaGemini = "gemini"

	DraftOpen      = "open"
	DraftSent      = "sent"
	DraftDiscarded = "discarded"
)

// Draft は message_drafts の1行。
type Draft struct {
	Id             string    `json:"id"`
	ConversationId string    `json:"conversation_id"`
	Body           string    `json:"body"`
	Via            string    `json:"via"` // muse / gemini
	CreatedAt      time.Time `json:"created_at"`
	UserId         string    `json:"-"`
	Status         string    `json:"-"`
}

// NewDraft は開いている（まだ送っていない）下書き。
func NewDraft(conversationId, userId, body, via string, at time.Time) Draft {
	return Draft{Id: NewID(), ConversationId: conversationId, UserId: userId, Body: body, Via: via, Status: DraftOpen, CreatedAt: stamp(at)}
}

// DraftReq は POST /agent/conversations/{id}/drafts。
type DraftReq struct {
	Body string `json:"body"` // 1〜1000文字
}

// DraftSendReq は POST /conversations/{id}/drafts/{draftId}/send（body があれば書き換えて送る）。
type DraftSendReq struct {
	Body *string `json:"body"`
}

// DraftDiscardRes は DELETE /conversations/{id}/drafts/{draftId}。
type DraftDiscardRes struct {
	Id     string `json:"id"`
	Status string `json:"status"`
}

// AgentMessage は GET /agent/conversations のメッセージ（自分が送ったかどうか付き）。
type AgentMessage struct {
	Id        string    `json:"id"`
	SenderId  string    `json:"sender_id"`
	Mine      bool      `json:"mine"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

// AgentConversation は GET /agent/conversations の各要素。
type AgentConversation struct {
	Id       string         `json:"id"`
	Partner  Seller         `json:"partner"`
	Item     *ItemCard      `json:"item"`     // 非公開の商品なら null
	Messages []AgentMessage `json:"messages"` // 最新20件を古い順
}

// ---- 右の列「あなたの欲しいものに合う出品」 ----

// MatchCard は GET /me/matches の各要素（ItemCard ＋ どの欲しいものに合うか）。
type MatchCard struct {
	ItemCard
	Reason string `json:"reason"`
	WantId string `json:"want_id"` // 合った欲しいものの投稿 ID
}

// LinkMatch のエラー。
var (
	ErrAgentNotAllowed = errors.New("agent not allowed") // 本人がエージェントに許していない（→ 403 agent_not_allowed）
	ErrAlreadyRated    = errors.New("already rated")     // 2回目の評価（→ 409）
	ErrNotSold         = errors.New("not sold")          // 売れていない商品の評価（→ 409）
)
