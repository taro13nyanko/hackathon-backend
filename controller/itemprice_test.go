package controller

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"hackathon-backend/model"
)

// LowerPrice は memItemStore の値段を DB と同じ条件で変える。
func (m *memItemStore) LowerPrice(id, sellerId string, price int) (bool, error) {
	for i, it := range m.items {
		if it.Id == id && it.Seller != nil && it.Seller.Id == sellerId && it.Status == model.ItemOnSale && it.Price > price {
			m.items[i].Price = price
			return true, nil
		}
	}
	return false, nil
}

func TestLowerPriceAPI(t *testing.T) {
	h, _, _ := newAppHandler(nil, nil)
	doAuth(h, http.MethodPost, "/me", `{"display_name":"ota"}`, "tok-uid-1")
	doAuth(h, http.MethodPost, "/me", `{"display_name":"sato"}`, "tok-uid-2")
	rec := doAuth(h, http.MethodPost, "/items", `{"title":"教科書","description":"線形代数","price":1200}`, "tok-uid-1")
	var created model.ItemCreateRes
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	path := "/items/" + created.Id + "/price"

	if rec := do(h, http.MethodPut, path, `{"price":900}`, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("未ログイン: %d", rec.Code)
	}
	if rec := doAuth(h, http.MethodPut, path, `{"price":900}`, "tok-uid-2"); rec.Code != http.StatusForbidden {
		t.Fatalf("他人: %d %s", rec.Code, rec.Body)
	}
	if rec := doAuth(h, http.MethodPut, path, `{"price":1500}`, "tok-uid-1"); rec.Code != http.StatusConflict || !containsCode(rec.Body.String(), "not_lower") {
		t.Fatalf("値上げ: %d %s", rec.Code, rec.Body)
	}
	if rec := doAuth(h, http.MethodPut, path, `{"price":"x"}`, "tok-uid-1"); rec.Code != http.StatusBadRequest {
		t.Fatalf("壊れた本文: %d", rec.Code)
	}
	rec = doAuth(h, http.MethodPut, path, `{"price":900}`, "tok-uid-1")
	var it model.Item
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &it) != nil || it.Price != 900 {
		t.Fatalf("値下げ: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, http.MethodGet, "/items/"+created.Id, "", ""); !containsCode(rec.Body.String(), `"price":900`) {
		t.Fatalf("詳細に新しい値段: %s", rec.Body)
	}
}

func containsCode(body, s string) bool { return strings.Contains(body, s) }
