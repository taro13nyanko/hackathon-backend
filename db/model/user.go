package model

import (
	"errors"
	"strings"
)

var (
	ErrNameEmpty     = errors.New("name is empty")
	ErrNameTooLong   = errors.New("name is too long (max 50 characters)")
	ErrAgeOutOfRange = errors.New("age is out of range (0-150)")
)

const (
	NameMaxLength = 50
	AgeMin        = 0
	AgeMax        = 150
)

type User struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Age  int    `json:"age"`
}

func NewUser(name string, age int) (User, error) {
	u := User{Name: name, Age: age}
	if err := u.Validate(); err != nil {
		return User{}, err
	}
	return u, nil
}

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

type Users []User

func (users Users) SilverGeneration() (ret Users) {
	for _, user := range users {
		if user.IsSilverGeneration() {
			ret = append(ret, user)
		}
	}
	return
}

func (u User) IsSilverGeneration() bool {
	return u.Age >= 65
}
