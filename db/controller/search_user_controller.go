package controller

import (
	"encoding/json"
	"log"
	"net/http"

	"db/usecase"
)

type SearchUserController struct {
	uc *usecase.SearchUserUsecase
}

func NewSearchUserController(uc *usecase.SearchUserUsecase) *SearchUserController {
	return &SearchUserController{uc: uc}
}

func (c *SearchUserController) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	name := r.URL.Query().Get("name")
	if name == "" {
		log.Println("fail: name is empty")
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	users, err := c.uc.Execute(name)
	if err != nil {
		log.Printf("fail: search user, %v\n", err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	bytes, err := json.Marshal(users)
	if err != nil {
		log.Printf("fail: json.Marshal, %v\n", err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if _, err := w.Write(bytes); err != nil {
		log.Printf("fail: w.Write, %v\n", err)
	}
}
