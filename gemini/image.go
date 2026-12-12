package gemini

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
)

// 画像を作る（商品の写真が無いとき、AI に商品の写真を描かせる）。
//
// 画像を返せるモデル（Nano Banana 系）に generateContent を responseModalities: [TEXT, IMAGE] で呼び、
// 返ってきた最初の画像（inlineData）を返す。文章を作る generate() とは返り値の大きさが違う（画像は数MB）ので別に読む。

// DefaultImageModels は画像を作るモデルの候補（上から順に試す）。ImageModels が空のときに使う。
// 速くて安い flash を先に試す（写真の無い既存の商品にまとめて描くので。2026-12-12）。
var DefaultImageModels = []string{"gemini-2.5-flash-image", "gemini-3-pro-image-preview"}

// imageResponseMax は画像の返事を読む上限（base64 なので画像の約1.33倍。1024px の PNG でも数MB）。
const imageResponseMax = 24 << 20

// ErrNoImage は返事に画像が入っていなかったとき（安全のため断られた等）。
var ErrNoImage = errors.New("gemini: no image in response")

// GenerateImage は prompt から画像を1枚作って返す（MimeType と、base64 を戻したバイト列）。
// 使うモデルは ImageModels（空なら DefaultImageModels）を上から試し、最初に成功したモデルを覚えて次からそれを使う。
// モデルが無い（404・403、または「モデルが無い・対応していない」という 400）ときだけ次の候補に進む。それ以外の失敗はそのまま返す。
func (c *Client) GenerateImage(ctx context.Context, prompt string) (Image, error) {
	models := c.ImageModels
	if len(models) == 0 {
		models = DefaultImageModels
	}
	start := int(c.imageModel.Load())
	if start >= len(models) {
		start = 0
	}
	var lastErr error
	for i := start; i < len(models); i++ {
		img, err := c.generateImage(ctx, models[i], prompt)
		if err == nil {
			if int(c.imageModel.Load()) != i {
				c.imageModel.Store(int32(i))
				log.Printf("gemini: 画像のモデルは %s を使う", models[i])
			}
			return img, nil
		}
		lastErr = err
		if !modelMissing(err) {
			return Image{}, err
		}
		log.Printf("gemini: 画像のモデル %s が使えないので次を試す: %v", models[i], err)
	}
	return Image{}, lastErr
}

// modelMissing はモデルが無い・対応していないエラーか（次の候補に進んでよいか）。
// プレビューのモデルは、プロジェクトに使う許可が無いと 403 になるので、403 も次へ進む。
func modelMissing(err error) bool {
	var se *statusError
	if !errors.As(err, &se) {
		return false
	}
	if se.code == http.StatusNotFound || se.code == http.StatusForbidden {
		return true
	}
	if se.code != http.StatusBadRequest {
		return false
	}
	b := strings.ToLower(se.body)
	for _, s := range []string{"not found", "not supported", "unsupported", "does not exist", "is not available", "response modalities", "responsemodalities"} {
		if strings.Contains(b, s) {
			return true
		}
	}
	return false
}

func (c *Client) generateImage(ctx context.Context, model, prompt string) (Image, error) {
	token, err := c.accessToken(ctx)
	if err != nil {
		return Image{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	body, _ := json.Marshal(map[string]any{
		"contents":         []map[string]any{{"role": "user", "parts": []map[string]string{{"text": prompt}}}},
		"generationConfig": map[string]any{"responseModalities": []string{"TEXT", "IMAGE"}},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.urlFor(model), bytes.NewReader(body))
	if err != nil {
		return Image{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.httpClient().Do(req)
	if err != nil {
		return Image{}, fmt.Errorf("gemini: %w", err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, imageResponseMax))
	if err != nil {
		return Image{}, fmt.Errorf("gemini: read: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		return Image{}, &statusError{code: res.StatusCode, body: truncate(string(raw), 500)}
	}
	var out struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Thought    bool `json:"thought"`
					InlineData *struct {
						MimeType string `json:"mimeType"`
						Data     string `json:"data"`
					} `json:"inlineData"`
				} `json:"parts"`
			} `json:"content"`
			FinishReason string `json:"finishReason"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return Image{}, fmt.Errorf("gemini: decode: %w", err)
	}
	if len(out.Candidates) == 0 {
		return Image{}, fmt.Errorf("%w: no candidates: %s", ErrNoImage, truncate(string(raw), 300))
	}
	// 考え中の下書き画像（thought: true）は飛ばして、最初の本番の画像を使う
	for _, p := range out.Candidates[0].Content.Parts {
		if p.Thought || p.InlineData == nil || p.InlineData.Data == "" {
			continue
		}
		data, err := base64.StdEncoding.DecodeString(p.InlineData.Data)
		if err != nil {
			return Image{}, fmt.Errorf("gemini: base64: %w", err)
		}
		return Image{MimeType: p.InlineData.MimeType, Data: data}, nil
	}
	return Image{}, fmt.Errorf("%w (finishReason=%s)", ErrNoImage, out.Candidates[0].FinishReason)
}

// urlFor は model を呼ぶ URL。テスト用の Endpoint に {model} があれば、そこをモデル名に置き換える。
func (c *Client) urlFor(model string) string {
	if c.Endpoint != "" {
		return strings.ReplaceAll(c.Endpoint, "{model}", model)
	}
	return c.modelURL(model)
}
