package model

import (
	"errors"
	"strings"
	"testing"
)

// ユーザー登録前の入力値チェック（名前）のテスト
func TestUserValidate_Name(t *testing.T) {
	tests := []struct {
		name    string
		user    User
		wantErr error
	}{
		{name: "正常な名前", user: User{Name: "taro", Age: 20}, wantErr: nil},
		{name: "名前が空", user: User{Name: "", Age: 20}, wantErr: ErrNameEmpty},
		{name: "名前が空白のみ", user: User{Name: "   ", Age: 20}, wantErr: ErrNameEmpty},
		{name: "名前が50文字ちょうど", user: User{Name: strings.Repeat("a", 50), Age: 20}, wantErr: nil},
		{name: "名前が51文字", user: User{Name: strings.Repeat("a", 51), Age: 20}, wantErr: ErrNameTooLong},
		{name: "日本語50文字ちょうど", user: User{Name: strings.Repeat("あ", 50), Age: 20}, wantErr: nil},
		{name: "日本語51文字", user: User{Name: strings.Repeat("あ", 51), Age: 20}, wantErr: ErrNameTooLong},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.user.Validate(); !errors.Is(err, tt.wantErr) {
				t.Errorf("Validate() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

// ユーザー登録前の入力値チェック（年齢）のテスト
func TestUserValidate_Age(t *testing.T) {
	tests := []struct {
		name    string
		age     int
		wantErr error
	}{
		{name: "正常な年齢", age: 20, wantErr: nil},
		{name: "年齢の下限ちょうど", age: 0, wantErr: nil},
		{name: "年齢の上限ちょうど", age: 150, wantErr: nil},
		{name: "年齢が負", age: -1, wantErr: ErrAgeOutOfRange},
		{name: "年齢が上限超過", age: 151, wantErr: ErrAgeOutOfRange},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u := User{Name: "taro", Age: tt.age}
			if err := u.Validate(); !errors.Is(err, tt.wantErr) {
				t.Errorf("Validate() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestNewUser(t *testing.T) {
	u, err := NewUser("taro", 20)
	if err != nil {
		t.Fatalf("NewUser() unexpected error: %v", err)
	}
	if u.Name != "taro" || u.Age != 20 {
		t.Errorf("NewUser() = %+v, want {Name:taro Age:20}", u)
	}
	if _, err := NewUser("", 20); !errors.Is(err, ErrNameEmpty) {
		t.Errorf("NewUser(empty name) error = %v, want %v", err, ErrNameEmpty)
	}
	if _, err := NewUser("taro", 200); !errors.Is(err, ErrAgeOutOfRange) {
		t.Errorf("NewUser(age 200) error = %v, want %v", err, ErrAgeOutOfRange)
	}
}

func TestUsersSilverGeneration(t *testing.T) {
	users := Users{
		{Name: "young", Age: 20},
		{Name: "silver", Age: 65},
		{Name: "senior", Age: 80},
	}
	got := users.SilverGeneration()
	if len(got) != 2 || got[0].Name != "silver" || got[1].Name != "senior" {
		t.Errorf("SilverGeneration() = %+v, want [silver senior]", got)
	}
}
