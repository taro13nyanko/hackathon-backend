package controller

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"hackathon-backend/model"
	"hackathon-backend/usecase"
)

// FeedController は営業フィード（LinkedIn 風の新サービス）と、AI エージェント（Muse）用の API。
//
// 画面から（Firebase の ID トークン）：
//
//	GET    /feed                        投稿の一覧（ログイン不要）。?before=<投稿ID>&limit=&kind=want|offer&author=<users.id>&q=<本文・タグ・受け渡し場所の部分一致>
//	GET    /feed/posts/{id}             投稿1件と営業の全部（ログイン不要。ログイン中で投稿者以外なら閲覧数+1、1人1日1回）
//	POST   /feed/posts                  投稿する {kind, body, item_id?, place?, budget?, tags?} → 201
//	POST   /feed/posts/{id}/pitches     営業する {item_id, body, place?} → 201
//	PUT    /feed/posts/{id}/like        いいね → {liked, like_count}（DELETE で外す。どちらも何回でも同じ結果）
//	GET    /members/{id}/profile        プロフィール（ログイン不要。一言・閲覧数・営業の成約率・評価・つながり・Muse の設定つき）
//	POST   /members/{id}/connect        つながる（相手から申請が来ていれば承認、無ければ申請）→ {state}。自分は 400
//	DELETE /members/{id}/connect        申請の取り消し・断る・外す → {"state": "none"}
//	PUT    /me/profile                  一言・自己紹介 {headline, bio} → 保存後の値
//	GET    /me/connections              {connected, incoming, outgoing}
//	GET    /me/connection-suggestions   つながりの候補（5人まで、reason つき）
//	GET    /me/matches                  自分の欲しいものに合う出品（5件まで、ItemCard＋reason）
//	GET    /me/agent-settings           Muse の権限スイッチ（行が無ければ既定値）
//	PUT    /me/agent-settings           全項目を送る {allow_post, allow_pitch, allow_draft, daily_pitch_max, places, price_margin_pct, min_condition, ai_auto_pitch}
//	GET    /me/agent-log                Muse と AI 営業担当の行動ログ（新しい順、actor: muse / ai）。?limit=1〜50（既定20）
//	POST   /feed/posts/{id}/ai-match    AI 営業担当が欲しいものに営業しに来る → {pitches}（投稿者本人だけ 403、want 以外 409 not_want、
//	                                    1投稿1回。2回目は今ある via=ai の営業を返す。Gemini の失敗は 502 ai_unavailable。10分10回・1日40回）
//	POST   /me/ai-pitch/run             自分の AI 営業担当がほかの人の欲しいものに営業しに行く → {pitches}（ai_auto_pitch が false なら 409 ai_off。10分5回・1日20回）
//	POST   /feed/compose                走り書き {text 1〜200文字} → {body, budget, tags, place}（Gemini。10分10回・1日40回）
//	POST   /items/{id}/rating           出品者を評価 {stars 1〜5, comment} → 201。買った人だけ（403）、売れていない 409 not_sold、2回目 409 already_rated
//	GET    /items/{id}/rating           自分の評価 {rated, stars, comment}（買った本人だけ、ほかは 403）
//	GET    /conversations/{id}/drafts   自分の開いている返信の下書き（新しい順）
//	POST   /conversations/{id}/drafts/{draftId}/send  下書きを送る {body?}（DM の送信と同じ決まり）→ 201 Message
//	DELETE /conversations/{id}/drafts/{draftId}       下書きを捨てる → {id, status: "discarded"}
//	POST   /conversations/{id}/drafts/generate        直近のメッセージから Gemini で下書きを1つ作る → 201 Draft（1人1分5回）
//	GET    /me/agent-token              Muse と連携しているか（値は返さない）
//	POST   /me/agent-token              トークンを発行（値はこの1回だけ。前のトークンは無効になる）→ 201
//	DELETE /me/agent-token              連携を切る
//
// エージェントから（Authorization: Bearer muse_…、本人のトークン）：
//
//	GET    /agent/context               自分の出品中・自分の欲しいもの・ほかの人の欲しいもの・守ること
//	GET    /agent/feed                  GET /feed と同じ
//	POST   /agent/posts                 投稿する（via=muse）。欲しいものなら、続けて AI 営業担当の ai-match をサーバーが流す（失敗はログだけ）
//	POST   /agent/posts/{id}/pitches    営業する（via=muse）
//	POST   /agent/items                 出品する {title, description, price, photo_image_id?} → 201（POST /items と同じ確認。allow_post が要る。10分5回・1日20回）
//	GET    /agent/conversations         自分のやりとり（新しい順20件、各最新20件のメッセージ・mine つき）
//	POST   /agent/conversations/{id}/drafts  返信の下書きを置く {body} → 201（参加者でなければ 404）
//
// エージェントの書き込みは本人の権限スイッチ（/me/agent-settings）に従う（許していなければ 403 agent_not_allowed）。
// 営業の1日の上限は min(30, daily_pitch_max)。成功したら行動ログ（/me/agent-log）に1行書く。
// エージェントの API に購入・メッセージの送信は無い（決めるのは本人。下書きは本人が画面で送る）。
type FeedController struct {
	Usecase *usecase.FeedUsecase
	Auth    *Auth
	// AccountCheck は、トークンの持ち主の Firebase アカウントが削除・無効化されていないかを確かめる（nil なら確かめない。テスト用）。
	// 画面の ID トークンと同じ確認（auth.RevocationChecker）を通し、アカウントを止めたらエージェントも止まるようにする
	AccountCheck func(ctx context.Context, firebaseUID string) error
	// Drafts は返信の下書き（controller/linkmatch.go）
	Drafts *usecase.DraftUsecase
}

func (c *FeedController) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /feed", c.Auth.OptionalLogin(c.feed))
	mux.HandleFunc("GET /feed/posts/{id}", c.Auth.OptionalLogin(c.post))
	mux.HandleFunc("POST /feed/posts", c.Auth.RequireMember(c.createPost))
	mux.HandleFunc("POST /feed/posts/{id}/pitches", c.Auth.RequireMember(c.createPitch))
	mux.HandleFunc("GET /members/{id}/profile", c.Auth.OptionalLogin(c.profile))
	mux.HandleFunc("GET /me/agent-token", c.Auth.RequireMember(c.tokenStatus))
	mux.HandleFunc("POST /me/agent-token", c.Auth.RequireMember(c.issueToken))
	mux.HandleFunc("DELETE /me/agent-token", c.Auth.RequireMember(c.revokeToken))

	mux.HandleFunc("GET /agent/context", c.requireAgent(c.agentContext))
	mux.HandleFunc("GET /agent/feed", c.requireAgent(func(w http.ResponseWriter, r *http.Request, me model.Member) {
		c.feed(w, r, &me)
	}))
	mux.HandleFunc("POST /agent/posts", c.requireAgent(c.agentPost))
	mux.HandleFunc("POST /agent/posts/{id}/pitches", c.requireAgent(c.agentPitch))
	mux.HandleFunc("POST /agent/items", c.requireAgent(c.agentItem))
	c.registerLinkMatch(mux)
}

// requireAgent は Authorization: Bearer muse_… を確かめ、持ち主を渡して h を呼ぶ。無い・違うなら 401。
func (c *FeedController) requireAgent(h func(w http.ResponseWriter, r *http.Request, me model.Member)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || token == "" {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		me, err := c.Usecase.AgentMember(token)
		if errors.Is(err, model.ErrNotFound) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if err != nil {
			log.Printf("fail: agent token, %v", err)
			writeError(w, http.StatusInternalServerError, "internal")
			return
		}
		if c.AccountCheck != nil {
			if err := c.AccountCheck(r.Context(), me.FirebaseUID); err != nil {
				writeError(w, http.StatusUnauthorized, "unauthorized")
				return
			}
		}
		h(w, r, me)
	}
}

func (c *FeedController) feed(w http.ResponseWriter, r *http.Request, me *model.Member) {
	q := r.URL.Query()
	limit := 0
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "invalid_input")
			return
		}
		limit = n
	}
	posts, err := c.Usecase.Feed(me, model.FeedQuery{Before: q.Get("before"), Limit: limit, Kind: q.Get("kind"), AuthorId: q.Get("author"), Q: q.Get("q")})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, posts)
}

func (c *FeedController) post(w http.ResponseWriter, r *http.Request, me *model.Member) {
	p, err := c.Usecase.Post(me, r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (c *FeedController) createPost(w http.ResponseWriter, r *http.Request, me model.Member) {
	c.writePost(w, r, me, model.ViaHuman)
}

func (c *FeedController) agentItem(w http.ResponseWriter, r *http.Request, me model.Member) {
	var req model.ItemCreateReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_input")
		return
	}
	res, err := c.Usecase.AgentCreateItem(r.Context(), me, req)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (c *FeedController) agentPost(w http.ResponseWriter, r *http.Request, me model.Member) {
	c.writePost(w, r, me, model.ViaMuse)
}

func (c *FeedController) writePost(w http.ResponseWriter, r *http.Request, me model.Member, via string) {
	var req model.FeedPostReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_input")
		return
	}
	p, err := c.Usecase.CreatePost(me, req, via)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
	if via == model.ViaMuse && p.Kind == model.FeedWant {
		// 欲しいものなら売り手側の AI 営業担当を呼ぶ。201 を返してから裏で流す（Gemini を待たせると、
		// エージェントがタイムアウトして同じ投稿を作り直したり、切断で Gemini ごと止まって営業が消えたりする）。失敗はログだけ
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), aiMatchAfterPostTimeout)
		runAfterResponse(func() {
			defer cancel()
			defer func() { // 応答の外の goroutine は net/http が panic を拾わないので、ここで拾う（インスタンスごと落とさない）
				if v := recover(); v != nil {
					log.Printf("fail: ai match after agent post, panic: %v", v)
				}
			}()
			c.Usecase.AIMatchAfterAgentPost(ctx, me, p)
		})
	}
}

// aiMatchAfterPostTimeout は Muse の欲しいものの後に裏で流す AI 営業担当の上限（Gemini 15 秒＋DB）。
const aiMatchAfterPostTimeout = 30 * time.Second

// runAfterResponse は応答を返した後の処理を走らせる（テストでは同期にする）。
var runAfterResponse = func(f func()) { go f() }

func (c *FeedController) createPitch(w http.ResponseWriter, r *http.Request, me model.Member) {
	c.writePitch(w, r, me, model.ViaHuman)
}

func (c *FeedController) agentPitch(w http.ResponseWriter, r *http.Request, me model.Member) {
	c.writePitch(w, r, me, model.ViaMuse)
}

func (c *FeedController) writePitch(w http.ResponseWriter, r *http.Request, me model.Member, via string) {
	var req model.PitchReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_input")
		return
	}
	pt, err := c.Usecase.CreatePitch(me, r.PathValue("id"), req, via)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, pt)
}

func (c *FeedController) profile(w http.ResponseWriter, r *http.Request, me *model.Member) {
	p, err := c.Usecase.Profile(me, r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (c *FeedController) tokenStatus(w http.ResponseWriter, r *http.Request, me model.Member) {
	st, err := c.Usecase.TokenStatus(me)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (c *FeedController) issueToken(w http.ResponseWriter, r *http.Request, me model.Member) {
	t, err := c.Usecase.IssueToken(me)
	if err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, t)
}

func (c *FeedController) revokeToken(w http.ResponseWriter, r *http.Request, me model.Member) {
	if err := c.Usecase.RevokeToken(me); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, model.AgentTokenStatus{})
}

func (c *FeedController) agentContext(w http.ResponseWriter, r *http.Request, me model.Member) {
	ctx, err := c.Usecase.AgentContext(me)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ctx)
}
