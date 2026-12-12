package dao

import (
	"database/sql"
	"fmt"
	"time"

	"hackathon-backend/model"
	"hackathon-backend/usecase"
)

// BackfillPitchDMs は、営業がメッセージで届くようになる前（2026-12-12 より前）の営業を、メッセージにも届ける。
// 起動時に1回呼ぶ。何回流しても同じ結果：そのやりとりに、営業した人が同じ営業の文を含むメッセージを送っていれば足さない。
// 足した数を返す。
func BackfillPitchDMs(db *sql.DB) (int, error) {
	rows, err := db.Query(`SELECT pt.id, pt.post_id, pt.body, pt.via, pt.place, pt.created_at, pt.author_id, pt.item_id, i.title, i.price, p.author_id, p.body
FROM feed_pitches pt JOIN feed_posts p ON p.id = pt.post_id JOIN item i ON i.id = pt.item_id ORDER BY pt.id`)
	if err != nil {
		return 0, fmt.Errorf("select pitches: %w", err)
	}
	type row struct {
		post model.FeedPost
		pt   model.Pitch
	}
	var all []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.pt.Id, &r.pt.PostId, &r.pt.Body, &r.pt.Via, &r.pt.Place, &r.pt.CreatedAt, &r.pt.Author.Id, &r.pt.Item.Id,
			&r.pt.Item.Title, &r.pt.Item.Price, &r.post.Author.Id, &r.post.Body); err != nil {
			rows.Close()
			return 0, fmt.Errorf("scan pitch: %w", err)
		}
		r.post.Id = r.pt.PostId
		all = append(all, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	dms := &DMDao{DB: db}
	added := 0
	for _, r := range all {
		if r.post.Author.Id == r.pt.Author.Id {
			continue
		}
		cid, _, err := dms.FindOrCreate(model.NewConversation(model.Item{Id: r.pt.Item.Id}, r.post.Author.Id, r.pt.CreatedAt))
		if err != nil {
			return added, err
		}
		var one int
		err = db.QueryRow("SELECT 1 FROM messages WHERE conversation_id = ? AND sender_id = ? AND body LIKE ? LIMIT 1",
			cid, r.pt.Author.Id, "%"+escapeLike(r.pt.Body)+"%").Scan(&one)
		if err == nil {
			continue
		}
		if err != sql.ErrNoRows {
			return added, fmt.Errorf("check pitch message: %w", err)
		}
		if err := dms.InsertMessage(cid, model.NewMessage(r.pt.Author.Id, usecase.PitchMessageBody(r.post, r.pt), time.Now())); err != nil {
			return added, err
		}
		added++
	}
	return added, nil
}
