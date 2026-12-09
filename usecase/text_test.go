package usecase

import (
	"context"
	"errors"
	"testing"

	"hackathon-backend/model"
)

func TestStripTags(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"<script>alert(1)</script>", "alert(1)", true},
		{"<SCRIPT>x</SCRIPT>", "x", true},
		{`<img src=x onerror="alert(1)">シェルフ`, "シェルフ", true},
		{"<scr<script>ipt>alert(1)</script>", "alert(1)", true},
		{"<!-- メモ -->本", "本", true},
		{"<svg/onload=alert(1)>", "", true},
		{"<iframe src=//evil>", "", true},
		{`<a href="javascript:alert(1)">受け渡し</a>`, "受け渡し</a>", true},
		{"<x onclick=alert(1)>本", "本", true},
		{"<b onmouseover=alert(1)>太字</b>", "太字</b>", true},
		// ふつうの書き方はそのまま
		{"状態ランク<A>美品", "状態ランク<A>美品", true},
		{"Tシャツ<S> と <M> と <XL>", "Tシャツ<S> と <M> と <XL>", true},
		{"【美品】<iPhone 12>", "【美品】<iPhone 12>", true},
		{"<i>Pad用 <b>ケース</b>", "<i>Pad用 <b>ケース</b>", true},
		{"<s>旧価格</s> 1000円", "<s>旧価格</s> 1000円", true},
		{"比較 A<B なら", "比較 A<B なら", true},
		{"<!>注意 <?> </x", "<!>注意 <?> </x", true},
		{"3 < 5 と <3 と 1<2", "3 < 5 と <3 と 1<2", true},
		{"矢印 -> と <- と >_<", "矢印 -> と <- と >_<", true},
		{"  ふつうの文  ", "ふつうの文", true},
		// 閉じていない危ない書き始めは受け付けない
		{"<script", "", false},
		{"本 <img src=x", "", false},
		{"<iframe", "", false},
	}
	for _, c := range cases {
		got, ok := StripTags(c.in)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("%q → %q %v（want %q %v）", c.in, got, ok, c.want, c.ok)
		}
	}
}

// <script> の商品名は、タグを取り除いて保存する。タグだけの商品名や閉じていないタグは 400。
func TestCreateItemStripsHTML(t *testing.T) {
	store := &fakeItemStore{}
	uc := &ItemUsecase{Store: store}
	seller := model.Member{Id: "S1"}
	_, err := uc.Create(context.Background(), seller, model.ItemCreateReq{Title: "<script>alert(1)</script>本", Description: "<b>美品</b>", Price: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if len(store.items) != 1 {
		t.Fatalf("保存されていない: %d", len(store.items))
	}
	if got := store.items[0].Title; got != "alert(1)本" {
		t.Fatalf("保存された商品名: %q", got)
	}
	if got := store.items[0].Description; got != "<b>美品</b>" { // 属性の無い b はふつうの文字として残す
		t.Fatalf("保存された説明: %q", got)
	}
	for _, title := range []string{"<script></script>", "<script", "本<img src=x"} { // 空になる・閉じていない
		if _, err := uc.Create(context.Background(), seller, model.ItemCreateReq{Title: title, Price: 1000}); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%q は ErrInvalidInput: %v", title, err)
		}
	}
}

func TestSendMessageStripsHTML(t *testing.T) {
	if got, ok := StripTags("<a href=javascript:alert(1)>受け渡し</a>は駒場で"); !ok || got != "受け渡し</a>は駒場で" {
		t.Fatalf("%q %v", got, ok)
	}
	uc := &DMUsecase{}
	if _, err := uc.Send(model.Member{Id: "M1"}, "C1", model.MessageCreateReq{Body: "<script>"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("タグだけのメッセージは ErrInvalidInput: %v", err)
	}
	if _, err := uc.Send(model.Member{Id: "M1"}, "C1", model.MessageCreateReq{Body: "<img src=x"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("閉じていないタグは ErrInvalidInput: %v", err)
	}
}

func TestParseFigureStripsHTML(t *testing.T) {
	f, err := ParseFigure(`{"name":"<script>ねこ</script>","caption":"<img src=x","parts":[{"shape":"sphere","size":[1],"pos":[0,1,0]}]}`)
	if err != nil || f.Name != "ねこ" || f.Caption != "" {
		t.Fatalf("%q %q %v", f.Name, f.Caption, err)
	}
}
