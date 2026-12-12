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

type pickGen struct {
	out    string
	err    error
	called int
}

func (g *pickGen) GenerateFromImages(ctx context.Context, system, prompt string, images []gemini.Image) (string, error) {
	g.called++
	return g.out, g.err
}

func TestPitchArrivesAsMessage(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, _, _ := newFeedUC(&now)
	dms := &fakeDMStore{}
	uc.DMs = dms
	want, _ := uc.CreatePost(feedU2, model.FeedPostReq{Kind: model.FeedWant, Body: "机のライトがほしい", Place: "駒場"}, model.ViaHuman)
	pt, err := uc.CreatePitch(feedMe, want.Id, model.PitchReq{ItemId: "lamp", Body: "このライトはどうですか", Place: "駒場"}, model.ViaMuse)
	if err != nil {
		t.Fatal(err)
	}
	if len(dms.msgs) != 1 {
		t.Fatalf("営業は1通のメッセージで届く: %+v", dms.msgs)
	}
	m := dms.msgs[0]
	if m.SenderId != "me" || !strings.HasPrefix(m.Body, "【Muse からの営業】") || !strings.Contains(m.Body, pt.Body) || !strings.Contains(m.Body, "デスクライト") || !strings.Contains(m.Body, "受け渡し：駒場") {
		t.Fatalf("営業の中身: %+v", m)
	}
}

func TestMusePitchOverBudgetRejected(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, store, _ := newFeedUC(&now)
	// ライトは 1,500 円。予算 1,000 円（既定の超過の幅でも 1,500 は超える）
	want, _ := uc.CreatePost(feedU2, model.FeedPostReq{Kind: model.FeedWant, Body: "ライト", Budget: 1000}, model.ViaHuman)
	if _, err := uc.CreatePitch(feedMe, want.Id, model.PitchReq{ItemId: "lamp", Body: "どうですか"}, model.ViaMuse); !errors.Is(err, model.ErrOverBudget) {
		t.Fatalf("Muse の予算超えの営業は止める: %v", err)
	}
	if len(store.pitches) != 0 {
		t.Fatal("止めた営業は保存しない")
	}
	if _, err := uc.CreatePitch(feedMe, want.Id, model.PitchReq{ItemId: "lamp", Body: "どうですか"}, model.ViaHuman); !errors.Is(err, model.ErrOverBudget) {
		t.Fatalf("画面から人が送る営業も予算で止める: %v", err)
	}
	ok, _ := uc.CreatePost(feedU2, model.FeedPostReq{Kind: model.FeedWant, Body: "ライト2", Budget: 2000}, model.ViaHuman)
	if _, err := uc.CreatePitch(feedMe, ok.Id, model.PitchReq{ItemId: "lamp", Body: "どうですか"}, model.ViaMuse); err != nil {
		t.Fatalf("予算内は通す: %v", err)
	}
}

func TestPitchPicks(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, store, _ := newFeedUC(&now)
	uc.DMs = &fakeDMStore{}
	want, _ := uc.CreatePost(feedU2, model.FeedPostReq{Kind: model.FeedWant, Body: "モニターがほしい", Budget: 9000}, model.ViaHuman)
	a := model.NewPitch(want.Id, "短い", model.Seller{Id: "u3"}, model.ItemCard{Id: "monitor2", Title: "モニター2", Price: 8000}, model.ViaHuman, now)
	b := model.NewPitch(want.Id, "27インチで傷なし、駒場で今週渡せます", model.Seller{Id: "me"}, model.ItemCard{Id: "lamp", Title: "デスクライト", Price: 9500}, model.ViaAI, now)
	over := model.NewPitch(want.Id, "高いけどどうですか", model.Seller{Id: "u9"}, model.ItemCard{Id: "x", Title: "高いモニター", Price: 50000}, model.ViaHuman, now)
	store.pitches = append(store.pitches, a, b, over)

	// Gemini なし → 規則：予算内の a が先
	res, err := uc.PitchPicks(context.Background(), feedU2)
	if err != nil || res.ByAI || len(res.Picks) != 2 /* 予算を大きく超える営業は出さない */ || res.Picks[0].Pitch.Id != a.Id || res.Picks[0].ConversationId == "" || res.Picks[0].Want == "" {
		t.Fatalf("規則で並べる: %+v %v", res, err)
	}

	// Gemini あり：一覧に無い ID・重複は捨てる
	pitchPicks.Delete(feedU2.Id)
	g := &pickGen{out: `{"picks":[{"pitch_id":"NOPE","reason":"x"},{"pitch_id":"` + b.Id + `","reason":"説明が具体的"},{"pitch_id":"` + b.Id + `","reason":"重複"}]}`}
	uc.PickGen = g
	res, err = uc.PitchPicks(context.Background(), feedU2)
	if err != nil || !res.ByAI || len(res.Picks) != 1 || res.Picks[0].Pitch.Id != b.Id || res.Picks[0].Reason != "説明が具体的" {
		t.Fatalf("AI が選ぶ: %+v %v", res, err)
	}
	// 同じ営業の一覧なら、しばらくは Gemini を呼び直さない
	if _, err := uc.PitchPicks(context.Background(), feedU2); err != nil || g.called != 1 {
		t.Fatalf("キャッシュ: called=%d %v", g.called, err)
	}
	// Gemini の失敗 → 規則にもどす
	pitchPicks.Delete(feedU2.Id)
	uc.PickGen = &pickGen{err: errors.New("down")}
	if res, err := uc.PitchPicks(context.Background(), feedU2); err != nil || res.ByAI || len(res.Picks) == 0 {
		t.Fatalf("失敗は規則で: %+v %v", res, err)
	}
	// 欲しいものを投稿していない人は空（null ではない）
	if res, err := uc.PitchPicks(context.Background(), feedU3); err != nil || res.Picks == nil || len(res.Picks) != 0 {
		t.Fatalf("空: %+v %v", res, err)
	}
}
