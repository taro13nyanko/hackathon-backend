package dao

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"

	"hackathon-backend/model"
	"hackathon-backend/usecase"
)

// AICallDao は AI の呼び出し回数を ai_calls 表に記録して数える（sql/010_ai_calls.sql）。
// DB で数えるので、Cloud Run のインスタンスが増えても・入れ替わっても、1人あたりの上限は変わらない。
type AICallDao struct {
	DB *sql.DB
}

var _ usecase.CallQuota = (*AICallDao)(nil)

// aiCallsKeep は記録を残す長さ。1日の上限を数えるのに足りる分だけ残し、古い記録はその人が次に使うときに消す。
const aiCallsKeep = 48 * time.Hour

// AICallsDDL は ai_calls 表を作る SQL（sql/010_ai_calls.sql と同じ）。
const AICallsDDL = `CREATE TABLE IF NOT EXISTS ai_calls (
  id         BIGINT      NOT NULL AUTO_INCREMENT PRIMARY KEY,
  user_id    CHAR(26)    NOT NULL,
  kind       VARCHAR(16) NOT NULL,
  created_at DATETIME    NOT NULL,
  INDEX idx_ai_calls_user (user_id, kind, created_at),
  CONSTRAINT fk_ai_calls_user FOREIGN KEY (user_id) REFERENCES users (id)
) DEFAULT CHARSET = utf8mb4`

// EnsureAICalls は ai_calls 表が無ければ作る（起動時に呼ぶ。SQL を流し忘れても模型づくりが止まらないように）。
func EnsureAICalls(db *sql.DB) error {
	if _, err := db.Exec(AICallsDDL); err != nil {
		return fmt.Errorf("create ai_calls: %w", err)
	}
	return nil
}

// Take は userId の kind の呼び出しが windows のどれも超えないなら1回と記録して true を返す。
//
// 同じ人の要求が同時に来ても数え漏れが無いよう、1つのトランザクションの中で、その人の users の行をロック
// （SELECT … FOR UPDATE）してから数えて記録する。
// 分離レベルは READ COMMITTED にする。既定の REPEATABLE READ だと、DELETE が ai_calls の索引にギャップロックを取り、
// 別々の人が同時に INSERT したときにデッドロックになることがある（READ COMMITTED はギャップロックを取らない）。
// 念のため、デッドロック（1213）・ロック待ちの時間切れ（1205）は1回だけやり直す。
func (d *AICallDao) Take(userId, kind string, now time.Time, windows []usecase.CallWindow) (bool, error) {
	ok, err := d.take(userId, kind, now, windows)
	if isRetryable(err) {
		ok, err = d.take(userId, kind, now, windows)
	}
	return ok, err
}

// isRetryable は MySQL のデッドロック（1213）かロック待ちの時間切れ（1205）か。
func isRetryable(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && (me.Number == 1213 || me.Number == 1205)
}

func (d *AICallDao) take(userId, kind string, now time.Time, windows []usecase.CallWindow) (bool, error) {
	tx, err := d.DB.BeginTx(context.Background(), &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return false, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback() // Commit した後は何もしない

	var id string
	err = tx.QueryRow("SELECT id FROM users WHERE id = ? FOR UPDATE", userId).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, model.ErrNotFound
	}
	if err != nil {
		return false, fmt.Errorf("lock user: %w", err)
	}
	if _, err := tx.Exec("DELETE FROM ai_calls WHERE user_id = ? AND created_at < ?", userId, now.Add(-aiCallsKeep)); err != nil {
		return false, fmt.Errorf("delete old ai_calls: %w", err)
	}
	for _, w := range windows {
		var n int
		err := tx.QueryRow("SELECT COUNT(*) FROM ai_calls WHERE user_id = ? AND kind = ? AND created_at > ?",
			userId, kind, now.Add(-w.Window)).Scan(&n)
		if err != nil {
			return false, fmt.Errorf("count ai_calls: %w", err)
		}
		if n >= w.Max {
			return false, nil // 記録しない（超えた分は数えない）
		}
	}
	if _, err := tx.Exec("INSERT INTO ai_calls (user_id, kind, created_at) VALUES (?, ?, ?)", userId, kind, now); err != nil {
		return false, fmt.Errorf("insert ai_call: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit: %w", err)
	}
	return true, nil
}
