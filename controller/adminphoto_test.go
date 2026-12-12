package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"hackathon-backend/gemini"
	"hackathon-backend/model"
	"hackathon-backend/usecase"
)

type stubPhotoStore struct {
	items []model.Item
	limit int
}

func (s *stubPhotoStore) FindWithoutPhoto(limit int) ([]model.Item, error) {
	s.limit = limit
	return s.items, nil
}
func (s *stubPhotoStore) SetAIPhoto(itemId, imageId string) (bool, error) { return true, nil }

type stubImages struct{}

func (stubImages) Insert(model.Image) error { return nil }

type stubPhotoGen struct{}

func (stubPhotoGen) GenerateImage(context.Context, string) (gemini.Image, error) {
	return gemini.Image{}, gemini.ErrNoImage
}

// POST /admin/items/generate-photos：管理者だけ。limit の既定・上限・不正値。1件の失敗は 200 の results に入る。
func TestAdminGeneratePhotos(t *testing.T) {
	members := &memMemberStore{}
	mu := &usecase.MemberUsecase{Store: members}
	a := &Auth{Verifier: fakeVerifier{}, Members: mu}
	store := &stubPhotoStore{items: []model.Item{
		{Id: "A", Title: "皿", Seller: &model.Seller{Id: "S"}},
		{Id: "B", Title: "見本"},
	}}
	mux := http.NewServeMux()
	(&MeController{Usecase: mu, Auth: a}).Register(mux)
	(&AdminController{Photos: &usecase.ItemPhotoUsecase{Store: store, Images: stubImages{}, Gen: stubPhotoGen{}}, Auth: a}).Register(mux)

	for _, uid := range []string{"uid-admin", "uid-user"} {
		if rec := doAuth(mux, http.MethodPost, "/me", `{"display_name":"`+uid+`"}`, "tok-"+uid); rec.Code != http.StatusCreated {
			t.Fatal(rec.Code, rec.Body)
		}
	}
	members.members[0].Role = model.RoleAdmin

	if rec := doAuth(mux, http.MethodPost, "/admin/items/generate-photos", "", "tok-uid-user"); rec.Code != http.StatusForbidden {
		t.Fatalf("管理者でなければ 403: %d", rec.Code)
	}
	if rec := doAuth(mux, http.MethodPost, "/admin/items/generate-photos?limit=abc", "", "tok-uid-admin"); rec.Code != http.StatusBadRequest {
		t.Fatalf("limit が数でなければ 400: %d", rec.Code)
	}
	rec := doAuth(mux, http.MethodPost, "/admin/items/generate-photos", "", "tok-uid-admin")
	if rec.Code != http.StatusOK || store.limit != 10 {
		t.Fatalf("既定は10件: %d %d %s", rec.Code, store.limit, rec.Body)
	}
	var res struct {
		Generated int                   `json:"generated"`
		Results   []usecase.PhotoResult `json:"results"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Generated != 0 || len(res.Results) != 2 {
		t.Fatalf("%s %v", rec.Body, err)
	}
	if res.Results[0].Status != "failed" || res.Results[0].Reason != "no_image" || res.Results[1].Status != "skipped" {
		t.Errorf("%+v", res.Results)
	}
	if doAuth(mux, http.MethodPost, "/admin/items/generate-photos?limit=99", "", "tok-uid-admin"); store.limit != 20 {
		t.Errorf("上限は20件: %d", store.limit)
	}
}
