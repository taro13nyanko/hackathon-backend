package usecase

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"hackathon-backend/model"
)

// fakeTextMod は文に bad が含まれていれば block を返す（err があればそれを返す）。
type fakeTextMod struct {
	bad    string
	err    error
	reason string
	calls  []string
}

func (f *fakeTextMod) ModerateText(_ context.Context, kind, text string) (TextModeration, error) {
	f.calls = append(f.calls, kind+"|"+text)
	if f.err != nil {
		return TextModeration{}, f.err
	}
	if f.bad != "" && strings.Contains(text, f.bad) {
		return TextModeration{Verdict: VerdictBlock, Categories: []string{"drug"}, Reason: f.reason}, nil
	}
	return TextModeration{Verdict: VerdictOK, Categories: []string{}}, nil
}

func TestParseTextModeration(t *testing.T) {
	r, err := ParseTextModeration("```json\n{\"verdict\":\"block\",\"categories\":[\"drug\",\"drug\",\"nope\",\" scam \"],\"reason\":\"" + strings.Repeat("あ", 200) + "\"}\n```")
	if err != nil || r.Verdict != VerdictBlock || len(r.Categories) != 2 || r.Categories[0] != "drug" || r.Categories[1] != "scam" {
		t.Fatalf("block: %+v %v", r, err)
	}
	if n := len([]rune(r.Reason)); n != ModerationReasonMax {
		t.Fatalf("理由は %d 文字で切る: %d", ModerationReasonMax, n)
	}
	// 自動で消すので、知らない判定・review は消さない
	for _, v := range []string{"review", "maybe", ""} {
		r, err := ParseTextModeration(`{"verdict":"` + v + `","categories":[],"reason":""}`)
		if err != nil || r.Verdict != VerdictOK {
			t.Errorf("verdict=%q は ok にする: %+v %v", v, r, err)
		}
	}
	if _, err := ParseTextModeration("not json"); !errors.Is(err, ErrAIOutput) {
		t.Fatalf("読めない出力: %v", err)
	}
}

// 不適切な文の投稿・営業は保存しない（画面からも Muse からも）。普通の文はそのまま通る。
func TestTextModerationBlocksPostsAndPitches(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, store, _ := newFeedUC(&now)
	mod := &fakeTextMod{bad: "大麻", reason: "薬物の売り買いはできません"}
	uc.TextMod = mod

	for _, via := range []string{model.ViaHuman, model.ViaMuse} {
		_, err := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "大麻を探しています"}, via)
		var pe *ProhibitedError
		if !errors.As(err, &pe) || pe.Reason != "薬物の売り買いはできません" || len(pe.Categories) != 1 {
			t.Fatalf("%s の不適切な投稿: %v", via, err)
		}
	}
	// 場所・タグに書いても止める
	if _, err := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "ライトを探しています", Tags: []string{"大麻"}}, model.ViaHuman); err == nil {
		t.Fatal("タグに不適切な語があっても止める")
	}
	if len(store.posts) != 0 {
		t.Fatalf("止めた投稿は保存しない: %d 件", len(store.posts))
	}

	want, err := uc.CreatePost(feedU2, model.FeedPostReq{Kind: model.FeedWant, Body: "ライトを探しています", Place: "駒場"}, model.ViaHuman)
	if err != nil {
		t.Fatalf("普通の投稿: %v", err)
	}
	if last := mod.calls[len(mod.calls)-1]; last != "欲しいもの|ライトを探しています\n駒場" {
		t.Fatalf("本文と場所を見せる: %q", last)
	}

	_, err = uc.CreatePitch(feedMe, want.Id, model.PitchReq{ItemId: "lamp", Body: "大麻もあります"}, model.ViaMuse)
	var pe *ProhibitedError
	if !errors.As(err, &pe) {
		t.Fatalf("不適切な営業: %v", err)
	}
	if len(store.pitches) != 0 {
		t.Fatalf("止めた営業は保存しない: %d 件", len(store.pitches))
	}
	if _, err := uc.CreatePitch(feedMe, want.Id, model.PitchReq{ItemId: "lamp", Body: "このライトはどうですか"}, model.ViaHuman); err != nil {
		t.Fatalf("普通の営業: %v", err)
	}
	if last := mod.calls[len(mod.calls)-1]; !strings.HasPrefix(last, "営業|") {
		t.Fatalf("営業として確認する: %q", last)
	}
}

// 確認に失敗したとき（Gemini の不調・時間切れ）は投稿を止めない。理由が空なら決まった理由を返す。
func TestTextModerationFailsOpen(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, store, _ := newFeedUC(&now)
	uc.TextMod = &fakeTextMod{err: errors.New("gemini down")}
	if _, err := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "ライトを探しています"}, model.ViaHuman); err != nil {
		t.Fatalf("確認できないときは通す: %v", err)
	}
	if len(store.posts) != 1 {
		t.Fatalf("保存される: %d", len(store.posts))
	}

	uc.TextMod = &fakeTextMod{bad: "x"}
	_, err := uc.CreatePost(feedMe, model.FeedPostReq{Kind: model.FeedWant, Body: "x"}, model.ViaHuman)
	var pe *ProhibitedError
	if !errors.As(err, &pe) || pe.Reason != TextBlockedReason {
		t.Fatalf("理由が空なら決まった理由: %v", err)
	}
}
