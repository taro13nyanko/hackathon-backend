package usecase

import "db/model"

// UserInserter はユーザー登録に必要な DAO の機能だけを表すインターフェース。
type UserInserter interface {
	Insert(u model.User) error
}

// RegisterUserUsecase はユーザーを登録するユースケース。
type RegisterUserUsecase struct {
	inserter UserInserter
}

func NewRegisterUserUsecase(inserter UserInserter) *RegisterUserUsecase {
	return &RegisterUserUsecase{inserter: inserter}
}

// Execute は登録前の入力値チェック（名前・年齢）を行ってからユーザーを登録する。
// 入力値チェックは情報を持つ model.User 自身が担当する（NewUser）。
func (uc *RegisterUserUsecase) Execute(name string, age int) error {
	user, err := model.NewUser(name, age)
	if err != nil {
		return err
	}
	return uc.inserter.Insert(user)
}
