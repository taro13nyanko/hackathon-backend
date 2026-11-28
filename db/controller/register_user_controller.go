package controller

import (
	"encoding/json"
	"log"
	"net/http"

	"db/usecase"
)

// RegisterUserController は POST /user（ユーザーを登録する）に対応する。
type RegisterUserController struct {
	uc *usecase.RegisterUserUsecase
}

func NewRegisterUserController(uc *usecase.RegisterUserUsecase) *RegisterUserController {
	return &RegisterUserController{uc: uc}
}

// リクエストボディの形式: {"name": "taro", "age": 20}
type registerUserRequest struct {
	Name string `json:"name"`
	Age  int    `json:"age"`
}

func (c *RegisterUserController) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	var req registerUserRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		log.Printf("fail: json decode, %v\n", err)
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	// 入力値チェック（名前・年齢）は usecase → model が担当する。
	// 不正な入力は 400 を返す。
	if err := c.uc.Execute(req.Name, req.Age); err != nil {
		log.Printf("fail: register user, %v\n", err)
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	w.WriteHeader(http.StatusOK)
}
