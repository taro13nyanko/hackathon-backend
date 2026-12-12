package usecase

import (
	"errors"
	"testing"

	"hackathon-backend/model"
)

// fakePriceStore は fakeItemStore の商品の値段を、DB と同じ条件（出品者・出品中・今より安い）で変える。
type fakePriceStore struct{ items *fakeItemStore }

func (f fakePriceStore) LowerPrice(id, sellerId string, price int) (bool, error) {
	for i, it := range f.items.items {
		if it.Id == id && it.Seller != nil && it.Seller.Id == sellerId && it.Status == model.ItemOnSale && it.Price > price {
			f.items.items[i].Price = price
			return true, nil
		}
	}
	return false, nil
}

func TestLowerPrice(t *testing.T) {
	store := feedItems() // lamp: me 1500 出品中、monitor: u2、sold: me 売り切れ、hidden: me 非公開
	uc := &ItemUsecase{Store: store, Prices: fakePriceStore{store}}
	me := model.Member{Id: "me", DisplayName: "太田"}

	it, err := uc.LowerPrice(me, "lamp", 1200)
	if err != nil || it.Price != 1200 {
		t.Fatalf("値下げ: %+v %v", it, err)
	}
	cases := []struct {
		name  string
		id    string
		price int
		want  error
	}{
		{"同じ値段", "lamp", 1200, model.ErrNotLower},
		{"値上げ", "lamp", 2000, model.ErrNotLower},
		{"最低価格より下", "lamp", ItemPriceMin - 1, ErrInvalidInput},
		{"他人の商品", "monitor", 500, model.ErrForbidden},
		{"売れた商品", "sold", 500, model.ErrAlreadySold},
		{"非公開の商品", "hidden", 500, model.ErrNotFound},
		{"無い商品", "nope", 500, model.ErrNotFound},
	}
	for _, c := range cases {
		if _, err := uc.LowerPrice(me, c.id, c.price); !errors.Is(err, c.want) {
			t.Errorf("%s: %v（%v のはず）", c.name, err, c.want)
		}
	}
	if store.items[0].Price != 1200 {
		t.Fatalf("断ったときは値段を変えない: %d", store.items[0].Price)
	}
	if _, err := uc.LowerPrice(me, "lamp", ItemPriceMin); err != nil {
		t.Fatalf("最低価格ちょうどは下げられる: %v", err)
	}

	// 読んだ後に売れた（DB の UPDATE が 0 行）→ already_sold
	race := &ItemUsecase{Store: store, Prices: soldMeanwhile{store}}
	store.items[0].Price = 1500
	if _, err := race.LowerPrice(me, "lamp", 1000); !errors.Is(err, model.ErrAlreadySold) {
		t.Fatalf("同時に売れた: %v", err)
	}
	if _, err := (&ItemUsecase{Store: store}).LowerPrice(me, "lamp", 900); !errors.Is(err, ErrPriceUnavailable) {
		t.Fatalf("つながっていない: %v", err)
	}
}

// soldMeanwhile は UPDATE の直前に売れた形（商品を売り切れにして 0 行を返す）。
type soldMeanwhile struct{ items *fakeItemStore }

func (s soldMeanwhile) LowerPrice(id, _ string, _ int) (bool, error) {
	for i := range s.items.items {
		if s.items.items[i].Id == id {
			s.items.items[i].Status = model.ItemSold
		}
	}
	return false, nil
}
