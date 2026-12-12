package usecase

import (
	"errors"

	"hackathon-backend/model"
)

// 自分の出品の値下げ（PUT /items/{id}/price）。
//   - 出品者本人だけ（ほかの人は 403）。出品中の商品だけ（売れていれば 409 already_sold、非公開は 404）
//   - 下げるだけ。今の値段以上は 409 not_lower。値段は出品と同じ範囲（ItemPriceMin〜）
//   - DB の UPDATE も「出品者・出品中・今より安い」を条件にするので、購入と同時でも売れた後の値段は変わらない

// ItemPriceStore は値下げで DB に求める操作（本物は dao.ItemDao）。
type ItemPriceStore interface {
	// LowerPrice は id の商品を price に下げる（出品者が sellerId・出品中・今より安いときだけ）。変えたら true。
	LowerPrice(id, sellerId string, price int) (bool, error)
}

// ErrPriceUnavailable は値下げの仕組みがつながっていないとき。
var ErrPriceUnavailable = errors.New("price store not configured")

// LowerPrice は me の出品 id の値段を price に下げ、下げた後の商品を返す。
func (uc *ItemUsecase) LowerPrice(me model.Member, id string, price int) (model.Item, error) {
	if uc.Prices == nil {
		return model.Item{}, ErrPriceUnavailable
	}
	if me.Id == "" || price < ItemPriceMin || price > ItemPriceMax {
		return model.Item{}, ErrInvalidInput
	}
	it, err := findActive(uc.Store, id, me.Id)
	if err != nil {
		return model.Item{}, err
	}
	if it.Seller == nil || it.Seller.Id != me.Id {
		return model.Item{}, model.ErrForbidden
	}
	if it.Status != model.ItemOnSale {
		return model.Item{}, model.ErrAlreadySold
	}
	if price >= it.Price {
		return model.Item{}, model.ErrNotLower
	}
	ok, err := uc.Prices.LowerPrice(id, me.Id, price)
	if err != nil {
		return model.Item{}, err
	}
	if !ok {
		// 読んだ後に売れた・ほかで下げられた。今の状態で理由を返す
		now, err := uc.Store.FindById(id, me.Id)
		if err != nil {
			return model.Item{}, err
		}
		if now.Status != model.ItemOnSale {
			return model.Item{}, model.ErrAlreadySold
		}
		return model.Item{}, model.ErrNotLower
	}
	return uc.Get(&me, id)
}
