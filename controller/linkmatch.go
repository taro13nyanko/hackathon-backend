package controller

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"

	"hackathon-backend/model"
	"hackathon-backend/usecase"
)

// LinkMatch の追加（API追加仕様_2026-12-12）。一覧は controller/feed.go の先頭コメント。

func (c *FeedController) registerLinkMatch(mux *http.ServeMux) {
	mux.HandleFunc("PUT /feed/posts/{id}/like", c.Auth.RequireMember(c.likePost))
	mux.HandleFunc("DELETE /feed/posts/{id}/like", c.Auth.RequireMember(c.unlikePost))
	mux.HandleFunc("PUT /me/profile", c.Auth.RequireMember(c.saveProfile))
	mux.HandleFunc("POST /items/{id}/rating", c.Auth.RequireMember(c.rate))
	mux.HandleFunc("GET /items/{id}/rating", c.Auth.RequireMember(c.myRating))
	mux.HandleFunc("POST /members/{id}/connect", c.Auth.RequireMember(c.connect))
	mux.HandleFunc("DELETE /members/{id}/connect", c.Auth.RequireMember(c.disconnect))
	mux.HandleFunc("GET /me/connections", c.Auth.RequireMember(c.connections))
	mux.HandleFunc("GET /me/connection-suggestions", c.Auth.RequireMember(c.suggestions))
	mux.HandleFunc("GET /me/agent-settings", c.Auth.RequireMember(c.agentSettings))
	mux.HandleFunc("PUT /me/agent-settings", c.Auth.RequireMember(c.saveAgentSettings))
	mux.HandleFunc("GET /me/agent-log", c.Auth.RequireMember(c.agentLog))
	mux.HandleFunc("GET /me/matches", c.Auth.RequireMember(c.matches))
	mux.HandleFunc("POST /feed/posts/{id}/ai-match", c.Auth.RequireMember(c.aiMatch))
	mux.HandleFunc("POST /me/ai-pitch/run", c.Auth.RequireMember(c.aiPitchRun))
	mux.HandleFunc("GET /me/pitches", c.Auth.RequireMember(c.myPitches))    // 自分が送った営業（誰に・何を）
	mux.HandleFunc("GET /me/pitch-picks", c.Auth.RequireMember(c.pitchPicks)) // AI のおすすめ営業（自分の欲しいものに届いた営業から最大3件）
	mux.HandleFunc("POST /feed/compose", c.Auth.RequireMember(c.compose))

	mux.HandleFunc("GET /agent/conversations", c.requireAgent(c.agentConversations))
	mux.HandleFunc("POST /agent/conversations/{id}/drafts", c.requireAgent(c.agentDraft))
	mux.HandleFunc("GET /conversations/{id}/drafts", c.Auth.RequireMember(c.drafts))
	mux.HandleFunc("POST /conversations/{id}/drafts/generate", c.Auth.RequireMember(c.generateDraft))
	mux.HandleFunc("POST /conversations/{id}/drafts/{draftId}/send", c.Auth.RequireMember(c.sendDraft))
	mux.HandleFunc("DELETE /conversations/{id}/drafts/{draftId}", c.Auth.RequireMember(c.discardDraft))
}

// decode は JSON のボディを読む。読めなければ 400 を返して false。
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_input")
		return false
	}
	return true
}

// reply は err があれば writeErr、無ければ status で v を返す。
func reply(w http.ResponseWriter, status int, v any, err error) {
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, status, v)
}

func (c *FeedController) likePost(w http.ResponseWriter, r *http.Request, me model.Member) {
	res, err := c.Usecase.LikePost(me, r.PathValue("id"), true)
	reply(w, http.StatusOK, res, err)
}

func (c *FeedController) unlikePost(w http.ResponseWriter, r *http.Request, me model.Member) {
	res, err := c.Usecase.LikePost(me, r.PathValue("id"), false)
	reply(w, http.StatusOK, res, err)
}

func (c *FeedController) saveProfile(w http.ResponseWriter, r *http.Request, me model.Member) {
	var req model.ProfileText
	if !decode(w, r, &req) {
		return
	}
	res, err := c.Usecase.SaveProfile(me, req)
	reply(w, http.StatusOK, res, err)
}

func (c *FeedController) rate(w http.ResponseWriter, r *http.Request, me model.Member) {
	var req model.RatingReq
	if !decode(w, r, &req) {
		return
	}
	res, err := c.Usecase.Rate(me, r.PathValue("id"), req)
	reply(w, http.StatusCreated, res, err)
}

func (c *FeedController) myRating(w http.ResponseWriter, r *http.Request, me model.Member) {
	res, err := c.Usecase.MyRating(me, r.PathValue("id"))
	reply(w, http.StatusOK, res, err)
}

func (c *FeedController) connect(w http.ResponseWriter, r *http.Request, me model.Member) {
	res, err := c.Usecase.Connect(me, r.PathValue("id"))
	reply(w, http.StatusOK, res, err)
}

func (c *FeedController) disconnect(w http.ResponseWriter, r *http.Request, me model.Member) {
	res, err := c.Usecase.Disconnect(me, r.PathValue("id"))
	reply(w, http.StatusOK, res, err)
}

func (c *FeedController) connections(w http.ResponseWriter, r *http.Request, me model.Member) {
	res, err := c.Usecase.Connections(me)
	reply(w, http.StatusOK, res, err)
}

func (c *FeedController) suggestions(w http.ResponseWriter, r *http.Request, me model.Member) {
	res, err := c.Usecase.Suggestions(me)
	reply(w, http.StatusOK, res, err)
}

func (c *FeedController) agentSettings(w http.ResponseWriter, r *http.Request, me model.Member) {
	res, err := c.Usecase.AgentSettings(me)
	reply(w, http.StatusOK, res, err)
}

func (c *FeedController) saveAgentSettings(w http.ResponseWriter, r *http.Request, me model.Member) {
	var req model.AgentSettingsReq
	if !decode(w, r, &req) {
		return
	}
	res, err := c.Usecase.SaveAgentSettings(me, req)
	reply(w, http.StatusOK, res, err)
}

func (c *FeedController) agentLog(w http.ResponseWriter, r *http.Request, me model.Member) {
	limit := 0
	if s := r.URL.Query().Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > usecase.AgentLogMax {
			writeError(w, http.StatusBadRequest, "invalid_input")
			return
		}
		limit = n
	}
	res, err := c.Usecase.AgentLog(me, limit)
	reply(w, http.StatusOK, res, err)
}

func (c *FeedController) matches(w http.ResponseWriter, r *http.Request, me model.Member) {
	res, err := c.Usecase.Matches(me)
	reply(w, http.StatusOK, res, err)
}

// ---- 返信の下書き ----

func (c *FeedController) agentConversations(w http.ResponseWriter, r *http.Request, me model.Member) {
	res, err := c.Drafts.AgentConversations(me)
	reply(w, http.StatusOK, res, err)
}

func (c *FeedController) agentDraft(w http.ResponseWriter, r *http.Request, me model.Member) {
	var req model.DraftReq
	if !decode(w, r, &req) {
		return
	}
	res, err := c.Drafts.AgentDraft(me, r.PathValue("id"), req)
	reply(w, http.StatusCreated, res, err)
}

func (c *FeedController) drafts(w http.ResponseWriter, r *http.Request, me model.Member) {
	res, err := c.Drafts.Drafts(me, r.PathValue("id"))
	reply(w, http.StatusOK, res, err)
}

// sendDraft はボディを省略できる（空なら下書きのまま送る）。
func (c *FeedController) sendDraft(w http.ResponseWriter, r *http.Request, me model.Member) {
	var req model.DraftSendReq
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid_input")
			return
		}
	}
	res, err := c.Drafts.Send(me, r.PathValue("id"), r.PathValue("draftId"), req)
	reply(w, http.StatusCreated, res, err)
}

func (c *FeedController) discardDraft(w http.ResponseWriter, r *http.Request, me model.Member) {
	res, err := c.Drafts.Discard(me, r.PathValue("id"), r.PathValue("draftId"))
	reply(w, http.StatusOK, res, err)
}

// generateDraft は「別案を生成」。Gemini の失敗や読めない出力は 502 ai_failed。
func (c *FeedController) generateDraft(w http.ResponseWriter, r *http.Request, me model.Member) {
	res, err := c.Drafts.Generate(r.Context(), me, r.PathValue("id"))
	switch {
	case err == nil:
		writeJSON(w, http.StatusCreated, res)
	case errors.Is(err, usecase.ErrInvalidInput), errors.Is(err, usecase.ErrTooMany), errors.Is(err, model.ErrNotFound), errors.Is(err, model.ErrForbidden):
		writeErr(w, err)
	default:
		log.Printf("fail: generate draft, %v", err)
		writeError(w, http.StatusBadGateway, "ai_failed")
	}
}

// ---- AI 営業担当 ----

func (c *FeedController) aiMatch(w http.ResponseWriter, r *http.Request, me model.Member) {
	res, err := c.Usecase.AIMatch(r.Context(), me, r.PathValue("id"))
	reply(w, http.StatusOK, res, err)
}

func (c *FeedController) aiPitchRun(w http.ResponseWriter, r *http.Request, me model.Member) {
	res, err := c.Usecase.AIPitchRun(r.Context(), me)
	reply(w, http.StatusOK, res, err)
}

func (c *FeedController) myPitches(w http.ResponseWriter, r *http.Request, me model.Member) {
	res, err := c.Usecase.MyPitches(me)
	reply(w, http.StatusOK, res, err)
}

func (c *FeedController) pitchPicks(w http.ResponseWriter, r *http.Request, me model.Member) {
	res, err := c.Usecase.PitchPicks(r.Context(), me)
	reply(w, http.StatusOK, res, err)
}

func (c *FeedController) compose(w http.ResponseWriter, r *http.Request, me model.Member) {
	var req model.ComposeReq
	if !decode(w, r, &req) {
		return
	}
	res, err := c.Usecase.Compose(r.Context(), me, req)
	reply(w, http.StatusOK, res, err)
}
