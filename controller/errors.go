package controller

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"hackathon-backend/model"
	"hackathon-backend/usecase"
)

// writeError はエラーを {"error": "<コード>"} で返す（コードの一覧は 設計/openapi.yaml の Error）。
func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

// writeErr は usecase / dao から返ってきたエラーを、HTTP のステータスとコードに変える。
func writeErr(w http.ResponseWriter, err error) {
	var prohibited *usecase.ProhibitedError
	switch {
	case errors.As(err, &prohibited):
		// 出品できない物（出品の確認で block）。画面に理由とカテゴリを出す
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error": "prohibited", "reason": prohibited.Reason, "categories": prohibited.Categories,
		})
	case errors.Is(err, usecase.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, "invalid_input")
	case errors.Is(err, usecase.ErrTooMany):
		writeError(w, http.StatusTooManyRequests, "too_many")
	case errors.Is(err, model.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found")
	case errors.Is(err, model.ErrAlreadyRegistered):
		writeError(w, http.StatusConflict, "already_registered")
	case errors.Is(err, model.ErrAlreadySold):
		writeError(w, http.StatusConflict, "already_sold")
	case errors.Is(err, model.ErrNotLower):
		writeError(w, http.StatusConflict, "not_lower")
	case errors.Is(err, model.ErrOwnItem):
		writeError(w, http.StatusConflict, "own_item")
	case errors.Is(err, model.ErrNoSeller):
		writeError(w, http.StatusConflict, "no_seller")
	case errors.Is(err, model.ErrImageQuota):
		writeError(w, http.StatusTooManyRequests, "image_quota")
	case errors.Is(err, model.ErrFigureExists):
		writeError(w, http.StatusConflict, "figure_exists")
	case errors.Is(err, model.ErrPitchExists):
		writeError(w, http.StatusConflict, "pitch_exists")
	case errors.Is(err, model.ErrOwnPost):
		writeError(w, http.StatusConflict, "own_post")
	case errors.Is(err, model.ErrNotWant):
		writeError(w, http.StatusConflict, "not_want")
	case errors.Is(err, model.ErrOverBudget):
		writeError(w, http.StatusUnprocessableEntity, "over_budget")
	case errors.Is(err, model.ErrAgentNotAllowed):
		writeError(w, http.StatusForbidden, "agent_not_allowed")
	case errors.Is(err, model.ErrAlreadyRated):
		writeError(w, http.StatusConflict, "already_rated")
	case errors.Is(err, model.ErrNotSold):
		writeError(w, http.StatusConflict, "not_sold")
	case errors.Is(err, model.ErrAIOff):
		writeError(w, http.StatusConflict, "ai_off")
	case errors.Is(err, usecase.ErrAIUnavailable):
		log.Printf("fail: ai, %v", err)
		writeError(w, http.StatusBadGateway, "ai_unavailable")
	case errors.Is(err, model.ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden")
	default:
		log.Printf("fail: %v", err)
		writeError(w, http.StatusInternalServerError, "internal")
	}
}

// writeJSON は v を JSON で返す。
func writeJSON(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		log.Printf("fail: json.Marshal, %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(b)
}
