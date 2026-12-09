package usecase

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"hackathon-backend/gemini"
	"hackathon-backend/model"
)

type fakeImgGen struct {
	prompt, mime string
	images       int
	out          string
	err          error
}

func (f *fakeImgGen) GenerateFromImages(_ context.Context, _, prompt string, imgs []gemini.Image) (string, error) {
	f.prompt, f.mime, f.images = prompt, imgs[0].MimeType, len(imgs)
	return f.out, f.err
}

var pngHead = []byte("\x89PNG\r\n\x1a\n0000000000")

func TestFigureFromImage(t *testing.T) {
	gen := &fakeImgGen{out: "```json\n" + `{"name":"ランプ","caption":"ランプさん","parts":[{"shape":"cone","size":[0.4,1,0.9],"pos":[0,1.6,0],"color":"#FFD166"}],"face":{"part":0,"style":"sleepy","y":1.5}}` + "\n```"}
	uc := &FigureUsecase{Gen: gen}
	me := model.Member{Id: "m1"}
	f, err := uc.Make(context.Background(), me, FigureInput{Photo: pngHead, Name: " デスクライト "})
	if err != nil || f.Name != "ランプ" || len(f.Parts) != 1 || f.Parts[0].Color != "#ffd166" || f.Face.Style != "sleepy" {
		t.Fatalf("%+v %v", f, err)
	}
	if gen.mime != "image/png" || !strings.Contains(gen.prompt, "「デスクライト」") {
		t.Errorf("画像の種類と商品名を渡すこと: %q %q", gen.mime, gen.prompt)
	}
	for _, img := range [][]byte{nil, []byte("hello, not an image"), make([]byte, FigureImageMax+1)} {
		if _, err := uc.Make(context.Background(), me, FigureInput{Photo: img, Name: ""}); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("画像でないものは ErrInvalidInput: %v", err)
		}
	}
	gen.out = "すみません"
	if _, err := uc.Make(context.Background(), me, FigureInput{Photo: pngHead, Name: ""}); !errors.Is(err, ErrAIOutput) {
		t.Errorf("読めない出力は ErrAIOutput: %v", err)
	}
}

func TestFigureRateLimit(t *testing.T) {
	now := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	uc := &FigureUsecase{Gen: &fakeImgGen{out: `{"parts":[{"shape":"sphere","size":[1],"pos":[0,1,0]}]}`}, Now: func() time.Time { return now }}
	me := model.Member{Id: "m1"}
	for i := 0; i < FigurePerMinute; i++ {
		if _, err := uc.Make(context.Background(), me, FigureInput{Photo: pngHead, Name: ""}); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, err := uc.Make(context.Background(), me, FigureInput{Photo: pngHead, Name: ""}); !errors.Is(err, ErrTooMany) {
		t.Fatalf("呼びすぎ: %v", err)
	}
	now = now.Add(61 * time.Second)
	if _, err := uc.Make(context.Background(), me, FigureInput{Photo: pngHead, Name: ""}); err != nil {
		t.Fatalf("1分たてば使える: %v", err)
	}
}

func TestParseFigureCleans(t *testing.T) {
	raw := `{"name":"` + strings.Repeat("長", 30) + `","parts":[
	  {"shape":"star","size":[1],"pos":[0,0,0]},
	  {"shape":"box","size":[1,1],"pos":[0,0,0]},
	  {"shape":"box","size":[99,0,1],"pos":[0,99,0],"color":"red","round":3},
	  {"shape":"label","size":[1,0.3],"pos":[0,1,0.5],"text":"` + strings.Repeat("字", 20) + `","color":"#ffffff"},
	  {"shape":"label","size":[1,0.3],"pos":[0,1,0.5],"text":" "},
	  {"shape":"torus","size":[0.5,0.1],"pos":[0,0,0],"arc":0,"rot":[90,0,0]}
	],"face":{"part":2,"style":"angry","scale":10}}`
	f, err := ParseFigure(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len([]rune(f.Name)) != FigureNameMax {
		t.Errorf("名前を切る: %q", f.Name)
	}
	if len(f.Parts) != 3 {
		t.Fatalf("形が無い・size が足りない・文字の無い札は捨てる: %d 個 %+v", len(f.Parts), f.Parts)
	}
	b := f.Parts[0]
	if b.Size[0] != 4 || b.Size[1] != 0.005 || b.Pos[1] != 5 || b.Color != "#cccccc" || *b.Round != 0.5 {
		t.Errorf("範囲に収める: %+v round=%v", b, *b.Round)
	}
	if l := f.Parts[1]; len([]rune(l.Text)) != FigureLabelMax || l.Color != "" || l.Ink != "#222222" {
		t.Errorf("札: %+v", l)
	}
	if *f.Parts[2].Arc != 10 {
		t.Errorf("arc: %v", *f.Parts[2].Arc)
	}
	if f.Face == nil || f.Face.Part != 0 || f.Face.Style != "smile" || *f.Face.Scale != 2 {
		t.Errorf("顔の番号を付け直し、表情と大きさを直す: %+v", f.Face)
	}

	f, _ = ParseFigure(`{"parts":[{"shape":"label","size":[1,1],"pos":[0,0,0],"text":"a"}],"face":{"part":0}}`)
	if f.Face != nil {
		t.Errorf("札には顔を付けない")
	}
	f, _ = ParseFigure(`{"parts":[{"shape":"sphere","size":[1],"pos":[0,0,0]}],"face":{"part":5}}`)
	if f.Face != nil {
		t.Errorf("無い部品の顔は消す")
	}
	if _, err := ParseFigure(`{"parts":[]}`); !errors.Is(err, ErrAIOutput) {
		t.Errorf("部品0個は ErrAIOutput: %v", err)
	}
	many := `{"parts":[` + strings.TrimSuffix(strings.Repeat(`{"shape":"sphere","size":[0.1],"pos":[0,0,0]},`, 60), ",") + `]}`
	if f, _ := ParseFigure(many); len(f.Parts) != FigurePartsMax {
		t.Errorf("部品は %d 個まで: %d", FigurePartsMax, len(f.Parts))
	}
}

func TestFigureFallback(t *testing.T) {
	main := &fakeImgGen{err: errors.New("404 model not found")}
	backup := &fakeImgGen{out: `{"parts":[{"shape":"sphere","size":[1],"pos":[0,1,0]}]}`}
	uc := &FigureUsecase{Gen: main, Fallback: backup}
	f, err := uc.Make(context.Background(), model.Member{Id: "m1"}, FigureInput{Photo: pngHead, Name: ""})
	if err != nil || len(f.Parts) != 1 || backup.mime == "" {
		t.Fatalf("賢いモデルが失敗したら予備でやり直す: %+v %v", f, err)
	}
	main.err, main.out = nil, "読めない"
	backup.mime = ""
	if _, err := uc.Make(context.Background(), model.Member{Id: "m2"}, FigureInput{Photo: pngHead, Name: ""}); err != nil || backup.mime == "" {
		t.Fatalf("出力が読めないときも予備でやり直す: %v", err)
	}
	uc.Fallback = nil
	if _, err := uc.Make(context.Background(), model.Member{Id: "m3"}, FigureInput{Photo: pngHead, Name: ""}); !errors.Is(err, ErrAIOutput) {
		t.Fatalf("予備がなければそのままエラー: %v", err)
	}
}

func TestFigureRefine(t *testing.T) {
	gen := &fakeImgGen{out: `{"parts":[{"shape":"sphere","size":[1],"pos":[0,1,0]},{"shape":"dome","size":[0.3],"pos":[0,0,0]}],"face":{"part":0,"style":"smile"}}`}
	uc := &FigureUsecase{Gen: gen}
	prev := &Figure{Name: "前回", Parts: []FigurePart{{Shape: "sphere", Size: []float64{1}, Pos: []float64{0, 1, 0}}}, Engine: "main"}
	f, err := uc.Make(context.Background(), model.Member{Id: "m1"}, FigureInput{Photo: pngHead, Name: "ハンバーグ", Previous: prev, Render: pngHead})
	if err != nil || len(f.Parts) != 2 || f.Engine != "main" {
		t.Fatalf("%+v %v", f, err)
	}
	if gen.images != 2 || !strings.Contains(gen.prompt, `"name":"前回"`) || strings.Contains(gen.prompt, `"engine"`) || !strings.Contains(gen.prompt, "見比べて") {
		t.Errorf("写真と描いた画像の2枚、前回の設計図（engine 抜き）を渡すこと: %d %q", gen.images, gen.prompt)
	}
	for _, in := range []FigureInput{{Photo: pngHead, Previous: prev}, {Photo: pngHead, Render: pngHead}, {Photo: pngHead, Previous: prev, Render: []byte("not image")}} {
		if _, err := uc.Make(context.Background(), model.Member{Id: "m2"}, in); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("仕上げには前回の設計図と画像の両方が要る: %v", err)
		}
	}
}

// fakeQuota は CallQuota の代わり（DB の ai_calls 表のように、全インスタンス共通で数える）。
type fakeQuota struct {
	calls map[string][]time.Time
	err   error
}

func (f *fakeQuota) Take(userId, kind string, now time.Time, windows []CallWindow) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	key := userId + "/" + kind
	for _, w := range windows {
		n := 0
		for _, t := range f.calls[key] {
			if t.After(now.Add(-w.Window)) {
				n++
			}
		}
		if n >= w.Max {
			return false, nil
		}
	}
	f.calls[key] = append(f.calls[key], now)
	return true, nil
}

// 2台のサーバー（FigureUsecase 2つ）が同じ記録係（DB）を共有すると、どちらに来ても合わせて数える。
func TestFigureQuotaSharedAcrossInstances(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	q := &fakeQuota{calls: map[string][]time.Time{}}
	gen := &fakeImgGen{out: `{"parts":[{"shape":"sphere","size":[1],"pos":[0,1,0]}]}`}
	a := &FigureUsecase{Gen: gen, Quota: q, Now: clock}
	b := &FigureUsecase{Gen: gen, Quota: q, Now: clock}
	me := model.Member{Id: "m1"}
	for i := 0; i < FigureShortMax; i++ {
		uc := a
		if i%2 == 1 {
			uc = b
		}
		if _, err := uc.Make(context.Background(), me, FigureInput{Photo: pngHead}); err != nil {
			t.Fatal(i, err)
		}
		now = now.Add(30 * time.Second) // 1回30秒かかっても、10分の窓に収まる
	}
	if _, err := b.Make(context.Background(), me, FigureInput{Photo: pngHead}); !errors.Is(err, ErrTooMany) {
		t.Fatalf("7回目は ErrTooMany: %v", err)
	}
	// 別の人は別に数える
	if _, err := a.Make(context.Background(), model.Member{Id: "m2"}, FigureInput{Photo: pngHead}); err != nil {
		t.Fatalf("別の人: %v", err)
	}
	// 10分たてば使えるが、1日の上限は残る
	for day := 0; ; day++ {
		now = now.Add(FigureShortWindow)
		ok := 0
		for i := 0; i < FigureShortMax; i++ {
			if _, err := a.Make(context.Background(), me, FigureInput{Photo: pngHead}); err == nil {
				ok++
			}
		}
		if ok < FigureShortMax {
			break
		}
		if day > 10 {
			t.Fatal("1日の上限が効いていない")
		}
	}
	if n := len(q.calls["m1/figure"]); n != FigureDayMax {
		t.Fatalf("1日の上限は %d 回、記録は %d 回", FigureDayMax, n)
	}
	// DB で数えられないときは AI を呼ばない
	q.err = errors.New("db down")
	gen.prompt = ""
	if _, err := a.Make(context.Background(), model.Member{Id: "m3"}, FigureInput{Photo: pngHead}); err == nil || errors.Is(err, ErrTooMany) {
		t.Fatalf("DB の失敗はエラー: %v", err)
	}
	if gen.prompt != "" {
		t.Fatal("DB の失敗のときに AI を呼んだ")
	}
}

// 管理者は DB の上限で数えない（デモの発表者が止まらないように）。
func TestFigureQuotaAdminExempt(t *testing.T) {
	q := &fakeQuota{calls: map[string][]time.Time{}}
	uc := &FigureUsecase{Gen: &fakeImgGen{out: `{"parts":[{"shape":"sphere","size":[1],"pos":[0,1,0]}]}`}, Quota: q}
	admin := model.Member{Id: "A1", Role: model.RoleAdmin}
	for i := 0; i < FigureShortMax+3; i++ {
		if _, err := uc.Make(context.Background(), admin, FigureInput{Photo: pngHead}); err != nil {
			t.Fatal(i, err)
		}
	}
	if len(q.calls) != 0 {
		t.Fatal("管理者を数えた")
	}
}
