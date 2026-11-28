package usecase

import (
	"errors"
	"testing"

	"db/model"
)

// テスト用の偽 DAO（DB には接続しない）
type fakeInserter struct {
	inserted *model.User
	err      error
}

func (f *fakeInserter) Insert(u model.User) error {
	if f.err != nil {
		return f.err
	}
	f.inserted = &u
	return nil
}

// ユーザー登録前の入力値チェックが usecase 経由でも効くことのテスト
func TestRegisterUserUsecase_Validation(t *testing.T) {
	tests := []struct {
		name    string
		userName string
		age     int
		wantErr error
	}{
		{name: "正常", userName: "taro", age: 20, wantErr: nil},
		{name: "名前が空なら登録しない", userName: "", age: 20, wantErr: model.ErrNameEmpty},
		{name: "年齢が負なら登録しない", userName: "taro", age: -1, wantErr: model.ErrAgeOutOfRange},
		{name: "年齢が上限超過なら登録しない", userName: "taro", age: 151, wantErr: model.ErrAgeOutOfRange},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeInserter{}
			uc := NewRegisterUserUsecase(fake)
			err := uc.Execute(tt.userName, tt.age)
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("Execute() error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && fake.inserted == nil {
				t.Error("Execute() did not insert a valid user")
			}
			if tt.wantErr != nil && fake.inserted != nil {
				t.Error("Execute() inserted an invalid user")
			}
		})
	}
}
