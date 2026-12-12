package controller

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"

	"hackathon-backend/model"
	"hackathon-backend/usecase"
)

// AdminController は管理者の画面（どれもログイン＋表示名の登録＋管理者ロールが必要。違えば 403 forbidden）。
//
//	GET /admin/items?status=review|hidden    要確認（既定）か非公開の商品（新しい順に100件、理由つき）
//	PUT /admin/items/{id}/moderation         {"status": "ok"|"hidden", "note": "任意、120字"} → 200 更新後の商品
//
//	POST /admin/items/generate-photos?limit=N  写真の無い商品に AI が写真を描く（新しい順に N 件。既定10・最大20。hidden は除く）
//	  → 200 {"generated": 付けた件数, "results": [{"item_id", "title", "status": "generated"|"skipped"|"failed", "image_id"?, "reason"?}]}
//
// note があれば moderation_reason を note で上書きする。status・note が決まりの外なら 400、無い商品は 404。
// generate-photos の limit が正の整数でなければ 400。1件ずつの失敗は results に入れて 200 で返す。Photos が nil なら 404。
type AdminController struct {
	Usecase *usecase.AdminUsecase
	Photos  *usecase.ItemPhotoUsecase // AI の写真（itemphoto.go）。nil なら generate-photos は 404
	Auth    *Auth
}

func (c *AdminController) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin/items", c.Auth.RequireAdmin(c.list))
	mux.HandleFunc("PUT /admin/items/{id}/moderation", c.Auth.RequireAdmin(c.moderate))
	mux.HandleFunc("POST /admin/items/generate-photos", c.Auth.RequireAdmin(c.generatePhotos))
}

// GeneratePhotosRes は POST /admin/items/generate-photos のレスポンス。
type GeneratePhotosRes struct {
	Generated int                   `json:"generated"`
	Results   []usecase.PhotoResult `json:"results"`
}

func (c *AdminController) generatePhotos(w http.ResponseWriter, r *http.Request, me model.Member) {
	if c.Photos == nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	limit := usecase.ItemPhotoBatchDefault
	if s := r.URL.Query().Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "invalid_input")
			return
		}
		limit = min(n, usecase.ItemPhotoBatchMax)
	}
	results, err := c.Photos.GenerateMissing(r.Context(), limit)
	if err != nil {
		writeErr(w, err)
		return
	}
	res := GeneratePhotosRes{Results: results}
	for _, x := range results {
		if x.Status == usecase.PhotoGenerated {
			res.Generated++
		}
	}
	log.Printf("admin %s: AI の写真 %d/%d 件", me.Id, res.Generated, len(results))
	writeJSON(w, http.StatusOK, res)
}

func (c *AdminController) list(w http.ResponseWriter, r *http.Request, me model.Member) {
	items, err := c.Usecase.Queue(me, r.URL.Query().Get("status"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (c *AdminController) moderate(w http.ResponseWriter, r *http.Request, me model.Member) {
	var req model.ModerationUpdateReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		log.Printf("fail: json.Decode, %v", err)
		writeError(w, http.StatusBadRequest, "invalid_input")
		return
	}
	it, err := c.Usecase.SetModeration(me, r.PathValue("id"), req)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, it)
}
