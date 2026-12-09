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
//   - 取り除いた後にもタグの書き始め（"<" の直後が英字・/・!・?）が残るなら受け付けない（ok=false → 400）
// 「3 < 5」「<3」「1<2」のような、タグでない "<" はそのまま残す（"<" の直後が英字なら、閉じていないタグとみなして受け付けない）。

var (
	htmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	htmlTag     = regexp.MustCompile(`</?[A-Za-z][^<>]*>`)
	htmlOpen    = regexp.MustCompile(`<[A-Za-z/!?]`)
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
