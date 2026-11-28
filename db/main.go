package main

import (
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	_ "github.com/go-sql-driver/mysql"

	"db/controller"
	"db/dao"
	"db/usecase"
)

func main() {
	user := os.Getenv("MYSQL_USER")
	pass := os.Getenv("MYSQL_PWD")
	host := os.Getenv("MYSQL_HOST")
	dbName := os.Getenv("MYSQL_DATABASE")
	connStr := fmt.Sprintf("%s:%s@%s/%s", user, pass, host, dbName)

	db, err := sql.Open("mysql", connStr)
	if err != nil {
		log.Fatalf("fail: sql.Open, %v\n", err)
	}
	if err := db.Ping(); err != nil {
		log.Fatalf("fail: db.Ping, %v\n", err)
	}

	userDAO := dao.NewUserDAO(db)
	searchUC := usecase.NewSearchUserUsecase(userDAO)
	registerUC := usecase.NewRegisterUserUsecase(userDAO)

	mux := http.NewServeMux()
	mux.Handle("/user", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			controller.NewSearchUserController(searchUC).ServeHTTP(w, r)
		case http.MethodPost:
			controller.NewRegisterUserController(registerUC).ServeHTTP(w, r)
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))

	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
		<-sigCh
		if err := db.Close(); err != nil {
			log.Printf("fail: db.Close, %v\n", err)
		}
		os.Exit(0)
	}()

	log.Println("listening on :8000")
	if err := http.ListenAndServe(":8000", mux); err != nil {
		log.Fatalf("fail: http.ListenAndServe, %v\n", err)
	}
}
