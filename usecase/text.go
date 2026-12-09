package usecase

import (
	"regexp"
	"strings"
)

// 利用者が書く文（商品名・説明・メッセージ・表示名・模型の名前）に、動く HTML を入れさせない。
//
// 画面（React）は文字として表示するので、そのままでもスクリプトは動かない。
// それでも、ほかの所（メール・管理画面・AI への入力）にそのまま流れたときの備えとして、サーバーでも止める。
// 中古品の「<A>ランク」「Tシャツ<S>」「<iPhone 12>」「A<B なら」のような書き方は、ふつうの文字としてそのまま残す。
//   - 取り除く: 属性付きのタグ（<img src=x onerror=…>・<a href=…>・<x onclick=…>）、
//     危ない要素のタグ（<script>・</script>・<iframe>・<svg/onload=…> など。dangerousElements）、<!-- … -->
//   - 受け付けない（ok=false → 400）: 取り除いた後にも、危ない要素の書き始め（<script・<iframe src=x の閉じていない形）が残るとき

// dangerousElements は、属性が無くても取り除く要素（スクリプトを動かせる・ページの形を変える・外から読み込むもの）。
const dangerousElements = `script|style|iframe|frame|frameset|object|embed|applet|svg|math|img|image|video|audio|source|track|picture|link|meta|base|form|input|button|textarea|select|option|template|noscript|xmp|plaintext|marquee|details|dialog|body|html|head|title|isindex|keygen|portal|use`

var (
	htmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	// 属性付きのタグ（要素名の後に空白か / が来て、= を含む）
	attrTag = regexp.MustCompile(`</?[A-Za-z][\w:-]*[\s/][^<>]*=[^<>]*>`)
	// 危ない要素のタグ（属性の有無にかかわらず）
	dangerTag = regexp.MustCompile(`(?i)</?(?:` + dangerousElements + `)(?:[\s/][^<>]*)?>`)
	// 閉じていない、危ない要素の書き始め
	dangerOpen = regexp.MustCompile(`(?i)</?(?:` + dangerousElements + `)(?:[\s/>]|$)`)
)

// StripTags は s から動く HTML のタグを取り除き、前後の空白を落として返す。
// 危ない要素の書き始め（閉じていない <script など）が残るなら ok=false。
func StripTags(s string) (string, bool) {
	s = htmlComment.ReplaceAllString(s, "")
	for i := 0; i < 3; i++ { // "<scr<script>ipt>" のような入れ子も取り切る
		t := dangerTag.ReplaceAllString(attrTag.ReplaceAllString(s, ""), "")
		if t == s {
			break
		}
		s = t
	}
	s = strings.TrimSpace(s)
	if dangerOpen.MatchString(s) {
		return "", false
	}
	return s, true
}

// stripOrEmpty は StripTags の結果（閉じていないタグが残るなら空文字）。模型の名前・説明のように、空でも困らない所に使う。
func stripOrEmpty(s string) string {
	out, ok := StripTags(s)
	if !ok {
		return ""
	}
	return out
}
