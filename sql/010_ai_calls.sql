-- AI の呼び出し回数の記録（模型づくり POST /figures の回数制限を DB で数える）。
-- サーバーのメモリで数えると、Cloud Run のインスタンスごとに別々に数えてしまい、上限が効かなかった（2026-12-09 の侵入テスト）。
-- アプリは起動時にも CREATE TABLE IF NOT EXISTS を流す（dao.EnsureAICalls）。手で流す場合はこのファイルを Cloud SQL Studio で実行する。
CREATE TABLE IF NOT EXISTS ai_calls (
  id         BIGINT      NOT NULL AUTO_INCREMENT PRIMARY KEY,
  user_id    CHAR(26)    NOT NULL,              -- 呼んだ人（users.id）
  kind       VARCHAR(16) NOT NULL,              -- 何の呼び出しか（figure）
  created_at DATETIME    NOT NULL,
  INDEX idx_ai_calls_user (user_id, kind, created_at),
  CONSTRAINT fk_ai_calls_user FOREIGN KEY (user_id) REFERENCES users (id)
) DEFAULT CHARSET = utf8mb4;
