package dao

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"hackathon-backend/model"
	"hackathon-backend/usecase"
)

type ImageDao struct {
	DB *sql.DB
}

var _ usecase.ImageStore = (*ImageDao)(nil)
var _ usecase.AvatarStore = (*ImageDao)(nil)

// SetAvatar は users.avatar_image_id を書く（"" なら NULL）。人がいなければ model.ErrNotFound。
func (d *ImageDao) SetAvatar(userId, imageId string) error {
	var v any
	if imageId != "" {
		v = imageId
	}
	res, err := d.DB.Exec("UPDATE users SET avatar_image_id = ? WHERE id = ?", v, userId)
	if err != nil {
		return fmt.Errorf("set avatar: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// 同じ値で UPDATE したときも 0 になる（MySQL の既定）。人がいるかを確かめる
		var one int
		if err := d.DB.QueryRow("SELECT 1 FROM users WHERE id = ?", userId).Scan(&one); errors.Is(err, sql.ErrNoRows) {
			return model.ErrNotFound
		} else if err != nil {
			return fmt.Errorf("check user: %w", err)
		}
	}
	return nil
}

// AvatarImageId はその人のアバターの画像 ID。人がいない・アバターが無いときは model.ErrNotFound。
func (d *ImageDao) AvatarImageId(userId string) (string, error) {
	var id sql.NullString
	err := d.DB.QueryRow("SELECT avatar_image_id FROM users WHERE id = ?", userId).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !id.Valid) {
		return "", model.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("select avatar: %w", err)
	}
	return id.String, nil
}

func (d *ImageDao) Insert(img model.Image) error {
	_, err := d.DB.Exec("INSERT INTO images (id, owner_id, content_type, data, created_at) VALUES (?, ?, ?, ?, ?)",
		img.Id, img.OwnerId, img.ContentType, img.Data, img.CreatedAt)
	if err != nil {
		return fmt.Errorf("insert image: %w", err)
	}
	return nil
}

func (d *ImageDao) Get(id string) (model.Image, error) {
	var img model.Image
	err := d.DB.QueryRow("SELECT id, owner_id, content_type, data, created_at FROM images WHERE id = ?", id).
		Scan(&img.Id, &img.OwnerId, &img.ContentType, &img.Data, &img.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Image{}, model.ErrNotFound
	}
	if err != nil {
		return model.Image{}, fmt.Errorf("select image: %w", err)
	}
	return img, nil
}

// CountByOwnerSince はその人が since 以降に上げた画像の枚数（idx_images_owner (owner_id, created_at) を使う）。
func (d *ImageDao) CountByOwnerSince(ownerId string, since time.Time) (int, error) {
	var n int
	if err := d.DB.QueryRow("SELECT COUNT(*) FROM images WHERE owner_id = ? AND created_at >= ?", ownerId, since).Scan(&n); err != nil {
		return 0, fmt.Errorf("count images: %w", err)
	}
	return n, nil
}

func (d *ImageDao) OwnerOf(id string) (string, error) {
	var owner string
	err := d.DB.QueryRow("SELECT owner_id FROM images WHERE id = ?", id).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return "", model.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("select image owner: %w", err)
	}
	return owner, nil
}
