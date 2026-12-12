package controller

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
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
func (stubAISales) ListAIPitchItems(string, int) ([]model.Item, error) {
	return []model.Item{}, nil
}

type failingGen struct{}

func (failingGen) GenerateFromImages(context.Context, string, string, []gemini.Image) (string, error) {
	return "", errors.New("vertex down")
}

// AI 営業担当の API：ログイン・本人だけ（403）・want だけ（409）・AI オフ（409 ai_off）・Gemini の失敗（502 ai_unavailable）。
func TestAISalesAPI(t *testing.T) {
	members := &usecase.MemberUsecase{Store: &memMemberStore{members: []model.Member{
		{Id: "m1", FirebaseUID: "u1", DisplayName: "太田"}, {Id: "m2", FirebaseUID: "u2", DisplayName: "佐藤"},
	}}}
	off := model.DefaultAgentSettings()
	off.AIAutoPitch = false // m1 は AI 自動営業をオフにした人。m2 は設定の行が無い人（既定＝オン）
	link := stubLink{settings: map[string]model.AgentSettings{"m1": off}}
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
		{"GET", "/me/agent-settings", "", "tok-u2", 200, `"ai_auto_pitch":true`}, // 行が無い人は既定でオン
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

// itemsAISales は AI 自動営業がオンの商品が1つある AISalesStore。
type itemsAISales struct{ stubAISales }

func (itemsAISales) ListAIPitchItems(string, int) ([]model.Item, error) {
	return []model.Item{{Id: "i1", Title: "モニター", Price: 100, Status: model.ItemOnSale, Seller: &model.Seller{Id: "m2"}, ModerationStatus: model.ModerationOK}}, nil
}

// ctxGen は呼ばれたときの context の状態を覚える。
type ctxGen struct {
	calls  int
	ctxErr error
}

func (g *ctxGen) GenerateFromImages(ctx context.Context, _, _ string, _ []gemini.Image) (string, error) {
	g.calls++
	g.ctxErr = ctx.Err()
	return `{"picks":[{"post_id":"x","item_id":"i1","body":"モニターはいかがですか","reason":"合う"}]}`, nil
}

// Muse の欲しいものは 201 を先に返し、AI 営業担当は裏で流す（接続が切れても止まらない）。
func TestAgentWantRunsAIMatchAfterResponse(t *testing.T) {
	var pending []func()
	old := runAfterResponse
	runAfterResponse = func(f func()) { pending = append(pending, f) }
	defer func() { runAfterResponse = old }()

	token := usecase.AgentTokenPrefix + strings.Repeat("x", 43)
	on := model.DefaultAgentSettings()
	on.AIAutoPitch = true
	link := stubLink{settings: map[string]model.AgentSettings{"m2": on}}
	gen := &ctxGen{}
	c := &FeedController{
		Usecase: &usecase.FeedUsecase{
			Store:  stubFeedPosts{},
			Tokens: &stubTokens{hash: usecase.HashAgentToken(token), who: model.Member{Id: "m1", DisplayName: "太田"}},
			Items:  &memItemStoreForFeed{}, Link: link,
			AISales: itemsAISales{}, SalesGen: gen,
		},
		Auth: &Auth{Verifier: fakeVerifier{}, Members: &usecase.MemberUsecase{Store: &memMemberStore{}}},
	}
	mux := http.NewServeMux()
	c.Register(mux)
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodPost, "/agent/posts", strings.NewReader(`{"kind":"want","body":"モニターが欲しい"}`)).WithContext(ctx)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusCreated || gen.calls != 0 || len(pending) != 1 {
		t.Fatalf("201 を先に返す: %d %s（Gemini %d 回、裏の処理 %d 件）", w.Code, w.Body, gen.calls, len(pending))
	}
	cancel() // エージェントが切断した
	pending[0]()
	if gen.calls != 1 || gen.ctxErr != nil {
		t.Fatalf("切断の後も AI 営業担当は動く: calls=%d ctxErr=%v", gen.calls, gen.ctxErr)
	}

	// offer は呼ばない
	pending = nil
	req = httptest.NewRequest(http.MethodPost, "/agent/posts", strings.NewReader(`{"kind":"offer","body":"紹介"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	mux.ServeHTTP(httptest.NewRecorder(), req)
	if len(pending) != 0 {
		t.Fatal("offer では AI 営業担当を呼ばない")
	}
}
