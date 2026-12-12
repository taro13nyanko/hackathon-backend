package controller

import (
	"encoding/json"
	"io"
	"net/http"

	"hackathon-backend/model"
	"hackathon-backend/usecase"
)

// ImageController は画像の置き場所。
//
//	POST /images        画像を上げる（本文に画像そのもの。ログイン＋表示名が必要）→ 201 {"id": "..."}
//	GET  /images/{id}   画像を返す（だれでも。中身は変わらないので長くキャッシュさせる）
//	PUT  /me/avatar     自分のアバターを決める {"avatar_image_id": "<POST /images の id>"}（"" で外す）→ 200 同じ形
//	                    自分が上げた画像だけ使える（ほかの人の画像・無い画像は 400 invalid_input）
//	GET  /members/{id}/avatar  その人のアバター画像（だれでも）。無ければ 404 → 画面は頭文字の丸
//	                    変えられるので、キャッシュは短く（60秒）。画面は自分の分だけ ?v= で読み直す
type ImageController struct {
	Usecase *usecase.ImageUsecase
	Auth    *Auth
}

func (c *ImageController) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /images", c.Auth.RequireMember(c.upload))
	mux.HandleFunc("GET /images/{id}", c.get)
	mux.HandleFunc("PUT /me/avatar", c.Auth.RequireMember(c.setAvatar))
	mux.HandleFunc("GET /members/{id}/avatar", c.avatar)
}

type avatarReq struct {
	AvatarImageId string `json:"avatar_image_id"`
}

func (c *ImageController) setAvatar(w http.ResponseWriter, r *http.Request, me model.Member) {
	var req avatarReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_input")
		return
	}
	if err := c.Usecase.SetAvatar(me, req.AvatarImageId); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, req)
}

func (c *ImageController) avatar(w http.ResponseWriter, r *http.Request) {
	img, err := c.Usecase.Avatar(r.PathValue("id"))
	h := w.Header()
	if err != nil {
		h.Set("Cache-Control", "no-store") // 「まだ無い」を覚えさせない（登録の直後に画像を付けたとき）
		writeErr(w, err)
		return
	}
	h.Set("Cache-Control", "public, max-age=60")
	h.Set("Content-Type", img.ContentType)
	h.Set("X-Content-Type-Options", "nosniff")
	w.Write(img.Data)
}

func (c *ImageController) upload(w http.ResponseWriter, r *http.Request, me model.Member) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, usecase.ImageMaxBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_input") // 大きすぎる
		return
	}
	id, err := c.Usecase.Upload(me, data)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (c *ImageController) get(w http.ResponseWriter, r *http.Request) {
	img, err := c.Usecase.Get(r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", img.ContentType)
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	h.Set("X-Content-Type-Options", "nosniff")
	w.Write(img.Data)
}
