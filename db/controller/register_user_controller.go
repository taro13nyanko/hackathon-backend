package controller

import (
	"encoding/json"
	"log"
	"net/http"

	"db/usecase"
)

type RegisterUserController struct {
	uc *usecase.RegisterUserUsecase
}

func NewRegisterUserController(uc *usecase.RegisterUserUsecase) *RegisterUserController {
	return &RegisterUserController{uc: uc}
}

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

	if err := c.uc.Execute(req.Name, req.Age); err != nil {
		log.Printf("fail: register user, %v\n", err)
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	w.WriteHeader(http.StatusOK)
}
