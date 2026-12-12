package gemini

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func tok(context.Context) (string, error) { return "tok", nil }

// 画像の返事：考え中の下書き画像は飛ばし、最初の本番の画像を返す。generationConfig は responseModalities を送る。
func TestGenerateImage(t *testing.T) {
	var got map[string]any
	var path string
	big := strings.Repeat("A", 2<<20) // 1<<20 を超える返事も読めること（base64 で 2MB）
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &got)
		io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"描きます"},{"thought":true,"inlineData":{"mimeType":"image/png","data":"eHg="}},{"inlineData":{"mimeType":"image/png","data":"`+big+`"}}]}}]}`)
	}))
	defer srv.Close()
	c := &Client{Endpoint: srv.URL + "/{model}", Token: tok}
	img, err := c.GenerateImage(context.Background(), "白いマグカップ")
	if err != nil {
		t.Fatal(err)
	}
	if img.MimeType != "image/png" || len(img.Data) != (2<<20)/4*3 {
		t.Fatalf("本番の画像を返すこと: %s %d", img.MimeType, len(img.Data))
	}
	if path != "/"+DefaultImageModels[0] {
		t.Errorf("最初の候補のモデルを呼ぶ: %s", path)
	}
	s := mustJSON(got)
	for _, want := range []string{`"responseModalities":["TEXT","IMAGE"]`, "白いマグカップ"} {
		if !strings.Contains(s, want) {
			t.Errorf("%s を送ること: %s", want, s)
		}
	}
}

// 1つ目のモデルが無い（404）なら2つ目を試し、成功したモデルを覚えて次からそれだけを呼ぶ。
func TestGenerateImageModelFallback(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, strings.TrimPrefix(r.URL.Path, "/"))
		mu.Unlock()
		switch r.URL.Path {
		case "/a":
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"error":{"code":404,"message":"Publisher Model was not found"}}`)
		case "/b":
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"error":{"code":400,"message":"Model does not support the requested response modalities: image"}}`)
		case "/c":
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `{"error":{"code":403,"message":"Permission denied on resource"}}`)
		default:
			io.WriteString(w, `{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/jpeg","data":"YWJj"}}]}}]}`)
		}
	}))
	defer srv.Close()
	c := &Client{Endpoint: srv.URL + "/{model}", Token: tok, ImageModels: []string{"a", "b", "c", "d"}}
	img, err := c.GenerateImage(context.Background(), "p")
	if err != nil || string(img.Data) != "abc" {
		t.Fatalf("%v %q", err, img.Data)
	}
	if strings.Join(calls, ",") != "a,b,c,d" {
		t.Fatalf("a・b・c が使えないので d まで進む: %v", calls)
	}
	if _, err := c.GenerateImage(context.Background(), "p"); err != nil || strings.Join(calls, ",") != "a,b,c,d,d" {
		t.Fatalf("2回目は覚えた d だけ: %v %v", calls, err)
	}
}

// モデルが無い以外のエラー（安全で断られた 400・500・画像なし）は次へ進まずにそのまま返す。
func TestGenerateImageNoFallbackOnOtherErrors(t *testing.T) {
	cases := map[string]struct {
		code int
		body string
	}{
		"400":  {400, `{"error":{"code":400,"message":"Request contains an invalid argument."}}`},
		"500":  {500, `{"error":{"code":500}}`},
		"画像なし": {200, `{"candidates":[{"content":{"parts":[{"text":"描けません"}]},"finishReason":"IMAGE_SAFETY"}]}`},
	}
	for name, tc := range cases {
		calls := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			w.WriteHeader(tc.code)
			io.WriteString(w, tc.body)
		}))
		c := &Client{Endpoint: srv.URL + "/{model}", Token: tok, ImageModels: []string{"a", "b"}}
		_, err := c.GenerateImage(context.Background(), "p")
		srv.Close()
		if err == nil || calls != 1 {
			t.Errorf("%s: エラーを返し、呼ぶのは1回: %v %d", name, err, calls)
		}
		if name == "画像なし" && !errors.Is(err, ErrNoImage) {
			t.Errorf("画像なしは ErrNoImage: %v", err)
		}
	}
}

// 全部の候補が無ければ、最後のエラーを返す。
func TestGenerateImageAllMissing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	c := &Client{Endpoint: srv.URL + "/{model}", Token: tok, ImageModels: []string{"a", "b"}}
	if _, err := c.GenerateImage(context.Background(), "p"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("404 を返す: %v", err)
	}
}

func TestModelURL(t *testing.T) {
	c := &Client{Project: "p", Location: "global", Model: "text"}
	if got := c.urlFor("gemini-2.5-flash-image"); got != "https://aiplatform.googleapis.com/v1/projects/p/locations/global/publishers/google/models/gemini-2.5-flash-image:generateContent" {
		t.Fatal(got)
	}
	if !strings.HasSuffix(c.url(), "/models/text:generateContent") {
		t.Fatal(c.url())
	}
}
