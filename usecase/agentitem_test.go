package usecase

import (
	"context"
	"errors"
	"testing"
	"time"

	"hackathon-backend/model"
)

type fakeCreator struct {
	got []model.ItemCreateReq
	err error
}

func (f *fakeCreator) Create(_ context.Context, seller model.Member, req model.ItemCreateReq) (model.ItemCreateRes, error) {
	if f.err != nil {
		return model.ItemCreateRes{}, f.err
	}
	f.got = append(f.got, req)
	return model.ItemCreateRes{Id: "new-" + seller.Id, ModerationStatus: model.ModerationOK}, nil
}

// Muse の出品は allow_post に従い、回数を数え、画面と同じ Create を通す。
func TestAgentCreateItem(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	uc, _, q := newFeedUC(&now)
	c := &fakeCreator{}
	uc.Creator = c
	req := model.ItemCreateReq{Title: "デスクライト", Description: "LED", Price: 1000}

	res, err := uc.AgentCreateItem(context.Background(), feedMe, req)
	if err != nil || res.Id != "new-me" || len(c.got) != 1 || c.got[0] != req {
		t.Fatalf("出品: %+v %v %+v", res, err, c.got)
	}
	if n := len(q.calls["me/"+AgentItemKind]); n != 1 {
		t.Fatalf("回数を数える: %d", n)
	}

	// 出品のチェックで止まったら、そのままのエラーを返す
	c.err = &ProhibitedError{Reason: "x"}
	var pe *ProhibitedError
	if _, err := uc.AgentCreateItem(context.Background(), feedMe, req); !errors.As(err, &pe) {
		t.Fatalf("禁止物: %v", err)
	}
	c.err = nil

	// 投稿を許していなければ 403、出品は作らない
	s := model.DefaultAgentSettings()
	s.AllowPost = false
	if err := uc.Link.SaveAgentSettings("me", s); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.AgentCreateItem(context.Background(), feedMe, req); !errors.Is(err, model.ErrAgentNotAllowed) {
		t.Fatalf("許可なし: %v", err)
	}
	if len(c.got) != 1 {
		t.Fatalf("許可なしでは作らない: %d", len(c.got))
	}

	uc.Creator = nil
	if _, err := uc.AgentCreateItem(context.Background(), feedMe, req); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("つながっていない: %v", err)
	}
}
