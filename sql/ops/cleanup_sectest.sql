-- 侵入テスト（2026-12-09）で作ったテスト用アカウントと、その商品・メッセージなどを消す（1回だけ使う）。
--
-- これはマイグレーションではない（sql/00N_*.sql と違い、デプロイ前に流す必要は無い）。
-- DB に入れる人（管理者）だけが Cloud SQL Studio で流す。アプリからは消せない。
--
-- 手順
--   1. 「1. 対象を決める」を流す。表示名に sectest を含む人が自動で入る。
--      表示名で拾えない人は、Firebase の UID を下の INSERT に足す（Firebase コンソール → Authentication → ユーザー で、
--      メール sectest.… の行の「ユーザー UID」をコピー）。
--   2. 「2. 確かめる」を流し、件数と中身が思ったとおりか見る（ここまでは何も消さない）。
--   3. 「3. 消す」を流す。
--   4. Firebase コンソールで、同じ sectest.… のアカウントを削除する（これは DB からはできない）。
--      削除したアカウントのトークンは、アプリ側の失効の確認で 401 になる。

-- ========== 1. 対象を決める ==========
DROP TABLE IF EXISTS _cleanup_users;
DROP TABLE IF EXISTS _cleanup_items;
DROP TABLE IF EXISTS _cleanup_convs;
DROP TABLE IF EXISTS _cleanup_images;
CREATE TABLE _cleanup_users  (id CHAR(26) NOT NULL PRIMARY KEY);
CREATE TABLE _cleanup_items  (id CHAR(26) NOT NULL PRIMARY KEY);
CREATE TABLE _cleanup_convs  (id CHAR(26) NOT NULL PRIMARY KEY);
CREATE TABLE _cleanup_images (id CHAR(26) NOT NULL PRIMARY KEY);

-- 表示名に sectest を含む人
INSERT IGNORE INTO _cleanup_users (id)
SELECT id FROM users WHERE display_name LIKE '%sectest%' AND role <> 'admin';

-- 表示名で拾えない人は、Firebase の UID をここに並べる（例の行をコピーして増やす）
-- INSERT IGNORE INTO _cleanup_users (id) SELECT id FROM users WHERE role <> 'admin' AND firebase_uid IN (
--   'ここにUID1',
--   'ここにUID2'
-- );

-- その人たちの商品と、商品名に sectest を含む商品
INSERT IGNORE INTO _cleanup_items (id) SELECT id FROM item WHERE seller_id IN (SELECT id FROM _cleanup_users);
INSERT IGNORE INTO _cleanup_items (id) SELECT id FROM item WHERE title LIKE '%sectest%';

-- その商品へのやりとりと、その人たちが買い手のやりとり
INSERT IGNORE INTO _cleanup_convs (id) SELECT id FROM conversations WHERE item_id IN (SELECT id FROM _cleanup_items);
INSERT IGNORE INTO _cleanup_convs (id) SELECT id FROM conversations WHERE buyer_id IN (SELECT id FROM _cleanup_users);

-- その人たちが上げた画像
INSERT IGNORE INTO _cleanup_images (id) SELECT id FROM images WHERE owner_id IN (SELECT id FROM _cleanup_users);

-- ========== 2. 確かめる（何も消さない） ==========
SELECT u.id, u.firebase_uid, u.display_name, u.role, u.created_at FROM users u JOIN _cleanup_users c ON c.id = u.id ORDER BY u.created_at;
SELECT i.id, i.title, i.status, i.seller_id, i.created_at FROM item i JOIN _cleanup_items c ON c.id = i.id ORDER BY i.created_at;
SELECT
  (SELECT COUNT(*) FROM _cleanup_users)  AS users,
  (SELECT COUNT(*) FROM _cleanup_items)  AS items,
  (SELECT COUNT(*) FROM _cleanup_convs)  AS conversations,
  (SELECT COUNT(*) FROM _cleanup_images) AS images,
  (SELECT COUNT(*) FROM messages  WHERE conversation_id IN (SELECT id FROM _cleanup_convs)) AS messages,
  (SELECT COUNT(*) FROM purchases WHERE item_id IN (SELECT id FROM _cleanup_items))   AS purchases_of_items,
  (SELECT COUNT(*) FROM purchases WHERE buyer_id IN (SELECT id FROM _cleanup_users))  AS purchases_by_users,
  (SELECT COUNT(*) FROM feed_posts WHERE author_id IN (SELECT id FROM _cleanup_users) OR item_id IN (SELECT id FROM _cleanup_items)) AS feed_posts,
  (SELECT COUNT(*) FROM feed_pitches WHERE author_id IN (SELECT id FROM _cleanup_users) OR item_id IN (SELECT id FROM _cleanup_items)) AS feed_pitches,
  (SELECT COUNT(*) FROM agent_tokens WHERE user_id IN (SELECT id FROM _cleanup_users)) AS agent_tokens,
  (SELECT COUNT(*) FROM message_drafts WHERE user_id IN (SELECT id FROM _cleanup_users) OR conversation_id IN (SELECT id FROM _cleanup_convs)) AS message_drafts,
  (SELECT COUNT(*) FROM ratings WHERE rater_id IN (SELECT id FROM _cleanup_users) OR ratee_id IN (SELECT id FROM _cleanup_users) OR item_id IN (SELECT id FROM _cleanup_items)) AS ratings,
  (SELECT COUNT(*) FROM connections WHERE requester_id IN (SELECT id FROM _cleanup_users) OR addressee_id IN (SELECT id FROM _cleanup_users)) AS connections,
  (SELECT COUNT(*) FROM agent_logs WHERE user_id IN (SELECT id FROM _cleanup_users)) AS agent_logs;
-- テスト用の人が「本物の商品」を買っていた場合、その商品は 3. で販売中に戻る（下の一覧）。
-- has_figure=1 の商品は模型が保存されている。テスト用の人が保存した模型なら、3. の後に Studio で
--   UPDATE item SET figure_json = NULL, figure_caption = '' WHERE id = '…';
-- を流して外す（出品者が保存した模型かもしれないので、自動では消さない）。
SELECT i.id, i.title, (i.figure_json IS NOT NULL) AS has_figure FROM purchases p JOIN item i ON i.id = p.item_id
WHERE p.buyer_id IN (SELECT id FROM _cleanup_users) AND i.id NOT IN (SELECT id FROM _cleanup_items);

-- ========== 3. 消す ==========
-- 外部キーの順（読んだ印 → 下書き → メッセージ → やりとり → いいね・箱庭・購入 → 営業フィード → 商品 → 画像 → 呼び出し記録 → 人）
-- 途中で止まったら何も消えていない状態に戻るよう、1つのトランザクションで流す（エラーが出たら ROLLBACK; を流す）
START TRANSACTION;
DELETE FROM conversation_reads WHERE conversation_id IN (SELECT id FROM _cleanup_convs);
DELETE FROM conversation_reads WHERE user_id IN (SELECT id FROM _cleanup_users);
-- 返信の下書き（sql/012_linkmatch.sql）：やりとりより先に消す
DELETE FROM message_drafts WHERE conversation_id IN (SELECT id FROM _cleanup_convs);
DELETE FROM message_drafts WHERE user_id IN (SELECT id FROM _cleanup_users);
DELETE FROM messages WHERE conversation_id IN (SELECT id FROM _cleanup_convs);
DELETE FROM messages WHERE sender_id IN (SELECT id FROM _cleanup_users);
DELETE FROM conversations WHERE id IN (SELECT id FROM _cleanup_convs);
DELETE FROM likes WHERE user_id IN (SELECT id FROM _cleanup_users);
DELETE FROM likes WHERE item_id IN (SELECT id FROM _cleanup_items);
DELETE FROM garden_spots WHERE user_id IN (SELECT id FROM _cleanup_users);
DELETE FROM garden_spots WHERE item_id IN (SELECT id FROM _cleanup_items);
-- テスト用の人が買った本物の商品は、販売中に戻す
UPDATE item SET status = 'on_sale'
WHERE id IN (SELECT item_id FROM purchases WHERE buyer_id IN (SELECT id FROM _cleanup_users))
  AND id NOT IN (SELECT id FROM _cleanup_items);
DELETE FROM purchases WHERE item_id IN (SELECT id FROM _cleanup_items);
DELETE FROM purchases WHERE buyer_id IN (SELECT id FROM _cleanup_users);
-- テスト用の人が本物の商品に保存した模型は外す（画像を消すため）
UPDATE item SET figure_image_id = NULL, figure_caption = '', figure_json = NULL
WHERE figure_image_id IN (SELECT id FROM _cleanup_images) AND id NOT IN (SELECT id FROM _cleanup_items);
-- 営業フィード（sql/011_feed.sql）：テスト用の人の営業・投稿・Muse 用トークンと、テスト用の商品を使った営業・投稿。
-- 消す投稿に付いた営業（本物の人の営業でも）を先に消す
-- 閲覧・いいね（sql/012_linkmatch.sql）：テスト用の人の分と、消す投稿に付いた分
DELETE FROM feed_post_views WHERE viewer_id IN (SELECT id FROM _cleanup_users)
  OR post_id IN (SELECT id FROM feed_posts WHERE author_id IN (SELECT id FROM _cleanup_users) OR item_id IN (SELECT id FROM _cleanup_items));
DELETE FROM feed_post_likes WHERE user_id IN (SELECT id FROM _cleanup_users)
  OR post_id IN (SELECT id FROM feed_posts WHERE author_id IN (SELECT id FROM _cleanup_users) OR item_id IN (SELECT id FROM _cleanup_items));
DELETE FROM feed_pitches WHERE author_id IN (SELECT id FROM _cleanup_users)
  OR item_id IN (SELECT id FROM _cleanup_items)
  OR post_id IN (SELECT id FROM feed_posts WHERE author_id IN (SELECT id FROM _cleanup_users) OR item_id IN (SELECT id FROM _cleanup_items));
DELETE FROM feed_posts WHERE author_id IN (SELECT id FROM _cleanup_users) OR item_id IN (SELECT id FROM _cleanup_items);
DELETE FROM agent_tokens WHERE user_id IN (SELECT id FROM _cleanup_users);
-- LinkMatch（sql/012_linkmatch.sql）：評価（テスト用の人が付けた・受けた・テスト用の商品の）、プロフィール・閲覧、つながり、Muse の設定とログ
DELETE FROM ratings WHERE rater_id IN (SELECT id FROM _cleanup_users) OR ratee_id IN (SELECT id FROM _cleanup_users)
  OR item_id IN (SELECT id FROM _cleanup_items);
DELETE FROM member_profiles WHERE user_id IN (SELECT id FROM _cleanup_users);
DELETE FROM profile_views WHERE member_id IN (SELECT id FROM _cleanup_users) OR viewer_id IN (SELECT id FROM _cleanup_users);
DELETE FROM connections WHERE requester_id IN (SELECT id FROM _cleanup_users) OR addressee_id IN (SELECT id FROM _cleanup_users);
DELETE FROM agent_settings WHERE user_id IN (SELECT id FROM _cleanup_users);
DELETE FROM agent_logs WHERE user_id IN (SELECT id FROM _cleanup_users);
DELETE FROM item WHERE id IN (SELECT id FROM _cleanup_items);
DELETE FROM images WHERE id IN (SELECT id FROM _cleanup_images);
DELETE FROM ai_calls WHERE user_id IN (SELECT id FROM _cleanup_users);
DELETE FROM users WHERE id IN (SELECT id FROM _cleanup_users);
COMMIT;

DROP TABLE _cleanup_users;
DROP TABLE _cleanup_items;
DROP TABLE _cleanup_convs;
DROP TABLE _cleanup_images;
