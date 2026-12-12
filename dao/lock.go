package dao

import (
	"context"
	"database/sql"
	"fmt"
)

// TryLock は MySQL の名前つきロック（GET_LOCK）を待たずに取る。取れたら true と、外す関数を返す。
// Cloud Run が何台起動しても、起動時の作業（AI の写真をまとめて描く など）を1台だけにやらせるために使う。
// ロックは接続に結びつくので、外すまで専用の接続を持ち続ける。
func TryLock(ctx context.Context, db *sql.DB, name string) (bool, func(), error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return false, nil, fmt.Errorf("db.Conn: %w", err)
	}
	var got sql.NullInt64
	if err := conn.QueryRowContext(ctx, "SELECT GET_LOCK(?, 0)", name).Scan(&got); err != nil {
		conn.Close()
		return false, nil, fmt.Errorf("GET_LOCK: %w", err)
	}
	if !got.Valid || got.Int64 != 1 {
		conn.Close()
		return false, nil, nil
	}
	release := func() {
		_, _ = conn.ExecContext(context.Background(), "SELECT RELEASE_LOCK(?)", name)
		conn.Close()
	}
	return true, release, nil
}
