-- LinkMatch の追加（2026-12-12、API追加仕様_2026-12-12）：投稿の受け渡し場所・予算・タグ、閲覧数・いいね、
-- プロフィール（一言・自己紹介・閲覧数）、評価★、つながり、Muse の権限スイッチと行動ログ、返信の下書き。
-- アプリは起動時にも同じものを流す（dao.EnsureLinkMatch。列の追加は「Duplicate column」1060 を無視するので何回でもよい）。
-- 手で流す場合はこのファイルを Cloud SQL Studio で実行する。ALTER TABLE は2回目に 1060 で止まるので、
-- 列がもうあるときは ALTER の行を飛ばして CREATE TABLE だけ流す。

-- 投稿・営業の追加項目（tags は JSON の文字列の配列）
ALTER TABLE feed_posts ADD COLUMN place VARCHAR(50) NOT NULL DEFAULT '';
ALTER TABLE feed_posts ADD COLUMN budget INT NOT NULL DEFAULT 0;
ALTER TABLE feed_posts ADD COLUMN tags VARCHAR(1000) NOT NULL DEFAULT '[]';
ALTER TABLE feed_pitches ADD COLUMN place VARCHAR(50) NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS feed_post_views (
  post_id   CHAR(26) NOT NULL,
  viewer_id CHAR(26) NOT NULL,
  day       DATE     NOT NULL,
  PRIMARY KEY (post_id, viewer_id, day),
  CONSTRAINT fk_feed_post_views_post FOREIGN KEY (post_id) REFERENCES feed_posts (id),
  CONSTRAINT fk_feed_post_views_viewer FOREIGN KEY (viewer_id) REFERENCES users (id)
) DEFAULT CHARSET = utf8mb4;

CREATE TABLE IF NOT EXISTS feed_post_likes (
  post_id    CHAR(26) NOT NULL,
  user_id    CHAR(26) NOT NULL,
  created_at DATETIME NOT NULL,
  PRIMARY KEY (post_id, user_id),
  INDEX idx_feed_post_likes_user (user_id),
  CONSTRAINT fk_feed_post_likes_post FOREIGN KEY (post_id) REFERENCES feed_posts (id),
  CONSTRAINT fk_feed_post_likes_user FOREIGN KEY (user_id) REFERENCES users (id)
) DEFAULT CHARSET = utf8mb4;

CREATE TABLE IF NOT EXISTS member_profiles (
  user_id    CHAR(26)     NOT NULL PRIMARY KEY,
  headline   VARCHAR(100) NOT NULL DEFAULT '',
  bio        VARCHAR(300) NOT NULL DEFAULT '',
  updated_at DATETIME     NOT NULL,
  CONSTRAINT fk_member_profiles_user FOREIGN KEY (user_id) REFERENCES users (id)
) DEFAULT CHARSET = utf8mb4;

CREATE TABLE IF NOT EXISTS profile_views (
  member_id CHAR(26) NOT NULL,
  viewer_id CHAR(26) NOT NULL,
  day       DATE     NOT NULL,
  PRIMARY KEY (member_id, viewer_id, day),
  INDEX idx_profile_views_day (member_id, day),
  CONSTRAINT fk_profile_views_member FOREIGN KEY (member_id) REFERENCES users (id),
  CONSTRAINT fk_profile_views_viewer FOREIGN KEY (viewer_id) REFERENCES users (id)
) DEFAULT CHARSET = utf8mb4;

CREATE TABLE IF NOT EXISTS ratings (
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
) DEFAULT CHARSET = utf8mb4;

CREATE TABLE IF NOT EXISTS connections (
  requester_id CHAR(26)   NOT NULL,
  addressee_id CHAR(26)   NOT NULL,
  status       VARCHAR(8) NOT NULL,
  created_at   DATETIME   NOT NULL,
  accepted_at  DATETIME   NULL,
  PRIMARY KEY (requester_id, addressee_id),
  INDEX idx_connections_addressee (addressee_id),
  CONSTRAINT fk_connections_requester FOREIGN KEY (requester_id) REFERENCES users (id),
  CONSTRAINT fk_connections_addressee FOREIGN KEY (addressee_id) REFERENCES users (id)
) DEFAULT CHARSET = utf8mb4;

CREATE TABLE IF NOT EXISTS agent_settings (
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
) DEFAULT CHARSET = utf8mb4;

CREATE TABLE IF NOT EXISTS agent_logs (
  id         CHAR(26)     NOT NULL PRIMARY KEY,
  user_id    CHAR(26)     NOT NULL,
  action     VARCHAR(8)   NOT NULL,
  summary    VARCHAR(200) NOT NULL,
  target_id  CHAR(26)     NOT NULL DEFAULT '',
  created_at DATETIME     NOT NULL,
  INDEX idx_agent_logs_user (user_id, id),
  CONSTRAINT fk_agent_logs_user FOREIGN KEY (user_id) REFERENCES users (id)
) DEFAULT CHARSET = utf8mb4;

CREATE TABLE IF NOT EXISTS message_drafts (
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
) DEFAULT CHARSET = utf8mb4;

