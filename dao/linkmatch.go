package dao

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"hackathon-backend/model"
	"hackathon-backend/usecase"
)

// LinkDao は LinkMatch の追加（sql/012_linkmatch.sql）：閲覧・いいね・プロフィール・評価・つながり・
// Muse の権限スイッチと行動ログ・返信の下書き。
type LinkDao struct {
	DB *sql.DB
}

var (
	_ usecase.LinkStore  = (*LinkDao)(nil)
	_ usecase.DraftStore = (*LinkDao)(nil)
)

// LinkMatchColumns は既存の表に足す列（sql/012_linkmatch.sql と同じ）。もうあれば 1060（Duplicate column）を無視する。
var LinkMatchColumns = []string{
	"ALTER TABLE feed_posts ADD COLUMN place VARCHAR(50) NOT NULL DEFAULT ''",
	"ALTER TABLE feed_posts ADD COLUMN budget INT NOT NULL DEFAULT 0",
	"ALTER TABLE feed_posts ADD COLUMN tags VARCHAR(1000) NOT NULL DEFAULT '[]'",
	"ALTER TABLE feed_pitches ADD COLUMN place VARCHAR(50) NOT NULL DEFAULT ''",
	// アバター（sql/014_avatar.sql）。images の ID。NULL なら頭文字の丸
	"ALTER TABLE users ADD COLUMN avatar_image_id CHAR(26) NULL",
	// 出品のタグ（sql/015_item_tags.sql）。AI がメルカリのカテゴリから選ぶ。JSON の配列、無ければ NULL
	"ALTER TABLE item ADD COLUMN tags VARCHAR(1000) NULL",
	// 写真を AI が描いたか（sql/016_item_photo_ai.sql）。1 なら画面で「AI 生成」と出す
	"ALTER TABLE item ADD COLUMN photo_ai TINYINT(1) NOT NULL DEFAULT 0",
}

// LinkMatchDDL は新しい表（sql/012_linkmatch.sql と同じ）。
var LinkMatchDDL = []string{
	`CREATE TABLE IF NOT EXISTS feed_post_views (
  post_id   CHAR(26) NOT NULL,
  viewer_id CHAR(26) NOT NULL,
  day       DATE     NOT NULL,
  PRIMARY KEY (post_id, viewer_id, day),
  CONSTRAINT fk_feed_post_views_post FOREIGN KEY (post_id) REFERENCES feed_posts (id),
  CONSTRAINT fk_feed_post_views_viewer FOREIGN KEY (viewer_id) REFERENCES users (id)
) DEFAULT CHARSET = utf8mb4`,
	`CREATE TABLE IF NOT EXISTS feed_post_likes (
  post_id    CHAR(26) NOT NULL,
  user_id    CHAR(26) NOT NULL,
  created_at DATETIME NOT NULL,
  PRIMARY KEY (post_id, user_id),
  INDEX idx_feed_post_likes_user (user_id),
  CONSTRAINT fk_feed_post_likes_post FOREIGN KEY (post_id) REFERENCES feed_posts (id),
  CONSTRAINT fk_feed_post_likes_user FOREIGN KEY (user_id) REFERENCES users (id)
) DEFAULT CHARSET = utf8mb4`,
	`CREATE TABLE IF NOT EXISTS member_profiles (
  user_id    CHAR(26)     NOT NULL PRIMARY KEY,
  headline   VARCHAR(100) NOT NULL DEFAULT '',
  bio        VARCHAR(300) NOT NULL DEFAULT '',
  updated_at DATETIME     NOT NULL,
  CONSTRAINT fk_member_profiles_user FOREIGN KEY (user_id) REFERENCES users (id)
) DEFAULT CHARSET = utf8mb4`,
	`CREATE TABLE IF NOT EXISTS profile_views (
  member_id CHAR(26) NOT NULL,
  viewer_id CHAR(26) NOT NULL,
  day       DATE     NOT NULL,
  PRIMARY KEY (member_id, viewer_id, day),
  INDEX idx_profile_views_day (member_id, day),
  CONSTRAINT fk_profile_views_member FOREIGN KEY (member_id) REFERENCES users (id),
  CONSTRAINT fk_profile_views_viewer FOREIGN KEY (viewer_id) REFERENCES users (id)
) DEFAULT CHARSET = utf8mb4`,
	`CREATE TABLE IF NOT EXISTS ratings (
  item_id    CHAR(26)     NOT NULL PRIMARY KEY,
  rater_id   CHAR(26)     NOT NULL,
  ratee_id   CHAR(26)     NOT NULL,
  stars      TINYINT      NOT NULL,
  comment    VARCHAR(200) NOT NULL DEFAULT '',
  created_at DATETIME     NOT NULL,
  INDEX idx_ratings_ratee (ratee_id),
  CONSTRAINT fk_ratings_item FOREIGN KEY (item_id) REFERENCES item (id),
  CONSTRAINT fk_ratings_rater FOREIGN KEY (rater_id) REFERENCES users (id),
  CONSTRAINT fk_ratings_ratee FOREIGN KEY (ratee_id) REFERENCES users (id)
) DEFAULT CHARSET = utf8mb4`,
	`CREATE TABLE IF NOT EXISTS connections (
  requester_id CHAR(26)   NOT NULL,
  addressee_id CHAR(26)   NOT NULL,
  status       VARCHAR(8) NOT NULL,
  created_at   DATETIME   NOT NULL,
  accepted_at  DATETIME   NULL,
  PRIMARY KEY (requester_id, addressee_id),
  INDEX idx_connections_addressee (addressee_id),
  CONSTRAINT fk_connections_requester FOREIGN KEY (requester_id) REFERENCES users (id),
  CONSTRAINT fk_connections_addressee FOREIGN KEY (addressee_id) REFERENCES users (id)
) DEFAULT CHARSET = utf8mb4`,
	`CREATE TABLE IF NOT EXISTS agent_settings (
  user_id          CHAR(26)     NOT NULL PRIMARY KEY,
  allow_post       BOOLEAN      NOT NULL DEFAULT TRUE,
  allow_pitch      BOOLEAN      NOT NULL DEFAULT TRUE,
  allow_draft      BOOLEAN      NOT NULL DEFAULT TRUE,
  daily_pitch_max  INT          NOT NULL DEFAULT 10,
  places           VARCHAR(200) NOT NULL DEFAULT '',
  price_margin_pct INT          NOT NULL DEFAULT 10,
  min_condition    VARCHAR(16)  NOT NULL DEFAULT 'any',
  updated_at       DATETIME     NOT NULL,
  CONSTRAINT fk_agent_settings_user FOREIGN KEY (user_id) REFERENCES users (id)
) DEFAULT CHARSET = utf8mb4`,
	`CREATE TABLE IF NOT EXISTS agent_logs (
  id         CHAR(26)     NOT NULL PRIMARY KEY,
  user_id    CHAR(26)     NOT NULL,
  action     VARCHAR(8)   NOT NULL,
  summary    VARCHAR(200) NOT NULL,
  target_id  CHAR(26)     NOT NULL DEFAULT '',
  created_at DATETIME     NOT NULL,
  INDEX idx_agent_logs_user (user_id, id),
  CONSTRAINT fk_agent_logs_user FOREIGN KEY (user_id) REFERENCES users (id)
) DEFAULT CHARSET = utf8mb4`,
	`CREATE TABLE IF NOT EXISTS message_drafts (
  id              CHAR(26)      NOT NULL PRIMARY KEY,
  conversation_id CHAR(26)      NOT NULL,
  user_id         CHAR(26)      NOT NULL,
  body            VARCHAR(1000) NOT NULL,
  via             VARCHAR(8)    NOT NULL,
  status          VARCHAR(10)   NOT NULL,
  created_at      DATETIME      NOT NULL,
  INDEX idx_message_drafts_conv (conversation_id, user_id, status, id),
  CONSTRAINT fk_message_drafts_conv FOREIGN KEY (conversation_id) REFERENCES conversations (id),
  CONSTRAINT fk_message_drafts_user FOREIGN KEY (user_id) REFERENCES users (id)
) DEFAULT CHARSET = utf8mb4`,
}

// EnsureLinkMatch は LinkMatch の列と表が無ければ作る（起動時に EnsureFeed の後に呼ぶ）。何回流しても同じ結果。
func EnsureLinkMatch(db *sql.DB) error {
	for _, q := range LinkMatchColumns {
		if _, err := db.Exec(q); err != nil && !isDuplicateColumn(err) {
			return fmt.Errorf("add linkmatch column: %w", err)
		}
	}
	for _, q := range LinkMatchDDL {
		if _, err := db.Exec(q); err != nil {
			return fmt.Errorf("create linkmatch tables: %w", err)
		}
	}
	return nil
}

func isDuplicateColumn(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == 1060
}

// encodeTags はタグを JSON の配列にする（< > & もそのまま。GET /feed?q= の LIKE で探せるように）。
func encodeTags(tags []string) (string, error) {
	if tags == nil {
		tags = []string{}
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(tags); err != nil {
		return "", fmt.Errorf("encode tags: %w", err)
	}
	return strings.TrimSpace(b.String()), nil
}

// decodeTags は tags 列を読む（読めなければ空）。
func decodeTags(s string) []string {
	out := []string{}
	if err := json.Unmarshal([]byte(s), &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

func inArgs(ids []string) (string, []any) {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return "(?" + strings.Repeat(", ?", len(ids)-1) + ")", args
}

// ---- 閲覧・いいね ----

func (d *LinkDao) PostStats(postIds []string, viewerId string) (map[string]model.PostStats, error) {
	out := map[string]model.PostStats{}
	if len(postIds) == 0 {
		return out, nil
	}
	in, args := inArgs(postIds)
	rows, err := d.DB.Query("SELECT p.id,"+
		" (SELECT COUNT(*) FROM feed_post_views v WHERE v.post_id = p.id),"+
		" (SELECT COUNT(*) FROM feed_post_likes l WHERE l.post_id = p.id),"+
		" EXISTS (SELECT 1 FROM feed_post_likes l WHERE l.post_id = p.id AND l.user_id = ?)"+
		" FROM feed_posts p WHERE p.id IN "+in, append([]any{viewerId}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("post stats: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var s model.PostStats
		if err := rows.Scan(&id, &s.ViewCount, &s.LikeCount, &s.Liked); err != nil {
			return nil, fmt.Errorf("scan post stats: %w", err)
		}
		out[id] = s
	}
	return out, rows.Err()
}

func (d *LinkDao) RecordPostView(postId, viewerId, day string) error {
	if _, err := d.DB.Exec("INSERT IGNORE INTO feed_post_views (post_id, viewer_id, day) VALUES (?, ?, ?)", postId, viewerId, day); err != nil {
		return fmt.Errorf("insert feed_post_view: %w", err)
	}
	return nil
}

func (d *LinkDao) LikePost(postId, userId string, at time.Time) error {
	if _, err := d.DB.Exec("INSERT IGNORE INTO feed_post_likes (post_id, user_id, created_at) VALUES (?, ?, ?)", postId, userId, at); err != nil {
		return fmt.Errorf("insert feed_post_like: %w", err)
	}
	return nil
}

func (d *LinkDao) UnlikePost(postId, userId string) error {
	if _, err := d.DB.Exec("DELETE FROM feed_post_likes WHERE post_id = ? AND user_id = ?", postId, userId); err != nil {
		return fmt.Errorf("delete feed_post_like: %w", err)
	}
	return nil
}

// ---- プロフィール ----

func (d *LinkDao) FindProfiles(userIds []string) (map[string]model.ProfileText, error) {
	out := map[string]model.ProfileText{}
	if len(userIds) == 0 {
		return out, nil
	}
	in, args := inArgs(userIds)
	rows, err := d.DB.Query("SELECT user_id, headline, bio FROM member_profiles WHERE user_id IN "+in, args...)
	if err != nil {
		return nil, fmt.Errorf("find profiles: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var p model.ProfileText
		if err := rows.Scan(&id, &p.Headline, &p.Bio); err != nil {
			return nil, fmt.Errorf("scan profile: %w", err)
		}
		out[id] = p
	}
	return out, rows.Err()
}

func (d *LinkDao) SaveProfile(userId string, p model.ProfileText, at time.Time) error {
	_, err := d.DB.Exec("INSERT INTO member_profiles (user_id, headline, bio, updated_at) VALUES (?, ?, ?, ?)"+
		" ON DUPLICATE KEY UPDATE headline = VALUES(headline), bio = VALUES(bio), updated_at = VALUES(updated_at)",
		userId, p.Headline, p.Bio, at)
	if err != nil {
		return fmt.Errorf("save profile: %w", err)
	}
	return nil
}

func (d *LinkDao) RecordProfileView(memberId, viewerId, day string) error {
	if _, err := d.DB.Exec("INSERT IGNORE INTO profile_views (member_id, viewer_id, day) VALUES (?, ?, ?)", memberId, viewerId, day); err != nil {
		return fmt.Errorf("insert profile_view: %w", err)
	}
	return nil
}

func (d *LinkDao) CountProfileViews(memberId, sinceDay string) (int, error) {
	var n int
	if err := d.DB.QueryRow("SELECT COUNT(*) FROM profile_views WHERE member_id = ? AND day >= ?", memberId, sinceDay).Scan(&n); err != nil {
		return 0, fmt.Errorf("count profile_views: %w", err)
	}
	return n, nil
}

// PitchStats は営業した数と、営業した商品を、その投稿者が実際に買った数。
func (d *LinkDao) PitchStats(userId string) (int, int, error) {
	var pitches, matched int
	err := d.DB.QueryRow("SELECT COUNT(*),"+
		" COALESCE(SUM(EXISTS (SELECT 1 FROM purchases pu WHERE pu.item_id = pt.item_id AND pu.buyer_id = p.author_id)), 0)"+
		" FROM feed_pitches pt JOIN feed_posts p ON p.id = pt.post_id WHERE pt.author_id = ?", userId).Scan(&pitches, &matched)
	if err != nil {
		return 0, 0, fmt.Errorf("pitch stats: %w", err)
	}
	return pitches, matched, nil
}

func (d *LinkDao) RatingStats(userId string) (int, int, error) {
	var sum, n int
	if err := d.DB.QueryRow("SELECT COALESCE(SUM(stars), 0), COUNT(*) FROM ratings WHERE ratee_id = ?", userId).Scan(&sum, &n); err != nil {
		return 0, 0, fmt.Errorf("rating stats: %w", err)
	}
	return sum, n, nil
}

// RecentTitles は売った商品・買った商品の名前（新しい順。非公開の商品は除く）。
func (d *LinkDao) RecentTitles(userId string, n int) ([]string, []string, error) {
	titles := func(q string) ([]string, error) {
		rows, err := d.DB.Query(q, userId, model.ModerationHidden, n)
		if err != nil {
			return nil, fmt.Errorf("recent titles: %w", err)
		}
		defer rows.Close()
		out := []string{}
		for rows.Next() {
			var t string
			if err := rows.Scan(&t); err != nil {
				return nil, fmt.Errorf("scan title: %w", err)
			}
			out = append(out, t)
		}
		return out, rows.Err()
	}
	sold, err := titles("SELECT i.title FROM purchases pu JOIN item i ON i.id = pu.item_id" +
		" WHERE i.seller_id = ? AND i.moderation_status <> ? ORDER BY pu.created_at DESC, pu.id DESC LIMIT ?")
	if err != nil {
		return nil, nil, err
	}
	bought, err := titles("SELECT i.title FROM purchases pu JOIN item i ON i.id = pu.item_id" +
		" WHERE pu.buyer_id = ? AND i.moderation_status <> ? ORDER BY pu.created_at DESC, pu.id DESC LIMIT ?")
	if err != nil {
		return nil, nil, err
	}
	return sold, bought, nil
}

// ---- 評価 ----

func (d *LinkDao) ItemBuyer(itemId string) (string, error) {
	var buyer string
	err := d.DB.QueryRow("SELECT buyer_id FROM purchases WHERE item_id = ?", itemId).Scan(&buyer)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("item buyer: %w", err)
	}
	return buyer, nil
}

func (d *LinkDao) InsertRating(r model.Rating) error {
	_, err := d.DB.Exec("INSERT INTO ratings (item_id, rater_id, ratee_id, stars, comment, created_at) VALUES (?, ?, ?, ?, ?, ?)",
		r.ItemId, r.RaterId, r.RateeId, r.Stars, r.Comment, r.CreatedAt)
	if isDuplicate(err) {
		return model.ErrAlreadyRated
	}
	if err != nil {
		return fmt.Errorf("insert rating: %w", err)
	}
	return nil
}

func (d *LinkDao) FindRating(itemId string) (model.Rating, error) {
	var r model.Rating
	err := d.DB.QueryRow("SELECT item_id, rater_id, ratee_id, stars, comment, created_at FROM ratings WHERE item_id = ?", itemId).
		Scan(&r.ItemId, &r.RaterId, &r.RateeId, &r.Stars, &r.Comment, &r.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Rating{}, model.ErrNotFound
	}
	if err != nil {
		return model.Rating{}, fmt.Errorf("find rating: %w", err)
	}
	return r, nil
}

// ---- つながり ----

const connSelect = "SELECT c.requester_id, c.addressee_id, c.status, c.created_at, c.accepted_at, r.display_name, a.display_name" +
	" FROM connections c JOIN users r ON r.id = c.requester_id JOIN users a ON a.id = c.addressee_id"

func (d *LinkDao) queryConnections(where string, args ...any) ([]model.Connection, error) {
	rows, err := d.DB.Query(connSelect+" WHERE "+where, args...)
	if err != nil {
		return nil, fmt.Errorf("list connections: %w", err)
	}
	defer rows.Close()
	out := []model.Connection{}
	for rows.Next() {
		var c model.Connection
		var acc sql.NullTime
		if err := rows.Scan(&c.RequesterId, &c.AddresseeId, &c.Status, &c.CreatedAt, &acc, &c.RequesterName, &c.AddresseeName); err != nil {
			return nil, fmt.Errorf("scan connection: %w", err)
		}
		if acc.Valid {
			t := acc.Time
			c.AcceptedAt = &t
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (d *LinkDao) FindConnections(a, b string) ([]model.Connection, error) {
	return d.queryConnections("(c.requester_id = ? AND c.addressee_id = ?) OR (c.requester_id = ? AND c.addressee_id = ?)", a, b, b, a)
}

func (d *LinkDao) InsertConnection(c model.Connection) error {
	_, err := d.DB.Exec("INSERT IGNORE INTO connections (requester_id, addressee_id, status, created_at, accepted_at) VALUES (?, ?, ?, ?, ?)",
		c.RequesterId, c.AddresseeId, c.Status, c.CreatedAt, c.AcceptedAt)
	if err != nil {
		return fmt.Errorf("insert connection: %w", err)
	}
	return nil
}

func (d *LinkDao) AcceptConnection(requesterId, addresseeId string, at time.Time) error {
	_, err := d.DB.Exec("UPDATE connections SET status = ?, accepted_at = ? WHERE requester_id = ? AND addressee_id = ? AND status = ?",
		model.ConnAccepted, at, requesterId, addresseeId, model.ConnPending)
	if err != nil {
		return fmt.Errorf("accept connection: %w", err)
	}
	return nil
}

func (d *LinkDao) DeleteConnection(a, b string) error {
	_, err := d.DB.Exec("DELETE FROM connections WHERE (requester_id = ? AND addressee_id = ?) OR (requester_id = ? AND addressee_id = ?)", a, b, b, a)
	if err != nil {
		return fmt.Errorf("delete connection: %w", err)
	}
	return nil
}

func (d *LinkDao) ListConnections(userId string) ([]model.Connection, error) {
	return d.queryConnections("c.requester_id = ? OR c.addressee_id = ?", userId, userId)
}

// ---- Muse の権限スイッチと行動ログ ----

func (d *LinkDao) AgentSettings(userId string) (model.AgentSettings, bool, error) {
	var s model.AgentSettings
	var at time.Time
	err := d.DB.QueryRow("SELECT allow_post, allow_pitch, allow_draft, daily_pitch_max, places, price_margin_pct, min_condition, ai_auto_pitch, updated_at"+
		" FROM agent_settings WHERE user_id = ?", userId).
		Scan(&s.AllowPost, &s.AllowPitch, &s.AllowDraft, &s.DailyPitchMax, &s.Places, &s.PriceMarginPct, &s.MinCondition, &s.AIAutoPitch, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return model.AgentSettings{}, false, nil
	}
	if err != nil {
		return model.AgentSettings{}, false, fmt.Errorf("agent settings: %w", err)
	}
	s.UpdatedAt = &at
	return s, true, nil
}

func (d *LinkDao) SaveAgentSettings(userId string, s model.AgentSettings) error {
	at := time.Now().Truncate(time.Second)
	if s.UpdatedAt != nil {
		at = *s.UpdatedAt
	}
	_, err := d.DB.Exec("INSERT INTO agent_settings (user_id, allow_post, allow_pitch, allow_draft, daily_pitch_max, places, price_margin_pct, min_condition, ai_auto_pitch, updated_at)"+
		" VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON DUPLICATE KEY UPDATE allow_post = VALUES(allow_post), allow_pitch = VALUES(allow_pitch),"+
		" allow_draft = VALUES(allow_draft), daily_pitch_max = VALUES(daily_pitch_max), places = VALUES(places),"+
		" price_margin_pct = VALUES(price_margin_pct), min_condition = VALUES(min_condition), ai_auto_pitch = VALUES(ai_auto_pitch), updated_at = VALUES(updated_at)",
		userId, s.AllowPost, s.AllowPitch, s.AllowDraft, s.DailyPitchMax, s.Places, s.PriceMarginPct, s.MinCondition, s.AIAutoPitch, at)
	if err != nil {
		return fmt.Errorf("save agent settings: %w", err)
	}
	return nil
}

func (d *LinkDao) InsertAgentLog(l model.AgentLog) error {
	actor := l.Actor
	if actor == "" {
		actor = model.ActorMuse
	}
	_, err := d.DB.Exec("INSERT INTO agent_logs (id, user_id, actor, action, summary, target_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
		l.Id, l.UserId, actor, l.Action, l.Summary, l.TargetId, l.CreatedAt)
	if err != nil {
		return fmt.Errorf("insert agent_log: %w", err)
	}
	return nil
}

func (d *LinkDao) ListAgentLogs(userId string, limit int) ([]model.AgentLog, error) {
	rows, err := d.DB.Query("SELECT id, user_id, actor, action, summary, target_id, created_at FROM agent_logs WHERE user_id = ? ORDER BY id DESC LIMIT ?", userId, limit)
	if err != nil {
		return nil, fmt.Errorf("list agent_logs: %w", err)
	}
	defer rows.Close()
	out := []model.AgentLog{}
	for rows.Next() {
		var l model.AgentLog
		if err := rows.Scan(&l.Id, &l.UserId, &l.Actor, &l.Action, &l.Summary, &l.TargetId, &l.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan agent_log: %w", err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ---- 返信の下書き ----

const draftCols = "id, conversation_id, user_id, body, via, status, created_at"

func scanDraft(s scanner) (model.Draft, error) {
	var d model.Draft
	err := s.Scan(&d.Id, &d.ConversationId, &d.UserId, &d.Body, &d.Via, &d.Status, &d.CreatedAt)
	return d, err
}

func (d *LinkDao) InsertDraft(dr model.Draft) error {
	_, err := d.DB.Exec("INSERT INTO message_drafts ("+draftCols+") VALUES (?, ?, ?, ?, ?, ?, ?)",
		dr.Id, dr.ConversationId, dr.UserId, dr.Body, dr.Via, dr.Status, dr.CreatedAt)
	if err != nil {
		return fmt.Errorf("insert draft: %w", err)
	}
	return nil
}

func (d *LinkDao) ListOpenDrafts(conversationId, userId string) ([]model.Draft, error) {
	rows, err := d.DB.Query("SELECT "+draftCols+" FROM message_drafts WHERE conversation_id = ? AND user_id = ? AND status = ? ORDER BY id DESC",
		conversationId, userId, model.DraftOpen)
	if err != nil {
		return nil, fmt.Errorf("list drafts: %w", err)
	}
	defer rows.Close()
	out := []model.Draft{}
	for rows.Next() {
		dr, err := scanDraft(rows)
		if err != nil {
			return nil, fmt.Errorf("scan draft: %w", err)
		}
		out = append(out, dr)
	}
	return out, rows.Err()
}

func (d *LinkDao) FindDraft(id string) (model.Draft, error) {
	dr, err := scanDraft(d.DB.QueryRow("SELECT "+draftCols+" FROM message_drafts WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return model.Draft{}, model.ErrNotFound
	}
	if err != nil {
		return model.Draft{}, fmt.Errorf("find draft: %w", err)
	}
	return dr, nil
}

func (d *LinkDao) SetDraftStatus(id, from, to string) (bool, error) {
	res, err := d.DB.Exec("UPDATE message_drafts SET status = ? WHERE id = ? AND status = ?", to, id, from)
	if err != nil {
		return false, fmt.Errorf("update draft: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("update draft: %w", err)
	}
	return n > 0, nil
}

// TrimOpenDrafts は新しい方から keep 件を残し、それより古い開いている下書きを discarded にする。
func (d *LinkDao) TrimOpenDrafts(conversationId, userId string, keep int) error {
	open, err := d.ListOpenDrafts(conversationId, userId)
	if err != nil {
		return err
	}
	for i := keep; i < len(open); i++ {
		if _, err := d.SetDraftStatus(open[i].Id, model.DraftOpen, model.DraftDiscarded); err != nil {
			return err
		}
	}
	return nil
}

func (d *LinkDao) LatestMessages(conversationId string, n int) ([]model.Message, error) {
	rows, err := d.DB.Query("SELECT id, sender_id, body, created_at FROM"+
		" (SELECT id, sender_id, body, created_at FROM messages WHERE conversation_id = ? ORDER BY id DESC LIMIT ?) t ORDER BY id",
		conversationId, n)
	if err != nil {
		return nil, fmt.Errorf("latest messages: %w", err)
	}
	defer rows.Close()
	out := []model.Message{}
	for rows.Next() {
		var m model.Message
		if err := rows.Scan(&m.Id, &m.SenderId, &m.Body, &m.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan message: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
