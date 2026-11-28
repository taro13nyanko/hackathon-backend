package usecase

import "db/model"

type UserSearcher interface {
	SearchByName(name string) (model.Users, error)
}

type SearchUserUsecase struct {
	searcher UserSearcher
}

func NewSearchUserUsecase(searcher UserSearcher) *SearchUserUsecase {
	return &SearchUserUsecase{searcher: searcher}
}

func (uc *SearchUserUsecase) Execute(name string) (model.Users, error) {
	return uc.searcher.SearchByName(name)
}
