package dao

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"hackathon-backend/model"
	"hackathon-backend/usecase"
)

// FeedDao は営業フィード（feed_posts・feed_pitches）とエージェント用トークン（agent_tokens）。sql/011_feed.sql。
type FeedDao struct {
	DB *sql.DB
}

var (
	_ usecase.FeedStore       = (*FeedDao)(nil)
	_ usecase.AgentTokenStore = (*FeedDao)(nil)
)

// FeedDDL は営業フィードの表を作る SQL（sql/011_feed.sql と同じ）。起動時に EnsureFeed で流す。
var FeedDDL = []string{
	`CREATE TABLE IF NOT EXISTS feed_posts (
  id         CHAR(26)     NOT NULL PRIMARY KEY,
  author_id  CHAR(26)     NOT NULL,
  kind       VARCHAR(8)   NOT NULL,
  body       VARCHAR(500) NOT NULL,
  item_id    CHAR(26)     NULL,
  via        VARCHAR(8)   NOT NULL,
  created_at DATETIME     NOT NULL,
  INDEX idx_feed_posts_kind (kind, id),
  INDEX idx_feed_posts_author (author_id, id),
  CONSTRAINT fk_feed_posts_author FOREIGN KEY (author_id) REFERENCES users (id),
  CONSTRAINT fk_feed_posts_item FOREIGN KEY (item_id) REFERENCES item (id)
) DEFAULT CHARSET = utf8mb4`,
	`CREATE TABLE IF NOT EXISTS feed_pitches (
  id         CHAR(26)     NOT NULL PRIMARY KEY,
  post_id    CHAR(26)     NOT NULL,
  author_id  CHAR(26)     NOT NULL,
  item_id    CHAR(26)     NOT NULL,
  body       VARCHAR(300) NOT NULL,
  via        VARCHAR(8)   NOT NULL,
  created_at DATETIME     NOT NULL,
  UNIQUE KEY uq_feed_pitches_post_item (post_id, item_id),
  INDEX idx_feed_pitches_author (author_id),
  CONSTRAINT fk_feed_pitches_post FOREIGN KEY (post_id) REFERENCES feed_posts (id),
  CONSTRAINT fk_feed_pitches_author FOREIGN KEY (author_id) REFERENCES users (id),
  CONSTRAINT fk_feed_pitches_item FOREIGN KEY (item_id) REFERENCES item (id)
) DEFAULT CHARSET = utf8mb4`,
	`CREATE TABLE IF NOT EXISTS agent_tokens (
  user_id      CHAR(26) NOT NULL PRIMARY KEY,
  token_hash   CHAR(64) NOT NULL UNIQUE,
  created_at   DATETIME NOT NULL,
  last_used_at DATETIME NULL,
  CONSTRAINT fk_agent_tokens_user FOREIGN KEY (user_id) REFERENCES users (id)
) DEFAULT CHARSET = utf8mb4`,
}

// EnsureFeed は営業フィードの表が無ければ作る（起動時に呼ぶ。SQL を流し忘れても動くように）。
func EnsureFeed(db *sql.DB) error {
	for _, q := range FeedDDL {
		if _, err := db.Exec(q); err != nil {
			return fmt.Errorf("create feed tables: %w", err)
		}
	}
	return nil
}

// cardCols は商品の要約（別名 i）。設計図（figure_json）は大きいので、あるかどうかだけ読む。
// photo_ai は AI が描いた写真か（sql/016_item_photo_ai.sql。EnsureLinkMatch が起動時に足す）。
const cardCols = "i.id, i.title, i.price, i.status, i.photo_image_id, i.figure_image_id, (i.figure_json IS NOT NULL AND i.figure_json <> ''), i.photo_ai"

func cardScan(c *model.ItemCard) ([]any, func()) {
	var photo, figure sql.NullString
	var photoAI sql.NullBool
	return []any{&c.Id, &c.Title, &c.Price, &c.Status, &photo, &figure, &c.HasFigure, &photoAI}, func() {
		c.PhotoImageId, c.FigureImageId, c.PhotoAI = photo.String, figure.String, photoAI.Bool
	}
}

// postSelect は投稿＋書いた人＋（offer なら）商品。商品の列は LEFT JOIN なので NULL のことがある。
// place・budget・tags は sql/012_linkmatch.sql で足した列（EnsureLinkMatch が起動時に足す）。
const postSelect = "SELECT p.id, p.kind, p.body, p.via, p.created_at, u.id, u.display_name, p.place, p.budget, p.tags," +
	" i.id, i.title, i.price, i.status, i.photo_image_id, i.figure_image_id, (i.figure_json IS NOT NULL AND i.figure_json <> ''), i.photo_ai" +
	" FROM feed_posts p JOIN users u ON u.id = p.author_id LEFT JOIN item i ON i.id = p.item_id"

// postVisible は一覧・詳細に出す投稿（offer の商品が非公開なら出さない）。
const postVisible = "(p.item_id IS NULL OR i.moderation_status IN ('" + model.ModerationOK + "', '" + model.ModerationReview + "'))"

func scanPost(s scanner) (model.FeedPost, error) {
	var p model.FeedPost
	var itemId, title, status, photo, figure sql.NullString
	var price sql.NullInt64
	var hasFigure, photoAI sql.NullBool
	var tags string
	if err := s.Scan(&p.Id, &p.Kind, &p.Body, &p.Via, &p.CreatedAt, &p.Author.Id, &p.Author.DisplayName, &p.Place, &p.Budget, &tags,
		&itemId, &title, &price, &status, &photo, &figure, &hasFigure, &photoAI); err != nil {
		return model.FeedPost{}, err
	}
	p.Tags = decodeTags(tags)
	if itemId.Valid {
		p.Item = &model.ItemCard{
			Id: itemId.String, Title: title.String, Price: int(price.Int64), Status: status.String,
			PhotoImageId: photo.String, PhotoAI: photoAI.Bool, FigureImageId: figure.String, HasFigure: hasFigure.Bool,
		}
	}
	p.Pitches = []model.Pitch{}
	return p, nil
}

// InsertPost は投稿を保存する。
func (d *FeedDao) InsertPost(p model.FeedPost) error {
	var itemId any
	if p.Item != nil {
		itemId = p.Item.Id
	}
	tags, err := encodeTags(p.Tags)
	if err != nil {
		return err
	}
	_, err = d.DB.Exec("INSERT INTO feed_posts (id, author_id, kind, body, item_id, via, created_at, place, budget, tags) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		p.Id, p.Author.Id, p.Kind, p.Body, itemId, p.Via, p.CreatedAt, p.Place, p.Budget, tags)
	if err != nil {
		return fmt.Errorf("insert feed_post: %w", err)
	}
	return nil
}

// InsertPitch は営業を保存する。同じ投稿に同じ商品が既にあれば model.ErrPitchExists。
func (d *FeedDao) InsertPitch(pt model.Pitch) error {
	_, err := d.DB.Exec("INSERT INTO feed_pitches (id, post_id, author_id, item_id, body, via, created_at, place) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		pt.Id, pt.PostId, pt.Author.Id, pt.Item.Id, pt.Body, pt.Via, pt.CreatedAt, pt.Place)
	if isDuplicate(err) {
		return model.ErrPitchExists
	}
	if err != nil {
		return fmt.Errorf("insert feed_pitch: %w", err)
	}
	return nil
}

// FindPost は投稿1件（営業は付けない）。無い・offer の商品が非公開なら model.ErrNotFound。
func (d *FeedDao) FindPost(id string) (model.FeedPost, error) {
	p, err := scanPost(d.DB.QueryRow(postSelect+" WHERE p.id = ? AND "+postVisible, id))
	if errors.Is(err, sql.ErrNoRows) {
		return model.FeedPost{}, model.ErrNotFound
	}
	if err != nil {
		return model.FeedPost{}, fmt.Errorf("find feed_post: %w", err)
	}
	return p, nil
}

// ListPosts は投稿の一覧（新しい順＝ID の大きい順。ID は ULID なので作った順に並ぶ）。
func (d *FeedDao) ListPosts(q model.FeedQuery) ([]model.FeedPost, error) {
	where := []string{postVisible}
	args := []any{}
	if q.Kind != "" {
		where = append(where, "p.kind = ?")
		args = append(args, q.Kind)
	}
	if q.AuthorId != "" {
		where = append(where, "p.author_id = ?")
		args = append(args, q.AuthorId)
	}
	if q.Before != "" {
		where = append(where, "p.id < ?")
		args = append(args, q.Before)
	}
	if q.Q != "" {
		like := "%" + escapeLike(q.Q) + "%"
		where = append(where, "(p.body LIKE ? OR p.tags LIKE ? OR p.place LIKE ?)")
		args = append(args, like, like, like)
	}
	limit := q.Limit
	if limit <= 0 {
		limit = usecase.FeedDefaultLimit
	}
	args = append(args, limit)
	rows, err := d.DB.Query(postSelect+" WHERE "+strings.Join(where, " AND ")+" ORDER BY p.id DESC LIMIT ?", args...)
	if err != nil {
		return nil, fmt.Errorf("list feed_posts: %w", err)
	}
	defer rows.Close()
	out := []model.FeedPost{}
	for rows.Next() {
		p, err := scanPost(rows)
		if err != nil {
			return nil, fmt.Errorf("scan feed_post: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ListPitches は投稿ごとの営業（古い順。商品が非公開の営業は除く）。
func (d *FeedDao) ListPitches(postIds []string) (map[string][]model.Pitch, error) {
	out := map[string][]model.Pitch{}
	if len(postIds) == 0 {
		return out, nil
	}
	args := make([]any, len(postIds))
	for i, id := range postIds {
		args[i] = id
	}
	rows, err := d.DB.Query("SELECT pt.id, pt.post_id, pt.body, pt.via, pt.created_at, u.id, u.display_name, pt.place, "+cardCols+
		" FROM feed_pitches pt JOIN users u ON u.id = pt.author_id JOIN item i ON i.id = pt.item_id"+
		" WHERE pt.post_id IN (?"+strings.Repeat(", ?", len(postIds)-1)+")"+
		" AND i.moderation_status IN ('"+model.ModerationOK+"', '"+model.ModerationReview+"')"+
		" ORDER BY pt.id ASC", args...)
	if err != nil {
		return nil, fmt.Errorf("list feed_pitches: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var pt model.Pitch
		dest, done := cardScan(&pt.Item)
		if err := rows.Scan(append([]any{&pt.Id, &pt.PostId, &pt.Body, &pt.Via, &pt.CreatedAt, &pt.Author.Id, &pt.Author.DisplayName, &pt.Place}, dest...)...); err != nil {
			return nil, fmt.Errorf("scan feed_pitch: %w", err)
		}
		done()
		out[pt.PostId] = append(out[pt.PostId], pt)
	}
	return out, rows.Err()
}

// FindMember はプロフィールに出す人。
func (d *FeedDao) FindMember(id string) (model.Seller, error) {
	var s model.Seller
	err := d.DB.QueryRow("SELECT id, display_name FROM users WHERE id = ?", id).Scan(&s.Id, &s.DisplayName)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Seller{}, model.ErrNotFound
	}
	if err != nil {
		return model.Seller{}, fmt.Errorf("find member: %w", err)
	}
	return s, nil
}

// CountTrades は売った数（自分の出品で sold）と買った数（purchases）。
func (d *FeedDao) CountTrades(userId string) (int, int, error) {
	var sold, bought int
	if err := d.DB.QueryRow("SELECT COUNT(*) FROM item WHERE seller_id = ? AND status = ?", userId, model.ItemSold).Scan(&sold); err != nil {
		return 0, 0, fmt.Errorf("count sold: %w", err)
	}
	if err := d.DB.QueryRow("SELECT COUNT(*) FROM purchases WHERE buyer_id = ?", userId).Scan(&bought); err != nil {
		return 0, 0, fmt.Errorf("count bought: %w", err)
	}
	return sold, bought, nil
}

// ---- エージェント用トークン ----

// SaveToken は userId のトークンを置き換える（1人1つ。前のトークンは使えなくなる）。
func (d *FeedDao) SaveToken(userId, hash string, at time.Time) error {
	_, err := d.DB.Exec("INSERT INTO agent_tokens (user_id, token_hash, created_at, last_used_at) VALUES (?, ?, ?, NULL)"+
		" ON DUPLICATE KEY UPDATE token_hash = VALUES(token_hash), created_at = VALUES(created_at), last_used_at = NULL",
		userId, hash, at)
	if err != nil {
		return fmt.Errorf("save agent_token: %w", err)
	}
	return nil
}

// DeleteToken は連携を切る（無くても成功）。
func (d *FeedDao) DeleteToken(userId string) error {
	if _, err := d.DB.Exec("DELETE FROM agent_tokens WHERE user_id = ?", userId); err != nil {
		return fmt.Errorf("delete agent_token: %w", err)
	}
	return nil
}

// TokenStatus は連携しているか。
func (d *FeedDao) TokenStatus(userId string) (model.AgentTokenStatus, error) {
	var created time.Time
	var used sql.NullTime
	err := d.DB.QueryRow("SELECT created_at, last_used_at FROM agent_tokens WHERE user_id = ?", userId).Scan(&created, &used)
	if errors.Is(err, sql.ErrNoRows) {
		return model.AgentTokenStatus{}, nil
	}
	if err != nil {
		return model.AgentTokenStatus{}, fmt.Errorf("agent_token status: %w", err)
	}
	st := model.AgentTokenStatus{Connected: true, CreatedAt: &created}
	if used.Valid {
		st.LastUsedAt = &used.Time
	}
	return st, nil
}

// MemberByTokenHash はトークンの持ち主。使った時刻を記録する（1分に1回まで書く）。
func (d *FeedDao) MemberByTokenHash(hash string, at time.Time) (model.Member, error) {
	var m model.Member
	err := d.DB.QueryRow("SELECT u.id, u.firebase_uid, u.display_name, u.role, u.created_at"+
		" FROM agent_tokens t JOIN users u ON u.id = t.user_id WHERE t.token_hash = ?", hash,
	).Scan(&m.Id, &m.FirebaseUID, &m.DisplayName, &m.Role, &m.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Member{}, model.ErrNotFound
	}
	if err != nil {
		return model.Member{}, fmt.Errorf("agent_token member: %w", err)
	}
	if _, err := d.DB.Exec("UPDATE agent_tokens SET last_used_at = ? WHERE token_hash = ?"+
		" AND (last_used_at IS NULL OR last_used_at < ?)", at, hash, at.Add(-time.Minute)); err != nil {
		return model.Member{}, fmt.Errorf("touch agent_token: %w", err)
	}
	return m, nil
}

// ListSentPitches は userId が送った営業（新しい順、最大 limit 件）。相手・欲しいもの・やりとりの ID 付き。
// 自分の営業なので、商品が非公開になっていても出す（何をしたかの記録）。
func (d *FeedDao) ListSentPitches(userId string, limit int) ([]model.SentPitch, error) {
	rows, err := d.DB.Query("SELECT pt.id, pt.post_id, pt.body, pt.via, pt.created_at, pt.place, "+cardCols+
		", p.body, p.budget, tu.id, tu.display_name, COALESCE(c.id, '')"+
		" FROM feed_pitches pt JOIN item i ON i.id = pt.item_id JOIN feed_posts p ON p.id = pt.post_id JOIN users tu ON tu.id = p.author_id"+
		" LEFT JOIN conversations c ON c.item_id = pt.item_id AND c.buyer_id = p.author_id"+
		" WHERE pt.author_id = ? ORDER BY pt.id DESC LIMIT ?", userId, limit)
	if err != nil {
		return nil, fmt.Errorf("list sent pitches: %w", err)
	}
	defer rows.Close()
	out := []model.SentPitch{}
	for rows.Next() {
		var s model.SentPitch
		dest, done := cardScan(&s.Pitch.Item)
		args := append([]any{&s.Pitch.Id, &s.Pitch.PostId, &s.Pitch.Body, &s.Pitch.Via, &s.Pitch.CreatedAt, &s.Pitch.Place}, dest...)
		args = append(args, &s.Want, &s.Budget, &s.To.Id, &s.To.DisplayName, &s.ConversationId)
		if err := rows.Scan(args...); err != nil {
			return nil, fmt.Errorf("scan sent pitch: %w", err)
		}
		done()
		s.Pitch.Author.Id = userId
		out = append(out, s)
	}
	return out, rows.Err()
}
