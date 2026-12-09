package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// 失効の確認（Firebase Admin SDK の VerifyIDTokenAndCheckRevoked と同じ考え方）。
//
// ID トークンは署名と期限だけ見ると、Firebase でユーザーを削除・無効化しても最大1時間は通ってしまう。
// そこで Firebase Authentication の accounts:lookup で、そのユーザーが
//   - まだ存在するか（削除されていないか）
//   - 無効化されていないか
//   - トークンを発行した後に失効（パスワード変更・revokeRefreshTokens）していないか（validSince）
// を確かめる。Cloud Run のサービスアカウントのアクセストークン（メタデータサーバー）で呼ぶ。

// RevocationCacheTTL は確認の結果を覚えておく時間（同じ人の連続した要求で毎回は聞きに行かない）。
const RevocationCacheTTL = 30 * time.Second

// RevocationTimeout は1回の確認（トークンの取得＋accounts:lookup）にかける最長の時間。過ぎたら通す（30秒覚える）。
const RevocationTimeout = 2 * time.Second

// Probe は起動時に1回、確認が使えるか（サービスアカウントに Firebase Authentication を読む権限があるか）を試し、ログに書く。
// 使えないときも起動は止めない（ログインは通す）が、失効の確認は効かないので、ログで分かるようにする。
func (c *RevocationChecker) Probe(ctx context.Context) {
	lookup := c.Lookup
	if lookup == nil {
		lookup = c.lookup
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if _, err := lookup(ctx, "startup-probe"); err != nil {
		log.Printf("WARNING: 失効の確認（accounts:lookup）が使えない。削除・無効化したユーザーのトークンが最大1時間通る。"+
			"Cloud Run のサービスアカウントに「Firebase Authentication 閲覧者」(roles/firebaseauth.viewer) を付けること: %v", err)
		return
	}
	log.Printf("success: 失効の確認（accounts:lookup）が使える")
}

// AccountState は Firebase 側のユーザーの状態。
type AccountState struct {
	Exists     bool
	Disabled   bool
	ValidSince int64 // これより前に発行（auth_time）されたトークンは失効済み（Unix 秒、0 なら無し）

	unknown bool // 確認できなかった（Firebase に聞けなかった）。キャッシュの中だけで使う
}

// RevocationChecker はユーザーの状態を Firebase に聞いて、トークンが使えるかを確かめる。
type RevocationChecker struct {
	ProjectID string
	// Lookup はテストで差し替える。nil なら本物（accounts:lookup）
	Lookup func(ctx context.Context, uid string) (AccountState, error)
	Now    func() time.Time

	mu       sync.Mutex
	cache    map[string]cachedState
	loggedOK bool
}

type cachedState struct {
	st  AccountState
	exp time.Time
}

// Check は uid のトークン（auth_time に認証）が使えるかを確かめる。
// 削除・無効化・失効なら ErrInvalidToken。Firebase に聞けないときは、ログを残して通す（ログインを全部止めないため）。
func (c *RevocationChecker) Check(ctx context.Context, uid string, authTime int64) error {
	st, err := c.state(ctx, uid)
	if err != nil {
		// 要求が途中で切られた（ctx の取り消し）なら通さない。わざと切って確認をすり抜けさせないため
		if ctx.Err() != nil {
			return ErrInvalidToken
		}
		log.Printf("fail: 失効の確認ができない（30秒は通す）, %v", err)
		return nil
	}
	if st.unknown {
		return nil // 直前に確認できなかった（通す扱いを覚えている）
	}
	if !st.Exists || st.Disabled || (st.ValidSince > 0 && authTime < st.ValidSince) {
		return ErrInvalidToken
	}
	return nil
}

func (c *RevocationChecker) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *RevocationChecker) state(ctx context.Context, uid string) (AccountState, error) {
	now := c.now()
	c.mu.Lock()
	if e, ok := c.cache[uid]; ok && now.Before(e.exp) {
		c.mu.Unlock()
		return e.st, nil
	}
	c.mu.Unlock()

	lookup := c.Lookup
	if lookup == nil {
		lookup = c.lookup
	}
	lctx, cancel := context.WithTimeout(ctx, RevocationTimeout) // 確認で要求を長く待たせない
	defer cancel()
	st, err := lookup(lctx, uid)
	if err != nil {
		// 聞けなかったことも30秒覚えておく（権限が無いなどで失敗し続けるとき、毎回の要求を待たせない）。
		// 要求が切られただけ（ctx の取り消し）なら覚えない
		if ctx.Err() == nil {
			c.mu.Lock()
			if c.cache == nil || len(c.cache) > 10000 {
				c.cache = map[string]cachedState{}
			}
			c.cache[uid] = cachedState{st: AccountState{unknown: true}, exp: now.Add(RevocationCacheTTL)}
			c.mu.Unlock()
		}
		return AccountState{}, err
	}
	c.mu.Lock()
	if c.cache == nil || len(c.cache) > 10000 {
		c.cache = map[string]cachedState{}
	}
	c.cache[uid] = cachedState{st: st, exp: now.Add(RevocationCacheTTL)}
	first := !c.loggedOK
	c.loggedOK = true
	c.mu.Unlock()
	if first {
		log.Printf("success: 失効の確認（accounts:lookup）が使える")
	}
	return st, nil
}

var lookupClient = &http.Client{Timeout: 5 * time.Second}

// lookup は Firebase Authentication の accounts:lookup でユーザーの状態を取る。
func (c *RevocationChecker) lookup(ctx context.Context, uid string) (AccountState, error) {
	token, err := metadataToken(ctx)
	if err != nil {
		return AccountState{}, err
	}
	body, _ := json.Marshal(map[string]any{"localId": []string{uid}})
	url := "https://identitytoolkit.googleapis.com/v1/projects/" + c.ProjectID + "/accounts:lookup"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return AccountState{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := lookupClient.Do(req)
	if err != nil {
		return AccountState{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return AccountState{}, fmt.Errorf("accounts:lookup: status %d", res.StatusCode)
	}
	return parseLookup(res.Body)
}

// parseLookup は accounts:lookup の応答を読む（users が無ければ、そのユーザーはいない）。
func parseLookup(r interface{ Read([]byte) (int, error) }) (AccountState, error) {
	var out struct {
		Users []struct {
			LocalID    string `json:"localId"`
			Disabled   bool   `json:"disabled"`
			ValidSince string `json:"validSince"`
		} `json:"users"`
	}
	if err := json.NewDecoder(r).Decode(&out); err != nil {
		return AccountState{}, fmt.Errorf("accounts:lookup の応答: %w", err)
	}
	if len(out.Users) == 0 {
		return AccountState{Exists: false}, nil
	}
	u := out.Users[0]
	st := AccountState{Exists: true, Disabled: u.Disabled}
	if u.ValidSince != "" {
		if n, err := strconv.ParseInt(u.ValidSince, 10, 64); err == nil {
			st.ValidSince = n
		}
	}
	return st, nil
}

var (
	tokenMu  sync.Mutex
	tokenVal string
	tokenExp time.Time
)

// metadataToken は Cloud Run のサービスアカウントのアクセストークン（切れる1分前に取り直す）。
// 取りに行く間はロックを持たない（メタデータサーバーが遅くても、ほかの要求を並ばせない）。
func metadataToken(ctx context.Context) (string, error) {
	tokenMu.Lock()
	if tokenVal != "" && time.Now().Before(tokenExp.Add(-time.Minute)) {
		v := tokenVal
		tokenMu.Unlock()
		return v, nil
	}
	tokenMu.Unlock()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/token", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Metadata-Flavor", "Google")
	res, err := lookupClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("metadata token: status %d", res.StatusCode)
	}
	var t struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(res.Body).Decode(&t); err != nil {
		return "", err
	}
	tokenMu.Lock()
	tokenVal, tokenExp = t.AccessToken, time.Now().Add(time.Duration(t.ExpiresIn)*time.Second)
	tokenMu.Unlock()
	return t.AccessToken, nil
}
