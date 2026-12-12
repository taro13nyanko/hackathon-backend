package dao

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/go-sql-driver/mysql"

	"hackathon-backend/model"
	"hackathon-backend/usecase"
)

// AI 営業担当（sql/013_ai_agent.sql）。FeedDao に足す。

var _ usecase.AISalesStore = (*FeedDao)(nil)

// AIAgentColumns は既存の表に足す列と索引（sql/013_ai_agent.sql と同じ。ai_auto_pitch の既定値だけは Go の定数から作る）。
// もうあれば 1060（Duplicate column）・1061（Duplicate key name）を無視する。
var AIAgentColumns = []string{
	"ALTER TABLE agent_settings ADD COLUMN ai_auto_pitch BOOLEAN NOT NULL DEFAULT " + sqlBool(usecase.AIAutoPitchDefault),
	"ALTER TABLE agent_logs ADD COLUMN actor VARCHAR(8) NOT NULL DEFAULT '" + model.ActorMuse + "'",
	"ALTER TABLE feed_posts ADD COLUMN ai_matched_at DATETIME NULL",
	"ALTER TABLE feed_pitches ADD INDEX idx_feed_pitches_author_via (author_id, via, created_at)",
	// AI 営業担当は1投稿に1出品者1件まで。同時に走っても DB が止める（via=ai 以外の行は NULL なので数えない）
	"ALTER TABLE feed_pitches ADD COLUMN ai_author_id CHAR(26) GENERATED ALWAYS AS (IF(via = '" + model.ViaAI + "', author_id, NULL)) STORED",
	"ALTER TABLE feed_pitches ADD UNIQUE KEY uq_feed_pitches_post_ai_author (post_id, ai_author_id)",
}

func sqlBool(b bool) string {
	if b {
		return "TRUE"
	}
	return "FALSE"
}

// EnsureAIAgent は AI 営業担当の列が無ければ足す（起動時に EnsureLinkMatch の後に呼ぶ）。何回流しても同じ結果。
func EnsureAIAgent(db *sql.DB) error {
	for _, q := range AIAgentColumns {
		_, err := db.Exec(q)
		if err != nil && isDuplicate(err) {
			// 既に同じ出品者の via=ai の営業が2件ある投稿があると UNIQUE を足せない。起動は止めずにログだけ
			log.Printf("warn: add ai agent unique key skipped (duplicate rows), %v", err)
			continue
		}
		if err != nil && !isDuplicateColumn(err) && !isDuplicateKeyName(err) {
			return fmt.Errorf("add ai agent column: %w", err)
		}
	}
	return nil
}

func isDuplicateKeyName(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == 1061
}

// ClaimAIMatch は投稿に「AI が営業しに行った」と印を付ける。まだ付いていなかったときだけ true（同時に来ても1回だけ）。
func (d *FeedDao) ClaimAIMatch(postId string, at time.Time) (bool, error) {
	res, err := d.DB.Exec("UPDATE feed_posts SET ai_matched_at = ? WHERE id = ? AND ai_matched_at IS NULL", at, postId)
	if err != nil {
		return false, fmt.Errorf("claim ai match: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("claim ai match: %w", err)
	}
	return n == 1, nil
}

// ReleaseAIMatch は印を外す（Gemini が失敗したとき、もう一度できるように）。
func (d *FeedDao) ReleaseAIMatch(postId string) error {
	if _, err := d.DB.Exec("UPDATE feed_posts SET ai_matched_at = NULL WHERE id = ?", postId); err != nil {
		return fmt.Errorf("release ai match: %w", err)
	}
	return nil
}

// CountAIPitches は userId が since より後に AI 営業担当（via=ai）で付けた営業の数。
func (d *FeedDao) CountAIPitches(userId string, since time.Time) (int, error) {
	var n int
	err := d.DB.QueryRow("SELECT COUNT(*) FROM feed_pitches WHERE author_id = ? AND via = ? AND created_at > ?",
		userId, model.ViaAI, since).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count ai pitches: %w", err)
	}
	return n, nil
}

// ListAIPitchItems は AI 自動営業がオンの出品者の、出品中・公開中の商品（excludeSellerId 以外、新しい順に limit 件まで）。
// 一覧の FindAll（新しい 100 件、売れた商品・見本も含む）を使うと、古い出品中の商品が候補に入らないので専用に引く。
// agent_settings の行が無い人は usecase.AIAutoPitchDefault。
func (d *FeedDao) ListAIPitchItems(excludeSellerId string, limit int) ([]model.Item, error) {
	if limit <= 0 || limit > usecase.AIMatchItemsMax {
		limit = usecase.AIMatchItemsMax
	}
	q := itemSelect + " LEFT JOIN agent_settings s ON s.user_id = i.seller_id" +
		" WHERE " + itemPublic + " AND i.status = ? AND i.seller_id IS NOT NULL AND i.seller_id <> ?" +
		" AND COALESCE(s.ai_auto_pitch, " + sqlBool(usecase.AIAutoPitchDefault) + ")" +
		" ORDER BY i.created_at DESC, i.id DESC LIMIT ?"
	items, err := (&ItemDao{DB: d.DB}).queryItems(q, "", model.ItemOnSale, excludeSellerId, limit)
	if err != nil {
		return nil, fmt.Errorf("list ai pitch items: %w", err)
	}
	return items, nil
}
