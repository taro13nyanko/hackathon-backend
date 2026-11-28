// Package model はアプリケーション固有のモデルを置くパッケージ。
// DB や HTTP などの技術的な要素には依存しない。
package model

import (
	"errors"
	"strings"
)

// ユーザーの入力値チェックに関するエラー
var (
	ErrNameEmpty    = errors.New("name is empty")
	ErrNameTooLong  = errors.New("name is too long (max 50 characters)")
	ErrAgeOutOfRange = errors.New("age is out of range (0-150)")
)

const (
	// NameMaxLength は名前の最大文字数
	NameMaxLength = 50
	// AgeMin / AgeMax は年齢の許容範囲
	AgeMin = 0
	AgeMax = 150
)

// User はユーザーを表すモデル。users テーブルと対応する。
type User struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Age  int    `json:"age"`
}

// NewUser はバリデーション済みの User を生成する。
// ユーザー登録前の入力値チェックはここで行う（情報エキスパートパターン:
// 名前と年齢という情報を持つ User 自身が、その正しさを判断する）。
func NewUser(name string, age int) (User, error) {
	u := User{Name: name, Age: age}
	if err := u.Validate(); err != nil {
		return User{}, err
	}
	return u, nil
}

// Validate は名前と年齢の入力値チェックを行う。
func (u User) Validate() error {
	if strings.TrimSpace(u.Name) == "" {
		return ErrNameEmpty
	}
	if len([]rune(u.Name)) > NameMaxLength {
		return ErrNameTooLong
	}
	if u.Age < AgeMin || u.Age > AgeMax {
		return ErrAgeOutOfRange
	}
	return nil
}

// Users は User のコレクション（ファーストクラスコレクション）。
type Users []User

// SilverGeneration はシルバー世代（65歳以上）のユーザーだけを返す。
func (users Users) SilverGeneration() (ret Users) {
	for _, user := range users {
		if user.IsSilverGeneration() {
			ret = append(ret, user)
		}
	}
	return
}

// IsSilverGeneration はシルバー世代かどうかを判定する。
func (u User) IsSilverGeneration() bool {
	return u.Age >= 65
}
