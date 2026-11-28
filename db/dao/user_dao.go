// Package dao は DB に関する処理を置くパッケージ（Data Access Object）。
// モデルとテーブルを繋ぐ役割を担い、SQL はここに閉じ込める。
package dao

import (
	"database/sql"
	"fmt"

	"db/model"
)

// UserDAO は users テーブルへのアクセスを担当する。
type UserDAO struct {
	db *sql.DB
}

func NewUserDAO(db *sql.DB) *UserDAO {
	return &UserDAO{db: db}
}

// SearchByName は名前が一致するユーザーを検索する。
func (dao *UserDAO) SearchByName(name string) (model.Users, error) {
	rows, err := dao.db.Query("SELECT id, name, age FROM users WHERE name = ?", name)
	if err != nil {
		return nil, fmt.Errorf("fail: db.Query (search user): %w", err)
	}
	defer rows.Close()

	var users model.Users
	for rows.Next() {
		var u model.User
		if err := rows.Scan(&u.ID, &u.Name, &u.Age); err != nil {
			return nil, fmt.Errorf("fail: rows.Scan (search user): %w", err)
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("fail: rows.Err (search user): %w", err)
	}
	return users, nil
}

// Insert はユーザーを users テーブルに登録する。
func (dao *UserDAO) Insert(u model.User) error {
	if _, err := dao.db.Exec("INSERT INTO users (name, age) VALUES (?, ?)", u.Name, u.Age); err != nil {
		return fmt.Errorf("fail: db.Exec (insert user): %w", err)
	}
	return nil
}
