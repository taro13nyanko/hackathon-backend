package controller

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"hackathon-backend/gemini"
	"hackathon-backend/model"
	"hackathon-backend/usecase"
)

// stubFeedPosts は投稿が2つある FeedStore（want と offer、どちらも m1 の投稿）。
type stubFeedPosts struct{ stubFeed }

func (stubFeedPosts) FindPost(id string) (model.FeedPost, error) {
	switch id {
	case "W1":
		return model.FeedPost{Id: "W1", Kind: model.FeedWant, Body: "モニター", Author: model.Seller{Id: "m1"}, Tags: []string{}}, nil
	case "O1":
		return model.FeedPost{Id: "O1", Kind: model.FeedOffer, Body: "紹介", Author: model.Seller{Id: "m1"}, Tags: []string{}}, nil
	}
	return model.FeedPost{}, model.ErrNotFound
}

func (stubFeedPosts) FindMember(id string) (model.Seller, error) {
	return model.Seller{Id: id, DisplayName: "太田"}, nil
}

type stubAISales struct{}

func (stubAISales) ClaimAIMatch(string, time.Time) (bool, error)  { return true, nil }
func (stubAISales) ReleaseAIMatch(string) error                   { return nil }
func (stubAISales) CountAIPitches(string, time.Time) (int, error) { return 2, nil }

type failingGen struct{}

func (failingGen) GenerateFromImages(context.Context, string, string, []gemini.Image) (string, error) {
	return "", errors.New("vertex down")
}

// AI 営業担当の API：ログイン・本人だけ（403）・want だけ（409）・AI オフ（409 ai_off）・Gemini の失敗（502 ai_unavailable）。
func TestAISalesAPI(t *testing.T) {
	members := &usecase.MemberUsecase{Store: &memMemberStore{members: []model.Member{
		{Id: "m1", FirebaseUID: "u1", DisplayName: "太田"}, {Id: "m2", FirebaseUID: "u2", DisplayName: "佐藤"},
	}}}
	link := stubLink{settings: map[string]model.AgentSettings{}}
	c := &FeedController{
		Usecase: &usecase.FeedUsecase{
			Store: stubFeedPosts{}, Tokens: &stubTokens{}, Items: &memItemStoreForFeed{}, Link: link,
			AISales: stubAISales{}, SalesGen: failingGen{}, ComposeGen: failingGen{},
		},
		Auth: &Auth{Verifier: fakeVerifier{}, Members: members},
	}
	mux := http.NewServeMux()
	c.Register(mux)
	cases := []struct {
		method, path, body, token string
		code                      int
		want                      string
	}{
		{"POST", "/feed/posts/W1/ai-match", "", "", 401, ""},
		{"POST", "/feed/posts/W1/ai-match", "", "tok-u2", 403, "forbidden"},
		{"POST", "/feed/posts/O1/ai-match", "", "tok-u1", 409, "not_want"},
		{"POST", "/feed/posts/X9/ai-match", "", "tok-u1", 404, "not_found"},
		{"POST", "/feed/posts/W1/ai-match", "", "tok-u1", 200, `{"pitches":[]}`}, // 候補0件なら Gemini を呼ばずに []
		{"POST", "/me/ai-pitch/run", "", "", 401, ""},
		{"POST", "/me/ai-pitch/run", "", "tok-u1", 409, "ai_off"},
		{"POST", "/feed/compose", `{"text":"モニター"}`, "", 401, ""},
		{"POST", "/feed/compose", `{"text":""}`, "tok-u1", 400, "invalid_input"},
		{"POST", "/feed/compose", `nope`, "tok-u1", 400, "invalid_input"},
		{"POST", "/feed/compose", `{"text":"モニター 1万 駒場"}`, "tok-u1", 502, "ai_unavailable"},
		{"GET", "/members/m1/profile", "", "", 200, `"ai_pitch_today":2`},
		{"GET", "/me/agent-settings", "", "tok-u1", 200, `"ai_auto_pitch":false`},
		{"PUT", "/me/agent-settings", `{"allow_post":true,"allow_pitch":true,"allow_draft":true,"daily_pitch_max":5,"places":"","price_margin_pct":10,"min_condition":"any"}`, "tok-u1", 400, "invalid_input"},
		{"PUT", "/me/agent-settings", `{"allow_post":true,"allow_pitch":true,"allow_draft":true,"daily_pitch_max":5,"places":"","price_margin_pct":10,"min_condition":"any","ai_auto_pitch":true}`, "tok-u1", 200, `"ai_auto_pitch":true`},
	}
	for _, tc := range cases {
		rec := doAuth(mux, tc.method, tc.path, tc.body, tc.token)
		if rec.Code != tc.code || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%s %s (%q) → %d %s（%d・%q のはず）", tc.method, tc.path, tc.token, rec.Code, rec.Body, tc.code, tc.want)
		}
	}

	// ai_auto_pitch=true なら走らせられる（候補が無ければ []）
	on := model.DefaultAgentSettings()
	on.AIAutoPitch = true
	link.settings["m1"] = on
	if rec := doAuth(mux, "POST", "/me/ai-pitch/run", "", "tok-u1"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `{"pitches":[]}`) {
		t.Fatal(rec.Code, rec.Body)
	}
}
