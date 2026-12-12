-- アバター画像（2026-12-12）。images の ID を入れる。NULL なら画面は頭文字の丸。
-- 起動時に dao.EnsureLinkMatch が同じ列を足すので、流し忘れても動く。
ALTER TABLE users ADD COLUMN avatar_image_id CHAR(26) NULL;
