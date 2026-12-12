-- AI 営業担当（2026-12-12、AI営業担当_設計_2026-12-12）：アプリに組み込まれた Gemini が出品者の代わりに営業する。
-- アプリは起動時にも同じものを流す（dao.EnsureAIAgent。「Duplicate column」1060 は無視するので何回でもよい）。
-- 手で流す場合は Cloud SQL Studio で実行する（列がもうあれば 1060 で止まるので、その行は飛ばす）。

-- AI 自動営業のオン／オフ（既定は usecase.AIAutoPitchDefault。行が無い人は Go の既定値を使う）
ALTER TABLE agent_settings ADD COLUMN ai_auto_pitch BOOLEAN NOT NULL DEFAULT FALSE;

-- 行動ログのだれが動いたか（muse / ai）
ALTER TABLE agent_logs ADD COLUMN actor VARCHAR(8) NOT NULL DEFAULT 'muse';

-- 欲しいものの投稿に AI 営業担当が営業しに行った時刻（1投稿1回。NULL ならまだ）
ALTER TABLE feed_posts ADD COLUMN ai_matched_at DATETIME NULL;

-- 「今日 AI が営業した数」を数えるための索引
ALTER TABLE feed_pitches ADD INDEX idx_feed_pitches_author_via (author_id, via, created_at);
