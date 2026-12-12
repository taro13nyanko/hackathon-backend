package controller

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"hackathon-backend/model"
	"hackathon-backend/usecase"
)

// FeedController は営業フィード（LinkedIn 風の新サービス）と、AI エージェント（Muse）用の API。
//
// 画面から（Firebase の ID トークン）：
//
//	GET    /feed                        投稿の一覧（ログイン不要）。?before=<投稿ID>&limit=&kind=want|offer&author=<users.id>
//	GET    /feed/posts/{id}             投稿1件と営業の全部（ログイン不要）
//	POST   /feed/posts                  投稿する {kind, body, item_id?} → 201
//	POST   /feed/posts/{id}/pitches     営業する {item_id, body} → 201
//	GET    /members/{id}/profile        プロフィール（ログイン不要）
//	GET    /me/agent-token              Muse と連携しているか（値は返さない）
//	POST   /me/agent-token              トークンを発行（値はこの1回だけ。前のトークンは無効になる）→ 201
//	DELETE /me/agent-token              連携を切る
//
// エージェントから（Authorization: Bearer muse_…、本人のトークン）：
//
//	GET    /agent/context               自分の出品中・自分の欲しいもの・ほかの人の欲しいもの・守ること
//	GET    /agent/feed                  GET /feed と同じ
//	POST   /agent/posts                 投稿する（via=muse）
//	POST   /agent/posts/{id}/pitches    営業する（via=muse）
//
// エージェントの API に購入・メッセージは無い（決めるのは本人）。
type FeedController struct {
	Usecase *usecase.FeedUsecase
	Auth    *Auth
	// AccountCheck は、トークンの持ち主の Firebase アカウントが削除・無効化されていないかを確かめる（nil なら確かめない。テスト用）。
	// 画面の ID トークンと同じ確認（auth.RevocationChecker）を通し、アカウントを止めたらエージェントも止まるようにする
	AccountCheck func(ctx context.Context, firebaseUID string) error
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
	posts, err := c.Usecase.Feed(me, model.FeedQuery{Before: q.Get("before"), Limit: limit, Kind: q.Get("kind"), AuthorId: q.Get("author")})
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
}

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
