// CD(Continuous Delivery / Deployment)章の課題用 HTTP サーバー。
// 「Go(HTTP Server)」章で作成した main.go をベースに、Cloud Run 上で
// 動かすために待ち受けポートを環境変数 PORT から読むようにしている
// （PORT が無いローカル環境では 8000 を使う）。
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
)

type responseMessage struct {
	Message string `json:"message"`
}

func handler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	// クエリパラメータ name の値で挨拶を変える（例: /hello?name=taro）
	name := r.URL.Query().Get("name")
	if name == "" {
		name = "world"
	}

	w.Header().Set("Content-Type", "application/json")
	bytes, err := json.Marshal(responseMessage{
		Message: "Hello, " + name + "!",
	})
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if _, err := w.Write(bytes); err != nil {
		log.Printf("fail: w.Write, %v\n", err)
	}
}

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8000"
	}
	http.HandleFunc("/hello", handler)
	log.Printf("listening on :%s\n", port)
	if err := http.ListenAndServe(":"+port, nil); err != nil {
		log.Fatalf("fail: http.ListenAndServe, %v\n", err)
	}
}
