# LinkMatch のデモ用データ（アカウント・出品・欲しいもの・営業・つながり・★評価）を作る SQL を書き出す。
# 使い方: python gen_demo_seed.py  →  seed_demo.sql（Cloud SQL Studio で流す）
# 何度流しても同じ SQL になる（乱数の種を固定）。デモ用の人は firebase_uid が 'demo-seed-' で始まる（ログインはできない）。
import json
import random
from datetime import datetime, timedelta, timezone
from pathlib import Path

rng = random.Random(20261212)
OUT = Path(__file__).with_name("seed_demo.sql")
NOW = datetime(2026, 12, 12, 0, 0, 0, tzinfo=timezone.utc)  # 本番の DATETIME は UTC

# ---- ULID（時刻順に並ぶ ID。フィードは id の降順で並ぶので、過去の時刻で作る） ----
B32 = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
_used = set()


def ulid(t: datetime) -> str:
    ms = int(t.timestamp() * 1000)
    while True:
        r = rng.getrandbits(80)
        n = (ms << 80) | r
        s = "".join(B32[(n >> (5 * i)) & 31] for i in range(25, -1, -1))
        if s not in _used:
            _used.add(s)
            return s


def dt(t: datetime) -> str:
    return t.strftime("%Y-%m-%d %H:%M:%S")


def q(s: str) -> str:
    return "'" + s.replace("\\", "\\\\").replace("'", "''") + "'"


# ---- 人 ----
NAMES = [
    "佐藤 ゆい", "鈴木 はると", "高橋 さくら", "田中 そうた", "伊藤 みお", "渡辺 りく", "山本 ひなた", "中村 けんと",
    "小林 あおい", "加藤 ゆうま", "吉田 ことね", "山田 たくみ", "佐々木 めい", "山口 しょう", "松本 りん", "井上 だいき",
    "木村 ゆな", "林 こうき", "斎藤 まひろ", "清水 れん", "山崎 ちひろ", "森 かいと", "池田 あかね", "橋本 ゆうと",
    "阿部 しおり", "石川 りょう", "山下 なな", "中島 そら", "石井 かえで", "小川 ゆうき", "前田 みゆ", "岡田 はやと",
    "長谷川 あん", "藤田 こうへい", "後藤 ひより", "近藤 しゅん", "村上 えま", "遠藤 たいち", "青木 いろは", "坂本 けい",
]
FACULTY = ["理科一類", "理科二類", "文科一類", "文科三類", "工学部 機械", "工学部 電気", "理学部 物理", "理学部 化学",
           "経済学部", "法学部", "農学部", "薬学部", "教養学部", "工学系 修士", "情報理工 修士", "新領域 修士"]
PLACES = ["駒場", "本郷", "柏", "駒場・本郷", "本郷・弥生"]
HOBBY = ["ゲーム", "料理", "自転車", "写真", "ギター", "読書", "筋トレ", "カフェ巡り", "競プロ", "登山", "映画", "ボードゲーム"]

people = []
for i, name in enumerate(NAMES):
    joined = NOW - timedelta(days=rng.randint(80, 110), minutes=rng.randint(0, 1400))  # 出品（10/21〜11/14）より前
    fac = rng.choice(FACULTY)
    grade = rng.choice(["M1", "M2"]) if "修士" in fac else rng.choice(["1年", "2年", "3年", "4年"])
    place = rng.choice(PLACES)
    people.append({
        "id": ulid(joined), "uid": f"demo-seed-{i + 1:03d}", "name": name, "joined": joined, "place": place,
        "headline": f"{fac} {grade}｜{place}",
        "bio": f"{rng.choice(HOBBY)}と{rng.choice(HOBBY)}が好きです。{place}で手渡しできます。（デモ用アカウント）",
    })

# ---- 出品のもと（keyword は欲しいものとの語の重なりに使う） ----
CATALOG = [
    # keyword, title, price, extra tags
    ("モニター", "27インチ モニター（Dell）", 9000, ["家電", "PC周り"]),
    ("モニター", "24インチ モニター フルHD", 6500, ["家電", "PC周り"]),
    ("モニター", "モニターアーム シングル", 2500, ["PC周り"]),
    ("デスクライト", "LED デスクライト 白", 800, ["照明", "勉強"]),
    ("デスクライト", "クリップ式 デスクライト", 980, ["照明", "勉強"]),
    ("デスクライト", "デスクライト 調光つき", 1500, ["照明", "勉強"]),
    ("マグカップ", "マグカップ 2個セット", 400, ["食器"]),
    ("マグカップ", "北欧風 マグカップ", 450, ["食器"]),
    ("教科書", "線形代数入門 教科書", 1500, ["教科書", "数学"]),
    ("教科書", "解析入門Ⅰ 教科書", 2000, ["教科書", "数学"]),
    ("教科書", "微分積分学 教科書", 1200, ["教科書", "数学"]),
    ("教科書", "物理学基礎 教科書", 1000, ["教科書", "物理"]),
    ("教科書", "統計学入門 教科書", 1300, ["教科書", "統計"]),
    ("教科書", "プログラミング入門 教科書", 1100, ["教科書", "情報"]),
    ("教科書", "化学熱力学 教科書", 1400, ["教科書", "化学"]),
    ("自転車", "ママチャリ 26インチ 自転車", 6000, ["自転車", "通学"]),
    ("自転車", "クロスバイク 自転車", 15000, ["自転車", "通学"]),
    ("自転車", "自転車用 ライトと鍵のセット", 900, ["自転車"]),
    ("電子レンジ", "電子レンジ 単機能", 3500, ["家電", "一人暮らし"]),
    ("電子レンジ", "オーブン 電子レンジ", 7000, ["家電", "一人暮らし"]),
    ("冷蔵庫", "冷蔵庫 2ドア 138L", 9000, ["家電", "一人暮らし"]),
    ("炊飯器", "炊飯器 3合", 2500, ["家電", "一人暮らし"]),
    ("電気ケトル", "電気ケトル 0.8L", 1200, ["家電", "一人暮らし"]),
    ("椅子", "オフィスチェア 椅子", 4000, ["家具", "勉強"]),
    ("椅子", "折りたたみ 椅子", 800, ["家具"]),
    ("机", "パソコン 机 幅100cm", 4500, ["家具", "勉強"]),
    ("机", "ローテーブル 机", 2000, ["家具"]),
    ("キーボード", "メカニカル キーボード", 3500, ["PC周り"]),
    ("キーボード", "ワイヤレス キーボード", 1800, ["PC周り"]),
    ("マウス", "ワイヤレス マウス", 900, ["PC周り"]),
    ("電卓", "関数電卓 カシオ", 1200, ["勉強", "実験"]),
    ("イヤホン", "ワイヤレス イヤホン", 3000, ["家電"]),
    ("本棚", "カラーボックス 本棚 3段", 700, ["家具"]),
    ("ギター", "アコースティック ギター", 8000, ["楽器", "サークル"]),
    ("白衣", "白衣 Mサイズ", 1000, ["実験"]),
    ("ヒーター", "セラミック ヒーター", 2000, ["家電", "冬"]),
    ("加湿器", "卓上 加湿器", 1500, ["家電", "冬"]),
    ("ダウンジャケット", "ダウンジャケット Mサイズ", 4000, ["服", "冬"]),
    ("リュック", "通学用 リュック", 1800, ["バッグ", "通学"]),
    ("スーツ", "リクルート スーツ 上下", 3500, ["服", "就活"]),
]
COND = ["1年ほど使いました。動作に問題ありません。", "数回使っただけです。", "使用感は少しありますが、きれいです。",
        "引っ越しのため出品します。", "研究室の移動で不要になりました。", "書き込みは少しだけです。"]

items = []
for k, (kw, title, price, tags) in enumerate(CATALOG):
    copies = 4 if kw in ("教科書",) else (3 if kw in ("モニター", "デスクライト", "マグカップ", "自転車", "電子レンジ", "椅子", "キーボード") else 2)
    if kw == "デスクライト":
        copies = 1  # デモの「デスクライト 1000円」に営業する人を増やす（¥1,000 以下は下の2件＋テスト2）
    sellers = rng.sample(people, copies)
    for s in sellers:
        p = max(300, int(round(price * rng.uniform(0.8, 1.15) / 50) * 50))
        if kw == "デスクライト":
            p = price  # 800・980 は予算 1,000 円に収まるように固定
        made = datetime(2026, 11, 15, tzinfo=timezone.utc) - timedelta(days=rng.randint(1, 25), minutes=rng.randint(0, 1400))
        cond = rng.choice(COND)
        if kw != "教科書" and "書き込み" in cond:
            cond = COND[0]
        items.append({
            "id": ulid(made), "kw": kw, "title": title, "price": p, "tags": tags, "seller": s, "made": made,
            "desc": f"{title}です。{cond}{s['place']}で手渡しできます。", "status": "on_sale",
        })

# ---- 売れた商品（★評価つき） ----
COMMENTS = ["丁寧にやりとりしていただきました。", "説明どおりの状態でした。ありがとうございます。", "受け渡しがスムーズでした。",
            "すぐに対応してくださいました。", "とてもきれいで満足です。"]
purchases, ratings = [], []
for it in rng.sample([x for x in items if x["kw"] not in ("デスクライト", "モニター", "マグカップ")], 30):
    buyer = rng.choice([p for p in people if p is not it["seller"]])
    at = it["made"] + timedelta(days=rng.randint(1, 10), hours=rng.randint(1, 20))
    it["status"] = "sold"
    purchases.append({"id": ulid(at), "item": it, "buyer": buyer, "at": at})
    ratings.append({"item": it, "rater": buyer, "ratee": it["seller"], "stars": rng.choice([5, 5, 5, 4, 4]),
                    "comment": rng.choice(COMMENTS), "at": at + timedelta(hours=rng.randint(2, 30))})

# ---- 欲しいもの ----
WANTS = [
    ("モニター", "研究室で使う27インチくらいのモニターを探しています。", 10000),
    ("モニター", "レポート用にサブのモニターが欲しいです。", 7000),
    ("教科書", "線形代数の教科書を探しています。書き込みがあっても大丈夫です。", 2000),
    ("教科書", "来学期の統計の授業で使う教科書を探しています。", 1500),
    ("教科書", "物理の教科書を譲ってくれる方いませんか。", 1500),
    ("教科書", "プログラミングの教科書が欲しいです。", 1500),
    ("自転車", "駒場から通学用の自転車を探しています。", 8000),
    ("自転車", "安めの自転車が欲しいです。乗れれば十分です。", 6000),
    ("電子レンジ", "一人暮らしを始めるので電子レンジを探しています。", 5000),
    ("冷蔵庫", "小さめの冷蔵庫を探しています。", 10000),
    ("炊飯器", "炊飯器が壊れてしまったので探しています。", 3000),
    ("電気ケトル", "研究室用の電気ケトルが欲しいです。", 1500),
    ("椅子", "長時間座れる椅子を探しています。", 5000),
    ("机", "勉強用の机を探しています。", 5000),
    ("キーボード", "打ちやすいキーボードを探しています。", 4000),
    ("マウス", "ワイヤレスのマウスが欲しいです。", 1500),
    ("電卓", "試験で使える関数電卓を探しています。", 1500),
    ("イヤホン", "通学中に使うイヤホンを探しています。", 3500),
    ("本棚", "教科書を入れる本棚が欲しいです。", 1000),
    ("ギター", "サークルで始めるのでギターを探しています。", 10000),
    ("白衣", "実験で使う白衣を探しています。", 1200),
    ("ヒーター", "部屋が寒いのでヒーターを探しています。", 2500),
    ("加湿器", "乾燥が気になるので加湿器が欲しいです。", 2000),
    ("ダウンジャケット", "冬用のダウンジャケットを探しています。", 5000),
    ("リュック", "PC が入る通学用のリュックを探しています。", 2500),
    ("スーツ", "インターンで着るスーツを探しています。", 4000),
    ("マグカップ", "研究室で使うマグカップが欲しいです。", 600),
]
PITCH_HUMAN = ["{title}はいかがですか？{price}円で、{place}でお渡しできます。", "{title}を出品しています。状態はきれいです。{place}で受け渡しできます。",
               "ちょうど{title}があります。よければ詳細を見てください！"]
PITCH_AI = ["{title}（{price}円）がご希望に合いそうです。{place}で手渡しできます。", "ご予算内の{title}をご紹介します。{place}での受け渡しが可能です。",
            "{title}はいかがでしょうか。{price}円で出品中です。"]

posts, pitches, likes = [], [], []
for w_i, (kw, body, budget) in enumerate(WANTS + rng.sample(WANTS, 13)):
    author = rng.choice(people)
    at = NOW - timedelta(days=rng.randint(1, 10), hours=rng.randint(0, 20), minutes=rng.randint(0, 59))
    place = author["place"].split("・")[0]
    tags = [kw] + rng.sample(next(c[3] for c in CATALOG if c[0] == kw), 1)
    post = {"id": ulid(at), "kind": "want", "author": author, "body": body, "item": None, "via": rng.choice(["human"] * 4 + ["muse"]),
            "at": at, "place": place, "budget": budget, "tags": tags, "ai_matched": dt(at + timedelta(seconds=5))}
    posts.append(post)
    cands = [it for it in items if it["kw"] == kw and it["status"] == "on_sale" and it["seller"] is not author and it["price"] <= budget * 1.1]
    seen = set()
    rng.shuffle(cands)
    for it in cands[:rng.randint(2, 4)]:
        if it["seller"]["id"] in seen:
            continue
        seen.add(it["seller"]["id"])
        via = rng.choice(["ai", "ai", "human", "muse"])
        tpl = rng.choice(PITCH_AI if via == "ai" else PITCH_HUMAN)
        p_at = at + (timedelta(seconds=rng.randint(4, 12)) if via == "ai" else timedelta(hours=rng.randint(1, 20)))
        pitches.append({"id": ulid(p_at), "post": post, "author": it["seller"], "item": it, "via": via, "at": p_at,
                        "body": tpl.format(title=it["title"], price=f"{it['price']:,}", place=it["seller"]["place"].split("・")[0]),
                        "place": it["seller"]["place"].split("・")[0]})

# 出品の紹介
for it in rng.sample([x for x in items if x["status"] == "on_sale"], 30):
    at = NOW - timedelta(days=rng.randint(1, 9), hours=rng.randint(0, 20), minutes=rng.randint(0, 59))
    posts.append({"id": ulid(at), "kind": "offer", "author": it["seller"], "item": it, "via": rng.choice(["human"] * 3 + ["muse"]),
                  "body": f"{it['title']}を出品しました。{it['seller']['place'].split('・')[0]}で手渡しできます。気になる方はぜひ！",
                  "at": at, "place": it["seller"]["place"].split("・")[0], "budget": 0, "tags": it["tags"][:2], "ai_matched": None})

for post in posts:
    for liker in rng.sample(people, rng.randint(0, 9)):
        if liker is not post["author"]:
            likes.append((post, liker, post["at"] + timedelta(hours=rng.randint(1, 30))))

# つながり（デモ同士）
conns = set()
for p in people:
    for o in rng.sample(people, rng.randint(2, 6)):
        if o is not p and (o["id"], p["id"]) not in conns:
            conns.add((p["id"], o["id"]))
conn_rows = []
for a, b in sorted(conns):
    at = NOW - timedelta(days=rng.randint(10, 35), hours=rng.randint(0, 23))
    conn_rows.append((a, b, "accepted", at, at + timedelta(hours=rng.randint(1, 48))))
to_test1 = rng.sample(people, 18)

# ---- 本番の列の制約を Go より先に確かめる ----
def check():
    assert len({p["uid"] for p in people}) == len(people)
    for p in people:
        assert len(p["name"]) <= 50 and len(p["headline"]) <= 100 and len(p["bio"]) <= 300, p
    for it in items:
        assert len(it["title"]) <= 40 and len(it["desc"]) <= 1000 and 300 <= it["price"] <= 9_999_999, it["title"]
    for p in posts:
        assert len(p["body"]) <= 500 and len(p["place"]) <= 50 and len(json.dumps(p["tags"], ensure_ascii=False)) <= 1000
        assert p["at"] < NOW - timedelta(hours=3), "当日の AI の回数を使わないように過去にする"
    keys = set()
    ai_keys = set()
    for x in pitches:
        assert len(x["body"]) <= 300 and x["item"]["seller"] is x["author"] and x["item"]["status"] == "on_sale"
        assert x["author"] is not x["post"]["author"]
        k = (x["post"]["id"], x["item"]["id"]); assert k not in keys; keys.add(k)
        if x["via"] == "ai":
            k = (x["post"]["id"], x["author"]["id"]); assert k not in ai_keys; ai_keys.add(k)
        assert x["at"] < NOW - timedelta(hours=3)
    assert len({(p["id"], u["id"]) for p, u, _ in likes}) == len(likes)
    assert len({r["item"]["id"] for r in ratings}) == len(ratings) == len({p["item"]["id"] for p in purchases})
    for r in ratings:
        assert len(r["comment"]) <= 200 and 1 <= r["stars"] <= 5 and r["rater"] is not r["ratee"]
    for it in items:
        assert it["seller"]["joined"] < it["made"], "出品は登録の後"
    pairs = {(a, b) for a, b, *_ in conn_rows}
    assert not any((b, a) in pairs for a, b in pairs) and len(pairs) == len(conn_rows)
    assert all(a != b for a, b in pairs)
    for p in to_test1:
        assert not any(p["id"] in pr for pr in []), p


check()

# ---- SQL ----
L = []
w = L.append
w("-- LinkMatch のデモ用データ（gen_demo_seed.py が作った。手で直さない）")
w("-- Cloud SQL Studio で hackathon データベースに対して、ファイル全体を1回だけ流す。")
w("-- 途中でエラーが出たら ROLLBACK; を流す（何も入らない）。消すときは cleanup_demo.sql。")
w(f"-- 人 {len(people)}・商品 {len(items)}（うち売れた {len(purchases)}）・投稿 {len(posts)}・営業 {len(pitches)}・いいね {len(likes)}・"
  f"つながり {len(conn_rows)}＋テスト1 と {len(to_test1)}・★評価 {len(ratings)}")
w("")
w("-- 0. もう入っていないか（1 以上なら、先に cleanup_demo.sql で消してから流す）")
w("SELECT COUNT(*) AS demo_users_already FROM users WHERE firebase_uid LIKE 'demo-seed-%';")
w("")
w("START TRANSACTION;")


def multi(head, rows, size=40):
    for i in range(0, len(rows), size):
        w(head + "\n  " + ",\n  ".join(rows[i:i + size]) + ";")


multi("INSERT INTO users (id, firebase_uid, display_name, role, created_at) VALUES",
      [f"({q(p['id'])}, {q(p['uid'])}, {q(p['name'])}, 'member', {q(dt(p['joined']))})" for p in people])
multi("INSERT INTO member_profiles (user_id, headline, bio, updated_at) VALUES",
      [f"({q(p['id'])}, {q(p['headline'])}, {q(p['bio'])}, {q(dt(p['joined'] + timedelta(days=1)))})" for p in people])
multi("INSERT INTO item (id, title, description, price, status, seller_id, moderation_status, created_at) VALUES",
      [f"({q(it['id'])}, {q(it['title'])}, {q(it['desc'])}, {it['price']}, {q(it['status'])}, {q(it['seller']['id'])}, 'ok', {q(dt(it['made']))})"
       for it in items])
multi("INSERT INTO purchases (id, item_id, buyer_id, price, created_at) VALUES",
      [f"({q(p['id'])}, {q(p['item']['id'])}, {q(p['buyer']['id'])}, {p['item']['price']}, {q(dt(p['at']))})" for p in purchases])
multi("INSERT INTO ratings (item_id, rater_id, ratee_id, stars, comment, created_at) VALUES",
      [f"({q(r['item']['id'])}, {q(r['rater']['id'])}, {q(r['ratee']['id'])}, {r['stars']}, {q(r['comment'])}, {q(dt(r['at']))})" for r in ratings])
multi("INSERT INTO feed_posts (id, author_id, kind, body, item_id, via, created_at, place, budget, tags, ai_matched_at) VALUES",
      [f"({q(p['id'])}, {q(p['author']['id'])}, {q(p['kind'])}, {q(p['body'])}, {q(p['item']['id']) if p['item'] else 'NULL'}, {q(p['via'])}, "
       f"{q(dt(p['at']))}, {q(p['place'])}, {p['budget']}, {q(json.dumps(p['tags'], ensure_ascii=False))}, {q(p['ai_matched']) if p['ai_matched'] else 'NULL'})"
       for p in posts])
multi("INSERT INTO feed_pitches (id, post_id, author_id, item_id, body, via, created_at, place) VALUES",
      [f"({q(x['id'])}, {q(x['post']['id'])}, {q(x['author']['id'])}, {q(x['item']['id'])}, {q(x['body'])}, {q(x['via'])}, {q(dt(x['at']))}, {q(x['place'])})"
       for x in pitches])
multi("INSERT INTO feed_post_likes (post_id, user_id, created_at) VALUES",
      [f"({q(p['id'])}, {q(u['id'])}, {q(dt(t))})" for p, u, t in likes])
multi("INSERT INTO connections (requester_id, addressee_id, status, created_at, accepted_at) VALUES",
      [f"({q(a)}, {q(b)}, {q(s)}, {q(dt(c))}, {q(dt(acc))})" for a, b, s, c, acc in conn_rows])
w("-- テスト1（発表用アカウント）とのつながり：14人は承認済み、4人は申請中（承認のデモ用）")
for i, p in enumerate(to_test1):
    at = NOW - timedelta(days=rng.randint(1, 12), hours=rng.randint(0, 23))
    status, acc = ("accepted", q(dt(at + timedelta(hours=3)))) if i < 14 else ("pending", "NULL")
    w(f"INSERT INTO connections (requester_id, addressee_id, status, created_at, accepted_at) "
      f"SELECT {q(p['id'])}, u.id, {q(status)}, {q(dt(at))}, {acc} FROM users u WHERE u.display_name = 'テスト1' ORDER BY u.created_at LIMIT 1;")
w("COMMIT;")
w("")
w("-- 確かめる")
w("SELECT (SELECT COUNT(*) FROM users WHERE firebase_uid LIKE 'demo-seed-%') AS demo_users,")
w("  (SELECT COUNT(*) FROM item i JOIN users u ON u.id = i.seller_id WHERE u.firebase_uid LIKE 'demo-seed-%') AS demo_items,")
w("  (SELECT COUNT(*) FROM feed_posts p JOIN users u ON u.id = p.author_id WHERE u.firebase_uid LIKE 'demo-seed-%') AS demo_posts,")
w("  (SELECT COUNT(*) FROM feed_pitches p JOIN users u ON u.id = p.author_id WHERE u.firebase_uid LIKE 'demo-seed-%') AS demo_pitches;")
OUT.write_text("\n".join(L) + "\n", encoding="utf-8")
print(OUT, len(people), len(items), len(purchases), len(posts), len(pitches), len(likes), len(conn_rows))
lamps = [it for it in items if it["kw"] == "デスクライト"]
print("lamps", [(it["title"], it["price"], it["seller"]["name"]) for it in lamps])
