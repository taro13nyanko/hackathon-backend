package usecase

import "hackathon-backend/model"

// SentPitchMax は「自分の営業」に出す件数の上限。
const SentPitchMax = 100

// SentPitchStore は自分が送った営業の一覧（dao.FeedDao）。
type SentPitchStore interface {
	ListSentPitches(userId string, limit int) ([]model.SentPitch, error)
}

// MyPitches は自分が送った営業（本人・AI 営業担当・Muse の全部、新しい順）。
// Sent が nil なら空（テスト用）。
func (uc *FeedUsecase) MyPitches(me model.Member) (model.SentPitchesRes, error) {
	res := model.SentPitchesRes{Pitches: []model.SentPitch{}}
	if uc.Sent == nil {
		return res, nil
	}
	list, err := uc.Sent.ListSentPitches(me.Id, SentPitchMax)
	if err != nil {
		return res, err
	}
	for i := range list {
		list[i].Pitch.Author = model.Seller{Id: me.Id, DisplayName: me.DisplayName}
	}
	res.Pitches = list
	return res, nil
}
