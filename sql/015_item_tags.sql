-- 出品のタグ（2026-12-12）。AI がメルカリのカテゴリから選ぶ。JSON の配列、無ければ NULL。
-- 起動時に dao.EnsureLinkMatch が同じ列を足すので、流し忘れても動く。
ALTER TABLE item ADD COLUMN tags VARCHAR(1000) NULL;
