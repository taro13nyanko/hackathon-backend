-- 写真を AI が描いたか（2026-12-12）。出品者が写真を付けなかった商品に、Gemini が商品の写真を作る。
-- 1 なら画面で「AI 生成」と出す（本物の写真と見分けられるように）。
-- 起動時に dao.EnsureLinkMatch が同じ列を足すので、流し忘れても動く。
ALTER TABLE item ADD COLUMN photo_ai TINYINT(1) NOT NULL DEFAULT 0;
