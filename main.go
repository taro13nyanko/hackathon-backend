package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"hackathon-backend/auth"
	"hackathon-backend/controller"
	"hackathon-backend/dao"
	"hackathon-backend/gemini"
	"hackathon-backend/usecase"
)

func main() {
	db, err := dao.Open()
	if err != nil {
		log.Fatalf("fail: DB 接続, %v", err)
	}
	defer db.Close()

	// ログイン（Firebase の ID トークンを確かめる）。プロジェクト ID は環境変数で変えられる
	projectID := os.Getenv("FIREBASE_PROJECT_ID")
	if projectID == "" {
		projectID = "uttc-c10-yusuke-ota-5da712"
	}
	members := &usecase.MemberUsecase{Store: &dao.MemberDao{DB: db}}
	verifier := auth.NewVerifier(projectID)
	if rc, ok := verifier.Revocation.(*auth.RevocationChecker); ok {
		go rc.Probe(context.Background()) // 失効の確認が使えるかをログに書く（起動は待たせない）
	}
	authz := &controller.Auth{Verifier: verifier, Members: members}

	images := &dao.ImageDao{DB: db}
	itemDao := &dao.ItemDao{DB: db}
	// 回数制限（1人あたり。サーバー1台のメモリ内で数える）。画像は合計枚数も DB で数える（usecase/image.go）
	// 出品の確認（禁止物・不適切な画像・写真と説明の食い違い）。説明文と同じ軽いモデルで、出力の形（JSON Schema）を決めて判定させる
	moderator := &usecase.GeminiModerator{Gen: moderationClient(projectID)}
	// 写真の無い出品には AI が写真を描く（出品と、管理者の generate-photos で同じ Client を使う。成功したモデルを覚えるため）
	photoGen := photoClient(projectID)
	itemPhotos := &usecase.ItemPhotoUsecase{Store: itemDao, Images: images, Gen: photoGen}
	// 写真の無い既存の商品すべてに、起動時に AI が写真を描く（何台起動しても1台だけ。本人の指示 2026-12-12）
	go fillItemPhotos(db, itemPhotos)
	items := &usecase.ItemUsecase{Store: itemDao, Images: images, Figures: itemDao, Moderator: moderator, Tagger: &usecase.GeminiTagger{Gen: tagClient(projectID)}, Photos: photoGen, Prices: itemDao, Limit: usecase.NewLimiter(10, time.Minute)}
	imageCtrl := &controller.ImageController{Usecase: &usecase.ImageUsecase{Store: images, Avatars: images, Limit: usecase.NewLimiter(10, time.Minute)}, Auth: authz}
	itemCtrl := &controller.ItemController{Usecase: items, Auth: authz}
	meCtrl := &controller.MeController{Usecase: members, Auth: authz}
	purchaseCtrl := &controller.PurchaseController{
		Purchases: &usecase.PurchaseUsecase{Store: &dao.PurchaseDao{DB: db}},
		Items:     items,
		Auth:      authz,
	}
	// Gemini（Vertex AI）。モデルと場所は環境変数で変えられる
	descCtrl := &controller.DescriptionController{
		Usecase: &usecase.DescriptionUsecase{Gen: &gemini.Client{
			Project:  envOr("GOOGLE_CLOUD_PROJECT", projectID),
			Location: envOr("GOOGLE_CLOUD_LOCATION", "global"),
			Model:    envOr("GEMINI_MODEL", "gemini-3.5-flash-lite"),
		}},
		Auth: authz,
	}
	// 写真 → デフォルメ3D模型の設計図（説明文と同じ Gemini を使う）
	// 模型づくりは使える中で最上位のモデル（FIGURE_MODEL、Gemini 4 Argon・考える深さ medium。high は3分を超えて間に合わなかった）で作らせ、失敗したら説明文と同じ軽いモデルでやり直す
	// 模型づくりの回数は DB（ai_calls 表）で数える。表が無ければ起動時に作る（作れなくても起動は続け、模型づくりだけ失敗する）
	if err := dao.EnsureAICalls(db); err != nil {
		log.Printf("fail: ai_calls 表の準備, %v", err)
	}
	figureCtrl := &controller.FigureController{
		Usecase: &usecase.FigureUsecase{
			Quota: &dao.AICallDao{DB: db},
			Gen: &gemini.Client{
				Project:       envOr("GOOGLE_CLOUD_PROJECT", projectID),
				Location:      envOr("GOOGLE_CLOUD_LOCATION", "global"),
				Model:         envOr("FIGURE_MODEL", "gemini-4-argon"),
				ThinkingLevel: envOr("FIGURE_THINKING", "medium"),
				JSONSchema:    usecase.FigureSchema,
			},
			Fallback: &gemini.Client{
				Project:    envOr("GOOGLE_CLOUD_PROJECT", projectID),
				Location:   envOr("GOOGLE_CLOUD_LOCATION", "global"),
				Model:      envOr("GEMINI_MODEL", "gemini-3.5-flash-lite"),
				JSONSchema: usecase.FigureSchema,
			},
		},
		Items: items,
		Auth:  authz,
	}
	dmDao := &dao.DMDao{DB: db}
	dmCtrl := &controller.DMController{
		Usecase: &usecase.DMUsecase{Store: dmDao, Items: &dao.ItemDao{DB: db}, Limit: usecase.NewLimiter(30, time.Minute)},
		Auth:    authz,
	}

	// いいね（1人1分60回まで）と、管理者の画面（要確認・非公開の商品）
	likeCtrl := &controller.LikeController{
		Usecase: &usecase.LikeUsecase{Store: &dao.LikeDao{DB: db}, Items: itemDao, Limit: usecase.NewLimiter(usecase.LikePerMinute, time.Minute)},
		Auth:    authz,
	}
	adminCtrl := &controller.AdminController{
		Usecase: &usecase.AdminUsecase{Store: itemDao, Items: itemDao},
		Photos:  itemPhotos,
		Auth:    authz,
	}

	// 音声検索（1人1分10回まで）と商品への質問（自前の RAG、1人1分5回まで）。質問は説明文と同じ軽いモデル、音声検索は文字起こしの精度を優先して最上位モデル（VOICE_MODEL、既定は模型づくりと同じ）を使う
	voiceCtrl := &controller.VoiceController{
		Usecase: &usecase.VoiceUsecase{
			Gen: &gemini.Client{
				Project:    envOr("GOOGLE_CLOUD_PROJECT", projectID),
				Location:   envOr("GOOGLE_CLOUD_LOCATION", "global"),
				Model:      envOr("VOICE_MODEL", envOr("FIGURE_MODEL", "gemini-4-argon")),
				JSONSchema: usecase.VoiceSchema,
			},
			Limit: usecase.NewLimiter(usecase.VoicePerMinute, time.Minute),
		},
		Auth: authz,
	}
	askCtrl := &controller.AskController{
		Usecase: &usecase.AskUsecase{
			Items: itemDao,
			Gen: &gemini.Client{
				Project:    envOr("GOOGLE_CLOUD_PROJECT", projectID),
				Location:   envOr("GOOGLE_CLOUD_LOCATION", "global"),
				Model:      envOr("GEMINI_MODEL", "gemini-3.5-flash-lite"),
				JSONSchema: usecase.AskSchema,
			},
			Limit: usecase.NewLimiter(usecase.AskPerMinute, time.Minute),
		},
		Auth: authz,
	}

	// 箱庭の配置（模型をつかんで動かした場所）
	gardenCtrl := &controller.GardenController{
		Usecase: &usecase.GardenUsecase{Store: &dao.GardenDao{DB: db}, Limit: usecase.NewLimiter(30, time.Minute)},
		Auth:    authz,
	}

	// 営業フィード（LinkedIn 風の新サービス）と、AI エージェント（Muse）用の API。表が無ければ起動時に作る
	if err := dao.EnsureFeed(db); err != nil {
		log.Printf("fail: 営業フィードの表の準備, %v", err)
	}
	// LinkMatch の追加（閲覧数・いいね・プロフィール・評価・つながり・Muse の権限スイッチと行動ログ・返信の下書き）。列と表は起動時に足す
	if err := dao.EnsureLinkMatch(db); err != nil {
		log.Printf("fail: LinkMatch の表の準備, %v", err)
	}
	// AI 営業担当（AI 自動営業のスイッチ・行動ログの actor・投稿の ai_matched_at）。列は起動時に足す
	if err := dao.EnsureAIAgent(db); err != nil {
		log.Printf("fail: AI 営業担当の列の準備, %v", err)
	}
	// 営業はメッセージで届く（2026-12-12〜）。それより前の営業もメッセージに入れる（何回流しても同じ）
	if n, err := dao.BackfillPitchDMs(db); err != nil {
		log.Printf("fail: 営業をメッセージに入れる, %v", err)
	} else if n > 0 {
		log.Printf("営業 %d 件をメッセージに入れました", n)
	}
	feedDao := &dao.FeedDao{DB: db}
	linkDao := &dao.LinkDao{DB: db}
	feedCtrl := &controller.FeedController{
		Usecase: &usecase.FeedUsecase{
			Store: feedDao, Sent: feedDao, Tokens: feedDao, Items: itemDao, Quota: &dao.AICallDao{DB: db},
			Limit:     usecase.NewLimiter(usecase.FeedHumanPerMinute, time.Minute),
			Link:      linkDao,
			LikeLimit: usecase.NewLimiter(usecase.PostLikePerMinute, time.Minute),
			Social:    usecase.NewLimiter(usecase.SocialPerMinute, time.Minute),
			// AI 営業担当：説明文と同じ軽いモデルで、出力の形（JSON Schema）を決めて呼ぶ
			// 投稿・営業の文の確認：明らかに不適切な文は保存しない（textmod.go）
			Creator: items, // Muse からの出品（POST /agent/items）
			TextMod: &usecase.GeminiTextModerator{Gen: &gemini.Client{
				Project:    envOr("GOOGLE_CLOUD_PROJECT", projectID),
				Location:   envOr("GOOGLE_CLOUD_LOCATION", "global"),
				Model:      envOr("GEMINI_MODEL", "gemini-3.5-flash-lite"),
				JSONSchema: usecase.TextModerationSchema,
			}},
			AISales: feedDao,
			SalesGen: &gemini.Client{
				Project:    envOr("GOOGLE_CLOUD_PROJECT", projectID),
				Location:   envOr("GOOGLE_CLOUD_LOCATION", "global"),
				Model:      envOr("GEMINI_MODEL", "gemini-3.5-flash-lite"),
				JSONSchema: usecase.AISalesSchema,
			},
			ComposeGen: &gemini.Client{
				Project:    envOr("GOOGLE_CLOUD_PROJECT", projectID),
				Location:   envOr("GOOGLE_CLOUD_LOCATION", "global"),
				Model:      envOr("GEMINI_MODEL", "gemini-3.5-flash-lite"),
				JSONSchema: usecase.ComposeSchema,
			},
			DMs: dmDao,
			PickGen: &gemini.Client{
				Project:    envOr("GOOGLE_CLOUD_PROJECT", projectID),
				Location:   envOr("GOOGLE_CLOUD_LOCATION", "global"),
				Model:      envOr("GEMINI_MODEL", "gemini-3.5-flash-lite"),
				JSONSchema: usecase.PitchPickSchema,
			},
		},
		// 返信の下書き：送るときは DM の送信（dmCtrl と同じ DMUsecase）を通す。「別案を生成」は説明文と同じ軽いモデル
		Drafts: &usecase.DraftUsecase{
			Store: linkDao, DM: dmCtrl.Usecase, Link: linkDao, Quota: &dao.AICallDao{DB: db},
			Gen: &gemini.Client{
				Project:    envOr("GOOGLE_CLOUD_PROJECT", projectID),
				Location:   envOr("GOOGLE_CLOUD_LOCATION", "global"),
				Model:      envOr("GEMINI_MODEL", "gemini-3.5-flash-lite"),
				JSONSchema: usecase.DraftSchema,
			},
			GenLimit: usecase.NewLimiter(usecase.DraftGenPerMinute, time.Minute),
		},
		Auth: authz,
	}
	if rc, ok := verifier.Revocation.(*auth.RevocationChecker); ok {
		// エージェントのトークンには発行時刻の失効（validSince）は当てはめない（Google ログインでは validSince が作成時に入ることがあるため）。
		// 削除・無効化だけを確かめる
		feedCtrl.AccountCheck = func(ctx context.Context, uid string) error { return rc.Check(ctx, uid, time.Now().Unix()) }
	}

	mux := http.NewServeMux()
	itemCtrl.Register(mux)     // GET/POST /items, GET /items/{id}
	likeCtrl.Register(mux)     // PUT/DELETE /items/{id}/like, GET /me/likes
	adminCtrl.Register(mux)    // GET /admin/items, PUT /admin/items/{id}/moderation, POST /admin/items/generate-photos
	voiceCtrl.Register(mux)    // POST /search/voice
	askCtrl.Register(mux)      // POST /items/{id}/ask
	meCtrl.Register(mux)       // GET/POST /me
	purchaseCtrl.Register(mux) // POST /items/{id}/purchase, GET /me/items, GET /me/purchases
	descCtrl.Register(mux)     // POST /items/description
	figureCtrl.Register(mux)   // POST /figures, PUT /items/{id}/figure
	imageCtrl.Register(mux)    // POST /images, GET /images/{id}, PUT /me/avatar, GET /members/{id}/avatar
	gardenCtrl.Register(mux)   // GET/PUT /me/garden
	feedCtrl.Register(mux)     // GET /feed, POST /feed/posts…, /members/{id}/…, /me/agent-…, /me/connections, /me/matches, /items/{id}/rating, /conversations/{id}/drafts…, /agent/…
	dmCtrl.Register(mux)       // POST /items/{id}/conversations, GET /conversations, GET/POST /conversations/{id}/messages
	// 動作確認用（DB まで届くか見る）。Cloud Run では z で終わるパス（/healthz）は予約されていて届かないので /health にする
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if err := db.PingContext(r.Context()); err != nil {
			log.Printf("fail: health ping, %v", err)
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte("ok"))
	})

	// Cloud Run は PORT 環境変数（通常 8080）で待ち受けポートを渡してくる
	port := os.Getenv("PORT")
	if port == "" {
		port = "8000"
	}
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           controller.CORS(os.Getenv("ALLOWED_ORIGINS"), controller.LimitBody(mux)),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,  // 本文を送り終えるまで（模型づくりは画像2枚で最大12MB ほど）
		WriteTimeout:      300 * time.Second, // 返し終えるまで（模型づくりは Gemini を最大240秒待つ）
		IdleTimeout:       120 * time.Second,
	}

	// Ctrl+C / Cloud Run の停止(SIGTERM) で、処理中のリクエストを終えてから DB を閉じる
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		log.Println("shutting down...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Printf("fail: Shutdown, %v", err)
		}
	}()

	log.Printf("Listening on :%s", port)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	log.Println("success: server stopped, closing DB")
}

// moderationSeed は出品の確認で使う乱数の種（固定）。
const moderationSeed = 1

// moderationClient は出品の確認用の Gemini Client を作る。
// 同じ入力で判定がばらつかないよう乱数の種を固定し、小さな欠けも見えるよう画像は細かく読ませる（この Client だけ）。
func moderationClient(projectID string) *gemini.Client {
	seed := moderationSeed
	return &gemini.Client{
		Project:         envOr("GOOGLE_CLOUD_PROJECT", projectID),
		Location:        envOr("GOOGLE_CLOUD_LOCATION", "global"),
		Model:           envOr("GEMINI_MODEL", "gemini-3.5-flash-lite"),
		JSONSchema:      usecase.ModerationSchema,
		Seed:            &seed,
		MediaResolution: "MEDIA_RESOLUTION_HIGH",
	}
}

// tagClient は出品のタグ選び用の Gemini Client（出力の形だけ固定する）。
func tagClient(projectID string) *gemini.Client {
	return &gemini.Client{
		Project:    envOr("GOOGLE_CLOUD_PROJECT", projectID),
		Location:   envOr("GOOGLE_CLOUD_LOCATION", "global"),
		Model:      envOr("GEMINI_MODEL", "gemini-3.5-flash-lite"),
		JSONSchema: usecase.ItemTagSchema,
	}
}

// fillItemPhotos は写真の無い商品すべてに AI の写真を描く（起動時に別の goroutine で1回）。
// MySQL の名前つきロックで、同時に起動した他のサーバーとは重ならない。FILL_ITEM_PHOTOS=0 なら何もしない。
func fillItemPhotos(db *sql.DB, uc *usecase.ItemPhotoUsecase) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("fail: AI の写真をまとめて描く（panic）, %v", r)
		}
	}()
	if os.Getenv("FILL_ITEM_PHOTOS") == "0" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
	defer cancel()
	ok, release, err := dao.TryLock(ctx, db, "fill_item_photos")
	if err != nil {
		log.Printf("fail: AI の写真のロック, %v", err)
		return
	}
	if !ok {
		log.Printf("AI の写真: 別のサーバーが描いているので、このサーバーは描かない")
		return
	}
	defer release()
	sum := uc.FillAll(ctx)
	log.Printf("AI の写真: 描いた %d 件・失敗 %d 件・飛ばした %d 件・理由 %v・途中でやめた理由 %q", sum.Generated, sum.Failed, sum.Skipped, sum.Reasons, sum.Stopped)
}

// photoClient は商品の写真を描く Gemini Client。GEMINI_IMAGE_MODEL があればそのモデルだけ、
// 無ければ gemini.DefaultImageModels を上から試す（最初に成功したモデルを覚える）。
func photoClient(projectID string) *gemini.Client {
	c := &gemini.Client{
		Project:  envOr("GOOGLE_CLOUD_PROJECT", projectID),
		Location: envOr("GOOGLE_CLOUD_LOCATION", "global"),
	}
	if m := os.Getenv("GEMINI_IMAGE_MODEL"); m != "" {
		c.ImageModels = []string{m}
	}
	return c
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
