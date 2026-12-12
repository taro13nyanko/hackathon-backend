package usecase

import (
	"errors"
	"testing"

	"hackathon-backend/model"
)

type fakeSent struct {
	got   string
	limit int
	list  []model.SentPitch
	err   error
}

func (f *fakeSent) ListSentPitches(userId string, limit int) ([]model.SentPitch, error) {
	f.got, f.limit = userId, limit
	return f.list, f.err
}

func TestMyPitches(t *testing.T) {
	me := model.Member{Id: "m1", DisplayName: "太田"}
	if res, err := (&FeedUsecase{}).MyPitches(me); err != nil || res.Pitches == nil || len(res.Pitches) != 0 {
		t.Fatal("Sent が nil なら []", res, err)
	}
	f := &fakeSent{list: []model.SentPitch{{Pitch: model.Pitch{Id: "pt1"}, To: model.Seller{Id: "m2"}}}}
	res, err := (&FeedUsecase{Sent: f}).MyPitches(me)
	if err != nil || f.got != "m1" || f.limit != SentPitchMax || len(res.Pitches) != 1 {
		t.Fatal(res, err, f.got, f.limit)
	}
	if a := res.Pitches[0].Pitch.Author; a.Id != "m1" || a.DisplayName != "太田" {
		t.Fatalf("営業した人は本人: %+v", a)
	}
	f.err = errors.New("db")
	if _, err := (&FeedUsecase{Sent: f}).MyPitches(me); err == nil {
		t.Fatal("DB の失敗はそのまま返す")
	}
}
