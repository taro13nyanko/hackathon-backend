-- 営業フィード（LinkedIn 風の新サービス、2026-12-12）：投稿・営業・AI エージェント（Muse）用トークン。
-- アプリは起動時にも CREATE TABLE IF NOT EXISTS を流す（dao.EnsureFeed）。手で流す場合はこのファイルを Cloud SQL Studio で実行する。
-- トークンはハッシュ（SHA-256）だけを保存する。

CREATE TABLE IF NOT EXISTS feed_posts (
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
) DEFAULT CHARSET = utf8mb4;

CREATE TABLE IF NOT EXISTS feed_pitches (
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
) DEFAULT CHARSET = utf8mb4;

CREATE TABLE IF NOT EXISTS agent_tokens (
  user_id      CHAR(26) NOT NULL PRIMARY KEY,
  token_hash   CHAR(64) NOT NULL UNIQUE,
  created_at   DATETIME NOT NULL,
  last_used_at DATETIME NULL,
  CONSTRAINT fk_agent_tokens_user FOREIGN KEY (user_id) REFERENCES users (id)
) DEFAULT CHARSET = utf8mb4;
