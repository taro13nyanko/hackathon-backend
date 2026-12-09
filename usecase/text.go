package usecase

import (
	"regexp"
	"strings"
)

// 利用者が書く文（商品名・説明・メッセージ）に HTML を入れさせない。
//
// 画面（React）は文字として表示するので、そのままでもスクリプトは動かない。
// それでも、ほかの所（メール・管理画面・AI への入力）にそのまま流れたときの備えとして、サーバーでも止める。
//   - 完全なタグ（<script>・</b>・<img src=x onerror=…>・<!-- … -->）は取り除く
//   - 取り除いた後にもタグの書き始め（<script・<img src=x・<!・<?・</x）が残るなら受け付けない（ok=false → 400）
// 「3 < 5」「<3」「<iPhone 12>」「Tシャツ<M>」のような、HTML の要素名で始まらない "<" はそのまま残す。

// htmlElements は HTML の要素名（これで始まる <…> をタグとみなす）。
// 「<iPhone 12>」「<Mサイズ>」「a<b」のような、要素名でない山かっこは文字のまま残す。
const htmlElements = `a|abbr|applet|area|audio|b|base|bdo|blockquote|body|br|button|canvas|center|code|del|details|dialog|div|em|embed|font|form|frame|frameset|h[1-6]|head|hr|html|i|iframe|img|image|input|ins|keygen|label|li|link|map|marquee|math|meta|meter|noscript|object|ol|option|p|param|picture|plaintext|pre|q|script|section|select|slot|small|source|span|strong|style|sub|summary|sup|svg|table|tbody|td|template|textarea|tfoot|th|thead|title|tr|track|u|ul|use|var|video|xmp`

var (
	htmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	// <script>・</b>・<img src=x onerror=…>・<svg/onload=…>（要素名の後は空白・/・> のどれか）
	htmlTag = regexp.MustCompile(`(?i)</?(?:` + htmlElements + `)(?:[\s/][^<>]*)?>`)
	// 閉じていないタグ（<script・<img src=x）と、<! <? </ の書き始め
	htmlOpen = regexp.MustCompile(`(?i)<(?:/?(?:` + htmlElements + `)(?:[\s/>]|$)|[!?]|/[A-Za-z])`)
)

// StripTags は s から HTML のタグを取り除き、前後の空白を落として返す。
// タグの書き始めが残る（閉じていないタグなど）なら ok=false。
func StripTags(s string) (string, bool) {
	s = htmlComment.ReplaceAllString(s, "")
	for i := 0; i < 3 && htmlTag.MatchString(s); i++ { // "<scr<b>ipt>" のような入れ子も取り切る
		s = htmlTag.ReplaceAllString(s, "")
	}
	s = strings.TrimSpace(s)
	if htmlOpen.MatchString(s) {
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
