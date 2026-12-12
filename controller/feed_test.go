package controller

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hackathon-backend/model"
	"hackathon-backend/usecase"
)

// stubTokens は AgentTokenStore の代わり（1つのトークンだけ知っている）。
type stubTokens struct {
	hash string
	who  model.Member
}

func (s *stubTokens) SaveToken(string, string, time.Time) error { return nil }
func (s *stubTokens) DeleteToken(string) error                  { return nil }
func (s *stubTokens) TokenStatus(string) (model.AgentTokenStatus, error) {
	return model.AgentTokenStatus{}, nil
}
func (s *stubTokens) MemberByTokenHash(h string, _ time.Time) (model.Member, error) {
	if h == s.hash {
		return s.who, nil
	}
	return model.Member{}, model.ErrNotFound
}

// stubFeed は FeedStore の代わり（空のフィード）。
type stubFeed struct{}

func (stubFeed) InsertPost(model.FeedPost) error { return nil }
func (stubFeed) InsertPitch(model.Pitch) error   { return nil }
func (stubFeed) FindPost(string) (model.FeedPost, error) {
	return model.FeedPost{}, model.ErrNotFound
}
func (stubFeed) ListPosts(model.FeedQuery) ([]model.FeedPost, error) { return []model.FeedPost{}, nil }
func (stubFeed) ListPitches([]string) (map[string][]model.Pitch, error) {
	return map[string][]model.Pitch{}, nil
}
func (stubFeed) FindMember(string) (model.Seller, error) { return model.Seller{}, model.ErrNotFound }
func (stubFeed) CountTrades(string) (int, int, error)    { return 0, 0, nil }

func TestAgentAuth(t *testing.T) {
	token := usecase.AgentTokenPrefix + strings.Repeat("x", 43)
	members := &usecase.MemberUsecase{Store: &memMemberStore{members: []model.Member{{Id: "m1", FirebaseUID: "u1", DisplayName: "太田"}}}}
	c := &FeedController{
		Usecase: &usecase.FeedUsecase{
			Store:  stubFeed{},
			Tokens: &stubTokens{hash: usecase.HashAgentToken(token), who: model.Member{Id: "m1", DisplayName: "太田"}},
			Items:  &memItemStoreForFeed{},
		},
		Auth: &Auth{Verifier: fakeVerifier{}, Members: members},
	}
	mux := http.NewServeMux()
	c.Register(mux)

	get := func(path, auth string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}
	for _, a := range []string{"", "Bearer ", "Bearer tok-u1", "Basic " + token, "Bearer " + token + "y", token} {
		if w := get("/agent/context", a); w.Code != http.StatusUnauthorized {
			t.Errorf("%q → %d（401 のはず）", a, w.Code)
		}
	}
	w := get("/agent/context", "Bearer "+token)
	if w.Code != http.StatusOK {
		t.Fatalf("正しいトークン → %d %s", w.Code, w.Body)
	}
	var ctx model.AgentContext
	if err := json.Unmarshal(w.Body.Bytes(), &ctx); err != nil || ctx.Me.Id != "m1" || ctx.MyItems == nil || ctx.OpenWants == nil {
		t.Fatalf("%s %v", w.Body, err)
	}
	// エージェントのトークンでは画面用の API（Firebase）は使えない
	req := httptest.NewRequest(http.MethodPost, "/feed/posts", strings.NewReader(`{"kind":"want","body":"x"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("エージェントのトークンで /feed/posts → %d", w.Code)
	}
	// フィードはログイン不要。0件は []
	if w := get("/feed", ""); w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("/feed → %d %s", w.Code, w.Body)
	}
	if w := get("/feed?limit=abc", ""); w.Code != http.StatusBadRequest {
		t.Fatalf("limit=abc → %d", w.Code)
	}
	if w := get("/feed/posts/nope", ""); w.Code != http.StatusNotFound {
		t.Fatalf("無い投稿 → %d", w.Code)
	}
	// 壊れた JSON は 400
	req = httptest.NewRequest(http.MethodPost, "/agent/posts", strings.NewReader(`{`))
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("壊れた JSON → %d", w.Code)
	}
}

// memItemStoreForFeed は ItemStore の代わり（商品なし）。
type memItemStoreForFeed struct{}

func (memItemStoreForFeed) FindAll(model.ItemQuery) ([]model.Item, error) { return nil, nil }
func (memItemStoreForFeed) FindById(string, string) (model.Item, error) {
	return model.Item{}, model.ErrNotFound
}
func (memItemStoreForFeed) FindBySeller(string) ([]model.Item, error) { return nil, nil }
func (memItemStoreForFeed) Insert(model.Item) error                   { return nil }

// Firebase 側でアカウントを止めたら、エージェントのトークンも 401。
func TestAgentAccountCheck(t *testing.T) {
	token := usecase.AgentTokenPrefix + strings.Repeat("z", 43)
	members := &usecase.MemberUsecase{Store: &memMemberStore{}}
	blocked := false
	c := &FeedController{
		Usecase: &usecase.FeedUsecase{
			Store:  stubFeed{},
			Tokens: &stubTokens{hash: usecase.HashAgentToken(token), who: model.Member{Id: "m1", FirebaseUID: "fb1"}},
			Items:  &memItemStoreForFeed{},
		},
		Auth: &Auth{Verifier: fakeVerifier{}, Members: members},
		AccountCheck: func(_ context.Context, uid string) error {
			if uid != "fb1" {
				t.Errorf("uid %q", uid)
			}
			if blocked {
				return errors.New("disabled")
			}
			return nil
		},
	}
	mux := http.NewServeMux()
	c.Register(mux)
	call := func() int {
		req := httptest.NewRequest(http.MethodGet, "/agent/context", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w.Code
	}
	if got := call(); got != http.StatusOK {
		t.Fatalf("使えるアカウント → %d", got)
	}
	blocked = true
	if got := call(); got != http.StatusUnauthorized {
		t.Fatalf("止めたアカウント → %d", got)
	}
}
