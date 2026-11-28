// Package usecase はアプリケーション固有の処理（ユースケース）を置くパッケージ。
package usecase

import "db/model"

// UserSearcher はユーザー検索に必要な DAO の機能だけを表すインターフェース。
// usecase は DB の実装詳細（database/sql 等）に依存しない。
type UserSearcher interface {
	SearchByName(name string) (model.Users, error)
}

// SearchUserUsecase はユーザーを検索するユースケース。
type SearchUserUsecase struct {
	searcher UserSearcher
}

func NewSearchUserUsecase(searcher UserSearcher) *SearchUserUsecase {
	return &SearchUserUsecase{searcher: searcher}
}

// Execute は名前でユーザーを検索する。
func (uc *SearchUserUsecase) Execute(name string) (model.Users, error) {
	return uc.searcher.SearchByName(name)
}
