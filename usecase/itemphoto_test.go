package usecase

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hackathon-backend/gemini"
	"hackathon-backend/model"
)

// pngOf は w×h の PNG（左半分が透明、右半分が赤）。
func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := w / 2; x < w; x++ {
			img.Set(x, y, color.NRGBA{R: 255, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// fakePhotoGen は決まった画像（かエラー）を返し、同時に呼ばれた数の最大を数える。
type fakePhotoGen struct {
	data    []byte
	err     error
	wait    bool          // true なら ctx が切れるまで待つ
	delay   time.Duration // 返すまでの時間
	calls   atomic.Int32
	running atomic.Int32
	peak    atomic.Int32
	mu      sync.Mutex
	prompts []string
}

func (f *fakePhotoGen) GenerateImage(ctx context.Context, prompt string) (gemini.Image, error) {
	f.calls.Add(1)
	n := f.running.Add(1)
	defer f.running.Add(-1)
	for {
		p := f.peak.Load()
		if n <= p || f.peak.CompareAndSwap(p, n) {
			break
		}
	}
	f.mu.Lock()
	f.prompts = append(f.prompts, prompt)
	f.mu.Unlock()
	if f.wait {
		<-ctx.Done()
		return gemini.Image{}, ctx.Err()
	}
	if f.delay > 0 {
		time.Sleep(f.delay)
	}
	if f.err != nil {
		return gemini.Image{}, f.err
	}
	return gemini.Image{MimeType: "image/png", Data: f.data}, nil
}

// fakePhotoStore は写真の無い商品をメモリで持つ（DAO と同じく、まだ写真が無いときだけ付ける）。
type fakePhotoStore struct {
	mu    sync.Mutex
	items []model.Item
	limit int
}

func (f *fakePhotoStore) FindWithoutPhoto(limit int) ([]model.Item, error) {
	f.limit = limit
	out := []model.Item{}
	for _, it := range f.items {
		if it.PhotoImageId == "" && !it.IsHidden() && len(out) < limit {
			out = append(out, it)
		}
	}
	return out, nil
}

func (f *fakePhotoStore) SetAIPhoto(itemId, imageId string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.items {
		if f.items[i].Id == itemId && f.items[i].PhotoImageId == "" {
			f.items[i].PhotoImageId, f.items[i].PhotoAI = imageId, true
			return true, nil
		}
	}
	return false, nil
}

// syncImages は並行して保存しても壊れない画像置き場。
type syncImages struct {
	mu   sync.Mutex
	imgs []model.Image
}

func (s *syncImages) Insert(img model.Image) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.imgs = append(s.imgs, img)
	return nil
}

func photoItem(id string, seller bool) model.Item {
	it := model.Item{Id: id, Title: "マグカップ " + id, Description: "白い陶器", ModerationStatus: model.ModerationOK}
	if seller {
		it.Seller = &model.Seller{Id: "S-" + id}
	}
	return it
}

func TestShrinkPhoto(t *testing.T) {
	ct, out, err := ShrinkPhoto(pngOf(t, 1024, 512))
	if err != nil || ct != "image/jpeg" || http.DetectContentType(out) != "image/jpeg" || len(out) > ImageMaxBytes {
		t.Fatalf("JPEG にする: %s %d %v", ct, len(out), err)
	}
	img, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil || img.Bounds().Dx() != ItemPhotoSide || img.Bounds().Dy() != ItemPhotoSide/2 {
		t.Fatalf("長い辺を %d px に: %v %v", ItemPhotoSide, img.Bounds(), err)
	}
	if r, g, b, _ := img.At(10, 10).RGBA(); r>>8 < 240 || g>>8 < 240 || b>>8 < 240 {
		t.Errorf("透明は白にする: %d %d %d", r>>8, g>>8, b>>8)
	}
	if r, g, _, _ := img.At(700, 100).RGBA(); r>>8 < 200 || g>>8 > 60 {
		t.Errorf("赤は赤のまま: %d %d", r>>8, g>>8)
	}
	// 縦長・小さい画像（縮めない）
	_, out, _ = ShrinkPhoto(pngOf(t, 300, 900))
	if img, _ := jpeg.Decode(bytes.NewReader(out)); img.Bounds().Dx() != 256 || img.Bounds().Dy() != ItemPhotoSide {
		t.Errorf("縦長: %v", img.Bounds())
	}
	_, out, _ = ShrinkPhoto(pngOf(t, 100, 80))
	if img, _ := jpeg.Decode(bytes.NewReader(out)); img.Bounds().Dx() != 100 {
		t.Errorf("小さい画像は大きくしない: %v", img.Bounds())
	}
	// 読めない形式：受け付ける形式（webp）で小さければそのまま、そうでなければエラー
	webp := append([]byte("RIFF\x10\x00\x00\x00WEBPVP8 "), make([]byte, 20)...)
	if ct, out, err := ShrinkPhoto(webp); err != nil || ct != "image/webp" || !bytes.Equal(out, webp) {
		t.Errorf("webp はそのまま: %s %v", ct, err)
	}
	if _, _, err := ShrinkPhoto([]byte("GIF89a not really")); err == nil {
		t.Error("受け付けない形式はエラー")
	}
}

func TestGenerateMissing(t *testing.T) {
	store := &fakePhotoStore{items: []model.Item{photoItem("A", true), photoItem("B", false), photoItem("C", true)}}
	imgs := &syncImages{}
	gen := &fakePhotoGen{data: pngOf(t, 1024, 1024)}
	uc := &ItemPhotoUsecase{Store: store, Images: imgs, Gen: gen}
	res, err := uc.GenerateMissing(context.Background(), 0)
	if err != nil || len(res) != 3 || store.limit != ItemPhotoBatchDefault {
		t.Fatalf("%v %v limit=%d", res, err, store.limit)
	}
	if res[0].Status != PhotoGenerated || res[2].Status != PhotoGenerated || res[0].ImageId == "" {
		t.Errorf("出品者のいる商品は描いて付ける: %+v", res)
	}
	if res[1].Status != PhotoSkipped || res[1].Reason != "no_seller" {
		t.Errorf("出品者のいない見本データは飛ばす: %+v", res[1])
	}
	if gen.calls.Load() != 2 || len(imgs.imgs) != 2 {
		t.Errorf("見本データには Gemini を呼ばない: calls=%d imgs=%d", gen.calls.Load(), len(imgs.imgs))
	}
	a := store.items[0]
	if !a.PhotoAI || a.PhotoImageId != res[0].ImageId {
		t.Errorf("写真と photo_ai を付ける: %+v", a)
	}
	for _, img := range imgs.imgs {
		if img.ContentType != "image/jpeg" || !strings.HasPrefix(img.OwnerId, "S-") {
			t.Errorf("出品者の JPEG として保存: %s %s", img.ContentType, img.OwnerId)
		}
	}
	if store.items[1].PhotoImageId != "" {
		t.Error("見本データはそのまま")
	}
	p := gen.prompts[0]
	for _, want := range []string{"マグカップ", "白い陶器", "No text", "no people", "no watermarks", "light background"} {
		if !strings.Contains(p, want) {
			t.Errorf("指示に %q が無い: %s", want, p)
		}
	}
	// limit の上限
	if _, _ = uc.GenerateMissing(context.Background(), 999); store.limit != ItemPhotoBatchMax {
		t.Errorf("limit は最大 %d: %d", ItemPhotoBatchMax, store.limit)
	}
}

func TestGenerateMissingFailureLeavesItem(t *testing.T) {
	store := &fakePhotoStore{items: []model.Item{photoItem("A", true)}}
	imgs := &syncImages{}
	uc := &ItemPhotoUsecase{Store: store, Images: imgs, Gen: &fakePhotoGen{err: gemini.ErrNoImage}}
	res, err := uc.GenerateMissing(context.Background(), 5)
	if err != nil || len(res) != 1 || res[0].Status != PhotoFailed || res[0].Reason != "no_image" {
		t.Fatalf("1件の失敗は結果に入れる: %+v %v", res, err)
	}
	if store.items[0].PhotoImageId != "" || store.items[0].PhotoAI || len(imgs.imgs) != 0 {
		t.Errorf("失敗したら商品も画像も触らない: %+v %d", store.items[0], len(imgs.imgs))
	}
	// 描けたが読めない画像（受け付けない形式）も失敗
	uc.Gen = &fakePhotoGen{data: []byte("not an image")}
	if res, _ := uc.GenerateMissing(context.Background(), 5); res[0].Status != PhotoFailed || res[0].Reason != "bad_image" || store.items[0].PhotoImageId != "" {
		t.Errorf("読めない画像は失敗: %+v", res)
	}
}

func TestGenerateMissingConcurrency(t *testing.T) {
	store := &fakePhotoStore{}
	for _, id := range []string{"1", "2", "3", "4", "5", "6", "7", "8"} {
		store.items = append(store.items, photoItem(id, true))
	}
	gen := &fakePhotoGen{data: pngOf(t, 16, 16), delay: 30 * time.Millisecond}
	uc := &ItemPhotoUsecase{Store: store, Images: &syncImages{}, Gen: gen}
	res, err := uc.GenerateMissing(context.Background(), 20)
	if err != nil || len(res) != 8 {
		t.Fatal(res, err)
	}
	if p := gen.peak.Load(); p > ItemPhotoParallel || p < 2 {
		t.Errorf("同時に呼ぶのは %d 件まで（並行はする）: %d", ItemPhotoParallel, p)
	}
	for i, r := range res {
		if r.Status != PhotoGenerated || r.ItemId != store.items[i].Id {
			t.Errorf("結果は商品の順: %d %+v", i, r)
		}
	}
}

// 描いている間に出品者が写真を付けたら上書きしない。
func TestGenerateMissingDoesNotOverwrite(t *testing.T) {
	store := &fakePhotoStore{items: []model.Item{photoItem("A", true)}}
	uc := &ItemPhotoUsecase{Store: &racyStore{store}, Images: &syncImages{}, Gen: &fakePhotoGen{data: pngOf(t, 8, 8)}}
	res, _ := uc.GenerateMissing(context.Background(), 1)
	if res[0].Status != PhotoSkipped || res[0].Reason != "already_has_photo" || store.items[0].PhotoImageId != "USER" || store.items[0].PhotoAI {
		t.Errorf("%+v %+v", res, store.items[0])
	}
}

// racyStore は探した直後に、出品者が写真を付けたことにする。
type racyStore struct{ *fakePhotoStore }

func (r *racyStore) FindWithoutPhoto(limit int) ([]model.Item, error) {
	items, err := r.fakePhotoStore.FindWithoutPhoto(limit)
	r.items[0].PhotoImageId = "USER"
	return items, err
}

// ---- 出品（Create）のとき ----

func TestCreateWithoutPhotoGetsAIPhoto(t *testing.T) {
	store, imgs := &fakeItemStore{}, &fakeImageStore{}
	gen := &fakePhotoGen{data: pngOf(t, 1024, 1024)}
	uc := &ItemUsecase{Store: store, Images: imgs, Photos: gen}
	res, err := uc.Create(context.Background(), testSeller, model.ItemCreateReq{Title: "マグカップ", Description: "白", Price: 1000})
	if err != nil {
		t.Fatal(err)
	}
	it := store.items[0]
	if it.PhotoImageId == "" || !it.PhotoAI || res.PhotoImageId != it.PhotoImageId || !res.PhotoAI {
		t.Fatalf("AI の写真を付ける: %+v %+v", it, res)
	}
	img := imgs.imgs[it.PhotoImageId]
	if img.OwnerId != testSeller.Id || img.ContentType != "image/jpeg" {
		t.Errorf("出品者の JPEG として保存: %+v", img.OwnerId)
	}
}

func TestCreateWithUserPhotoNeverCallsGenerator(t *testing.T) {
	store, imgs := &fakeItemStore{}, &fakeImageStore{}
	imgs.Insert(model.Image{Id: "MINE", OwnerId: testSeller.Id, ContentType: "image/png", Data: tinyPNG})
	gen := &fakePhotoGen{data: pngOf(t, 8, 8)}
	uc := &ItemUsecase{Store: store, Images: imgs, Photos: gen}
	res, err := uc.Create(context.Background(), testSeller, model.ItemCreateReq{Title: "a", Price: 1000, PhotoImageId: "MINE"})
	if err != nil || gen.calls.Load() != 0 {
		t.Fatalf("自分の写真なら描かない: %v calls=%d", err, gen.calls.Load())
	}
	if it := store.items[0]; it.PhotoImageId != "MINE" || it.PhotoAI || res.PhotoAI {
		t.Errorf("出品者の写真のまま: %+v", it)
	}
}

func TestCreateSucceedsWhenPhotoFails(t *testing.T) {
	cases := map[string]*fakePhotoGen{
		"失敗":     {err: errors.New("down")},
		"時間切れ":   {wait: true},
		"読めない画像": {data: []byte("garbage")},
	}
	for name, gen := range cases {
		store, imgs := &fakeItemStore{}, &fakeImageStore{}
		uc := &ItemUsecase{Store: store, Images: imgs, Photos: gen, PhotoTimeout: 50 * time.Millisecond}
		start := time.Now()
		res, err := uc.Create(context.Background(), testSeller, model.ItemCreateReq{Title: "a", Price: 1000})
		if err != nil || len(store.items) != 1 {
			t.Fatalf("%s: 写真なしで出品は通す: %v", name, err)
		}
		if it := store.items[0]; it.PhotoImageId != "" || it.PhotoAI || res.PhotoAI || len(imgs.imgs) != 0 {
			t.Errorf("%s: 写真なし: %+v", name, it)
		}
		if time.Since(start) > 2*time.Second {
			t.Errorf("%s: 時間切れで打ち切る", name)
		}
	}
}

// 写真の無い商品すべてに描く。失敗した物は二度試さず、最後まで進む（失敗が先頭に居座って止まらない）。
func TestFillAll(t *testing.T) {
	store := &fakePhotoStore{}
	for i := 0; i < 25; i++ {
		store.items = append(store.items, photoItem(fmt.Sprintf("it%02d", i), true))
	}
	store.items = append(store.items, photoItem("noseller", false))
	gen := &fakePhotoGen{data: pngOf(t, 64, 64)}
	uc := &ItemPhotoUsecase{Store: store, Images: &syncImages{}, Gen: gen}
	sum := uc.FillAll(context.Background())
	if sum.Generated != 25 || sum.Skipped != 1 || sum.Stopped != "" {
		t.Fatalf("全部描く: %+v", sum)
	}
}

// 最初の束が1件も描けなければ、モデルが使えないとみてやめる（呼び続けない）。
func TestFillAllStopsWhenModelUnavailable(t *testing.T) {
	store := &fakePhotoStore{}
	for i := 0; i < 30; i++ {
		store.items = append(store.items, photoItem(fmt.Sprintf("it%02d", i), true))
	}
	gen := &fakePhotoGen{err: errors.New("404 not found")}
	uc := &ItemPhotoUsecase{Store: store, Images: &syncImages{}, Gen: gen}
	sum := uc.FillAll(context.Background())
	if sum.Stopped != "model_unavailable" || gen.calls.Load() != int32(ItemPhotoBatchDefault) {
		t.Fatalf("10件でやめる: %+v calls=%d", sum, gen.calls.Load())
	}
}
