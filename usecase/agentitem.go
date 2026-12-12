package usecase

import (
	"context"
	"time"

	"hackathon-backend/model"
)

// Muse（エージェント）からの出品（POST /agent/items）。
//   - 本人が Muse に「投稿」を許していること（allow_post。出品も投稿の一つとして同じスイッチに従う）
//   - 回数はエージェントの回数として DB で数える（AgentItemWindows）
//   - 中身は画面からの出品（POST /items）と同じ ItemUsecase.Create を通す：AI の出品チェック（禁止物は 422）・タグ・写真
//   - 成功したら行動ログに1行

// AgentItemKind はエージェントの出品の回数を数える種類。
const AgentItemKind = "agent_item"

// AgentItemWindows はエージェントの出品の上限（10分5回・1日20回）。
var AgentItemWindows = []CallWindow{
	{Max: 5, Window: 10 * time.Minute},
	{Max: 20, Window: 24 * time.Hour},
}

// ItemCreator は出品を作るもの（本物は ItemUsecase）。
type ItemCreator interface {
	Create(ctx context.Context, seller model.Member, req model.ItemCreateReq) (model.ItemCreateRes, error)
}

// AgentCreateItem は Muse が me の代わりに出品する。
func (uc *FeedUsecase) AgentCreateItem(ctx context.Context, me model.Member, req model.ItemCreateReq) (model.ItemCreateRes, error) {
	if uc.Creator == nil {
		return model.ItemCreateRes{}, ErrInvalidInput
	}
	if err := uc.allowAgent(me, model.ViaMuse, func(s model.AgentSettings) bool { return s.AllowPost }); err != nil {
		return model.ItemCreateRes{}, err
	}
	if err := uc.take(me, model.ViaMuse, AgentItemKind, AgentItemWindows); err != nil {
		return model.ItemCreateRes{}, err
	}
	res, err := uc.Creator.Create(ctx, me, req)
	if err != nil {
		return model.ItemCreateRes{}, err
	}
	writeAgentLog(uc.Link, me.Id, model.AgentActionPost, "「"+cutRunes(req.Title, 40)+" "+yen(req.Price)+"」を出品", res.Id, uc.now())
	return res, nil
}
