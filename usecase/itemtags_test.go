package usecase

import (
	"context"
	"errors"
	"testing"
	"time"

	"hackathon-backend/gemini"
	"hackathon-backend/model"
)

func TestTagVocab(t *testing.T) {
	if len(MercariCategoryPaths) == 0 || len(ItemTagVocab) == 0 {
		t.Fatal("カテゴリ一覧が空")
	}
	for v := range ItemTagVocab {
		if v == "" || v == "すべて" || len([]rune(v)) > 40 {
			t.Fatalf("おかしな名前: %q", v)
		}
	}
}

func TestParseItemTags(t *testing.T) {
	got, err := ParseItemTags("```json\n{\"tags\":[\"本・雑誌・漫画\",\"#本\",\"本\",\"存在しないタグ\",\"その他\"]}\n```")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "本・雑誌・漫画" || got[1] != "本" {
		t.Fatalf("一覧にある物だけ・重複なし・# は外す: %v", got)
	}
	if _, err := ParseItemTags("not json"); !errors.Is(err, ErrAIOutput) {
		t.Fatalf("読めなければ ErrAIOutput: %v", err)
	}
	many := []string{}
	for v := range ItemTagVocab {
		many = append(many, v)
	}
	if n := len(CleanItemTags(many)); n > ItemTagMax {
		t.Fatalf("最大 %d 個: %d", ItemTagMax, n)
	}
}

type fakeTagger struct {
	tags  []string
	err   error
	delay time.Duration
}

func (f fakeTagger) Tags(ctx context.Context, title, desc string) ([]string, error) {
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return f.tags, f.err
}

type fakeTagGen struct{ out string }

func (f fakeTagGen) GenerateFromImages(ctx context.Context, system, prompt string, images []gemini.Image) (string, error) {
	return f.out, nil
}

func TestGeminiTagger(t *testing.T) {
	tg := &GeminiTagger{Gen: fakeTagGen{out: `{"tags":["本","ゲーム機"]}`}}
	got, err := tg.Tags(context.Background(), "プログラミング入門", "")
	if err != nil || len(got) != 1 || got[0] != "本" {
		t.Fatalf("%v %v", got, err)
	}
}

func TestTagItemNeverBlocks(t *testing.T) {
	uc := &ItemUsecase{}
	if got := uc.tagItem(context.Background(), "a", "b"); len(got) != 0 {
		t.Fatalf("Tagger が無ければ空: %v", got)
	}
	uc.Tagger = fakeTagger{err: errors.New("down")}
	if got := uc.tagItem(context.Background(), "a", "b"); len(got) != 0 {
		t.Fatalf("失敗なら空: %v", got)
	}
	uc.Tagger = fakeTagger{tags: []string{"本", "ウソ"}}
	if got := uc.tagItem(context.Background(), "a", "b"); len(got) != 1 || got[0] != "本" {
		t.Fatalf("一覧の物だけ: %v", got)
	}
	_ = model.Item{}
}
