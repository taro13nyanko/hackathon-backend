package usecase

import "db/model"

type UserInserter interface {
	Insert(u model.User) error
}

type RegisterUserUsecase struct {
	inserter UserInserter
}

func NewRegisterUserUsecase(inserter UserInserter) *RegisterUserUsecase {
	return &RegisterUserUsecase{inserter: inserter}
}

func (uc *RegisterUserUsecase) Execute(name string, age int) error {
	user, err := model.NewUser(name, age)
	if err != nil {
		return err
	}
	return uc.inserter.Insert(user)
}
