package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"strings"
	"testing"
	"time"
)

// 署名の正しいトークンでも、Firebase で削除・無効化・失効したユーザーなら 401（ErrInvalidToken）。
func TestVerifyChecksRevocation(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	authTime := now.Add(-10 * time.Minute).Unix()
	states := map[string]AccountState{
		"alive":    {Exists: true},
		"disabled": {Exists: true, Disabled: true},
		"revoked":  {Exists: true, ValidSince: authTime + 1},
		"reissued": {Exists: true, ValidSince: authTime}, // 失効の後にログインし直したトークンは使える
	}
	lookups := 0
	var lookupErr error
	rc := &RevocationChecker{
		ProjectID: project,
		Now:       func() time.Time { return now },
		Lookup: func(_ context.Context, uid string) (AccountState, error) {
			lookups++
			if lookupErr != nil {
				return AccountState{}, lookupErr
			}
			return states[uid], nil // 無い uid は Exists=false（削除済み）
		},
	}
	v := &Verifier{
		ProjectID:  project,
		Now:        func() time.Time { return now },
		Revocation: rc,
		FetchCerts: func(context.Context) (map[string]*rsa.PublicKey, time.Duration, error) {
			return map[string]*rsa.PublicKey{"k1": &key.PublicKey}, time.Hour, nil
		},
	}
	tok := func(sub string) string {
		return makeToken(t, key, "k1", map[string]any{
			"iss": "https://securetoken.google.com/" + project, "aud": project, "sub": sub,
			"iat": now.Add(-time.Minute).Unix(), "exp": now.Add(time.Hour).Unix(), "auth_time": authTime,
		})
	}
	for uid, want := range map[string]bool{"alive": true, "reissued": true, "disabled": false, "revoked": false, "deleted": false} {
		_, err := v.Verify(context.Background(), tok(uid))
		if want && err != nil {
			t.Errorf("%s: 通るはず %v", uid, err)
		}
		if !want && !errors.Is(err, ErrInvalidToken) {
			t.Errorf("%s: ErrInvalidToken のはず %v", uid, err)
		}
	}

	// 30秒は覚えておき、聞き直さない
	before := lookups
	v.Verify(context.Background(), tok("alive"))
	if lookups != before {
		t.Fatal("キャッシュが効いていない")
	}
	// 削除されたら、キャッシュが切れた後は弾く
	delete(states, "alive")
	now = now.Add(RevocationCacheTTL + time.Second)
	if _, err := v.Verify(context.Background(), tok("alive")); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("削除後: %v", err)
	}
	// Firebase に聞けないときは通す（ログインを全部止めない）
	lookupErr = errors.New("permission denied")
	now = now.Add(RevocationCacheTTL + time.Second)
	if _, err := v.Verify(context.Background(), tok("new-user")); err != nil {
		t.Fatalf("聞けないときは通す: %v", err)
	}
	// 偽トークン（署名が違う）では Firebase に問い合わせない
	lookupErr = nil
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	before = lookups
	forged := makeToken(t, other, "k1", map[string]any{
		"iss": "https://securetoken.google.com/" + project, "aud": project, "sub": "x",
		"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	})
	if _, err := v.Verify(context.Background(), forged); !errors.Is(err, ErrInvalidToken) || lookups != before {
		t.Fatalf("偽トークン: %v lookups=%d→%d", err, before, lookups)
	}
}

func TestParseLookup(t *testing.T) {
	st, err := parseLookup(strings.NewReader(`{"kind":"identitytoolkit#GetAccountInfoResponse"}`))
	if err != nil || st.Exists {
		t.Fatalf("users 無し＝削除済み: %+v %v", st, err)
	}
	st, err = parseLookup(strings.NewReader(`{"users":[{"localId":"u","disabled":true,"validSince":"1765000000"}]}`))
	if err != nil || !st.Exists || !st.Disabled || st.ValidSince != 1765000000 {
		t.Fatalf("%+v %v", st, err)
	}
	if _, err := parseLookup(strings.NewReader(`<html>`)); err == nil {
		t.Fatal("読めない応答はエラー")
	}
}

// 聞けなかったことは30秒覚えて聞き直さない。要求が切られた（ctx の取り消し）ときは通さない。
func TestRevocationFailureHandling(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	calls := 0
	rc := &RevocationChecker{
		Now: func() time.Time { return now },
		Lookup: func(ctx context.Context, uid string) (AccountState, error) {
			calls++
			if ctx.Err() != nil {
				return AccountState{}, ctx.Err()
			}
			return AccountState{}, errors.New("status 403")
		},
	}
	for i := 0; i < 3; i++ {
		if err := rc.Check(context.Background(), "u", 0); err != nil {
			t.Fatalf("聞けないときは通す: %v", err)
		}
	}
	if calls != 1 {
		t.Fatalf("失敗を覚えていない: %d 回聞いた", calls)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := rc.Check(ctx, "other", 0); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("切られた要求は通さない: %v", err)
	}
	// 切られた要求の失敗は覚えない（次のふつうの要求ではちゃんと聞く）
	before := calls
	rc.Check(context.Background(), "other", 0)
	if calls != before+1 {
		t.Fatal("切られた要求の失敗を覚えてしまった")
	}
}
