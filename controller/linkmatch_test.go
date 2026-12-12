package controller

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"hackathon-backend/model"
	"hackathon-backend/usecase"
)

// stubLink は LinkStore と DraftStore の代わり（権限スイッチだけ持つ。ほかは空）。
type stubLink struct {
	settings map[string]model.AgentSettings
}

func (stubLink) PostStats([]string, string) (map[string]model.PostStats, error) {
	return map[string]model.PostStats{}, nil
}
func (stubLink) RecordPostView(string, string, string) error            { return nil }
func (stubLink) LikePost(string, string, time.Time) error               { return nil }
func (stubLink) UnlikePost(string, string) error                        { return nil }
func (stubLink) SaveProfile(string, model.ProfileText, time.Time) error { return nil }
func (stubLink) RecordProfileView(string, string, string) error         { return nil }
func (stubLink) CountProfileViews(string, string) (int, error)          { return 0, nil }
func (stubLink) PitchStats(string) (int, int, error)                    { return 0, 0, nil }
func (stubLink) RatingStats(string) (int, int, error)                   { return 0, 0, nil }
func (stubLink) ItemBuyer(string) (string, error)                       { return "", nil }
func (stubLink) InsertRating(model.Rating) error                        { return nil }
func (stubLink) InsertConnection(model.Connection) error                { return nil }
func (stubLink) AcceptConnection(string, string, time.Time) error       { return nil }
func (stubLink) DeleteConnection(string, string) error                  { return nil }
func (stubLink) InsertAgentLog(model.AgentLog) error                    { return nil }
func (stubLink) InsertDraft(model.Draft) error                          { return nil }
func (stubLink) TrimOpenDrafts(string, string, int) error               { return nil }
func (stubLink) SetDraftStatus(string, string, string) (bool, error)    { return false, nil }
func (stubLink) FindProfiles([]string) (map[string]model.ProfileText, error) {
	return map[string]model.ProfileText{}, nil
}
func (stubLink) RecentTitles(string, int) ([]string, []string, error) { return nil, nil, nil }
func (stubLink) FindRating(string) (model.Rating, error)              { return model.Rating{}, model.ErrNotFound }
func (stubLink) FindConnections(string, string) ([]model.Connection, error) {
	return nil, nil
}
func (stubLink) ListConnections(string) ([]model.Connection, error) { return nil, nil }
func (s stubLink) AgentSettings(u string) (model.AgentSettings, bool, error) {
	x, ok := s.settings[u]
	return x, ok, nil
}
func (stubLink) SaveAgentSettings(string, model.AgentSettings) error { return nil }
func (stubLink) ListAgentLogs(string, int) ([]model.AgentLog, error) { return nil, nil }
func (stubLink) ListOpenDrafts(string, string) ([]model.Draft, error) {
	return nil, nil
}
func (stubLink) FindDraft(string) (model.Draft, error) { return model.Draft{}, model.ErrNotFound }
func (stubLink) LatestMessages(string, int) ([]model.Message, error) {
	return nil, nil
}

// LinkMatch の API：画面用（Firebase）とエージェント用（muse_…）のトークンを取り違えると 401。
// エージェントの権限スイッチが off なら 403 agent_not_allowed。
func TestLinkMatchAuth(t *testing.T) {
	token := usecase.AgentTokenPrefix + strings.Repeat("q", 43)
	members := &usecase.MemberUsecase{Store: &memMemberStore{members: []model.Member{{Id: "m1", FirebaseUID: "u1", DisplayName: "太田"}}}}
	off := model.DefaultAgentSettings()
	off.AllowPost = false
	link := stubLink{settings: map[string]model.AgentSettings{"m1": off}}
	c := &FeedController{
		Usecase: &usecase.FeedUsecase{
			Store:  stubFeed{},
			Tokens: &stubTokens{hash: usecase.HashAgentToken(token), who: model.Member{Id: "m1", DisplayName: "太田"}},
			Items:  &memItemStoreForFeed{},
			Link:   link,
		},
		Drafts: &usecase.DraftUsecase{Store: link, Link: link, DM: &usecase.DMUsecase{Store: memDMStore{}}},
		Auth:   &Auth{Verifier: fakeVerifier{}, Members: members},
	}
	mux := http.NewServeMux()
	c.Register(mux)

	cases := []struct {
		method, path, body, token string
		code                      int
		want                      string // 本文に含むこと
	}{
		{"GET", "/me/agent-settings", "", "", 401, ""},
		{"GET", "/me/agent-settings", "", token, 401, ""}, // エージェントのトークンで画面用の API は使えない
		{"GET", "/me/agent-settings", "", "tok-u1", 200, `"allow_post":false`},
		{"PUT", "/me/agent-settings", `{"allow_post":true}`, "tok-u1", 400, "invalid_input"},
		{"GET", "/me/agent-log?limit=0", "", "tok-u1", 400, ""},
		{"GET", "/me/agent-log", "", "tok-u1", 200, "[]"},
		{"GET", "/me/connections", "", "tok-u1", 200, `"connected":[],"incoming":[],"outgoing":[]`},
		{"GET", "/me/matches", "", "tok-u1", 200, "[]"},
		{"GET", "/me/pitches", "", "", 401, ""},
		{"GET", "/me/pitches", "", token, 401, ""}, // エージェントのトークンでは読めない
		{"GET", "/me/pitches", "", "tok-u1", 200, `{"pitches":[]}`},
		{"POST", "/members/m1/connect", "", "tok-u1", 400, "invalid_input"}, // 自分
		{"POST", "/items/x/rating", `{"stars":5}`, "", 401, ""},
		{"POST", "/items/x/rating", `{"stars":5}`, token, 401, ""},
		{"GET", "/agent/conversations", "", "", 401, ""},
		{"GET", "/agent/conversations", "", "tok-u1", 401, ""}, // 画面のトークンでエージェントの API は使えない
		{"GET", "/agent/conversations", "", token, 200, "[]"},
		{"POST", "/agent/conversations/C9/drafts", `{"body":"x"}`, token, 404, "not_found"},
		{"POST", "/agent/posts", `{"kind":"want","body":"x"}`, token, 403, "agent_not_allowed"},
		{"GET", "/conversations/C9/drafts", "", token, 401, ""},
		{"PUT", "/feed/posts/p1/like", "", "", 401, ""},
	}
	for _, tc := range cases {
		rec := doAuth(mux, tc.method, tc.path, tc.body, tc.token)
		if rec.Code != tc.code || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%s %s (%q) → %d %s（%d・%q のはず）", tc.method, tc.path, tc.token, rec.Code, rec.Body, tc.code, tc.want)
		}
	}
}
