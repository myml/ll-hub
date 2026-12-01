package auth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wrj97/linglong-hub/internal/config"
)

// fakeIdP 一个最小的 OIDC 身份提供方，用于端到端验证 discovery / PKCE /
// id_token 验签 / userinfo 补全等流程
type fakeIdP struct {
	t   *testing.T
	key *rsa.PrivateKey
	kid string

	srv *httptest.Server

	mu                sync.Mutex
	issuer            string
	expectedChallenge string // authorize 请求中的 code_challenge
	lastVerifier      string // token 请求收到的 code_verifier
	userinfoFails     bool
	tamperSignature   bool
	userinfoClaims    map[string]interface{}
}

func newFakeIdP(t *testing.T) *fakeIdP {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("生成 RSA 密钥失败: %v", err)
	}

	idp := &fakeIdP{
		t:   t,
		key: key,
		kid: "test-key",
		userinfoClaims: map[string]interface{}{
			"sub":                "user-123",
			"preferred_username": "alice",
			"name":               "Alice Wang",
			"email":              "alice@example.com",
			"picture":            "https://example.com/alice.png",
			"groups":             []string{"linglong-devs", "packagers"},
		},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", idp.handleDiscovery)
	mux.HandleFunc("/jwks", idp.handleJWKS)
	mux.HandleFunc("/token", idp.handleToken)
	mux.HandleFunc("/userinfo", idp.handleUserInfo)

	idp.srv = httptest.NewServer(mux)
	t.Cleanup(idp.srv.Close)
	idp.issuer = idp.srv.URL

	return idp
}

func (f *fakeIdP) handleDiscovery(w http.ResponseWriter, _ *http.Request) {
	writeJSON(f.t, w, map[string]interface{}{
		"issuer":                                f.issuer,
		"authorization_endpoint":                f.srv.URL + "/authorize",
		"token_endpoint":                        f.srv.URL + "/token",
		"userinfo_endpoint":                     f.srv.URL + "/userinfo",
		"jwks_uri":                              f.srv.URL + "/jwks",
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"response_types_supported":              []string{"code"},
		"scopes_supported":                      []string{"openid", "profile", "email"},
		"subject_types_supported":               []string{"public"},
	})
}

func (f *fakeIdP) handleJWKS(w http.ResponseWriter, _ *http.Request) {
	e := big.NewInt(int64(f.key.PublicKey.E))
	jwk := map[string]interface{}{
		"kty": "RSA",
		"use": "sig",
		"alg": "RS256",
		"kid": f.kid,
		"n":   base64.RawURLEncoding.EncodeToString(f.key.PublicKey.N.Bytes()),
		"e":   base64.RawURLEncoding.EncodeToString(e.Bytes()),
	}
	writeJSON(f.t, w, map[string]interface{}{"keys": []interface{}{jwk}})
}

func (f *fakeIdP) handleToken(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}

	f.mu.Lock()
	f.lastVerifier = r.FormValue("code_verifier")
	challenge := f.expectedChallenge
	tamper := f.tamperSignature
	f.mu.Unlock()

	if r.FormValue("code") != "good-code" {
		http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
		return
	}

	// 服务端按 PKCE 规则校验 code_verifier
	if challenge != "" {
		sum := sha256.Sum256([]byte(f.lastVerifier))
		if base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
			http.Error(w, `{"error":"invalid_grant","error_description":"pkce mismatch"}`, http.StatusBadRequest)
			return
		}
	}

	signingKey := f.key
	if tamper {
		other, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			http.Error(w, "key error", http.StatusInternalServerError)
			return
		}
		signingKey = other
	}

	now := time.Now()
	idToken := signRS256(f.t, signingKey, f.kid, map[string]interface{}{
		"iss":     f.issuer,
		"aud":     "test-client",
		"sub":     "user-123",
		"iat":     now.Unix(),
		"exp":     now.Add(5 * time.Minute).Unix(),
		"name":    "Alice Wang",
		"email":   "alice@example.com",
		"picture": "https://example.com/alice.png",
	})

	writeJSON(f.t, w, map[string]interface{}{
		"access_token": "test-access-token",
		"token_type":   "Bearer",
		"expires_in":   3600,
		"id_token":     idToken,
	})
}

func (f *fakeIdP) handleUserInfo(w http.ResponseWriter, r *http.Request) {
	if got := r.Header.Get("Authorization"); got != "Bearer test-access-token" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	f.mu.Lock()
	fail := f.userinfoFails
	claims := f.userinfoClaims
	f.mu.Unlock()

	if fail {
		http.Error(w, "boom", http.StatusInternalServerError)
		return
	}

	writeJSON(f.t, w, claims)
}

func (f *fakeIdP) setChallenge(challenge string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.expectedChallenge = challenge
}

func (f *fakeIdP) verifier() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastVerifier
}

func writeJSON(t *testing.T, w http.ResponseWriter, body interface{}) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(body); err != nil {
		t.Errorf("写响应失败: %v", err)
	}
}

// signRS256 构造一个 RS256 签名的 JWT
func signRS256(t *testing.T, key *rsa.PrivateKey, kid string, claims map[string]interface{}) string {
	t.Helper()

	header := map[string]interface{}{"alg": "RS256", "typ": "JWT", "kid": kid}
	headerJSON, err := json.Marshal(header)
	if err != nil {
		t.Fatalf("序列化 header 失败: %v", err)
	}
	claimsJSON, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("序列化 claims 失败: %v", err)
	}

	signingInput := base64.RawURLEncoding.EncodeToString(headerJSON) + "." + base64.RawURLEncoding.EncodeToString(claimsJSON)
	digest := sha256.Sum256([]byte(signingInput))

	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("签名失败: %v", err)
	}

	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func newTestOIDCProvider(t *testing.T, idp *fakeIdP, mutate func(*config.OIDCConfig)) *OIDCProvider {
	t.Helper()

	cfg := config.OIDCConfig{
		Enabled:      true,
		Issuer:       idp.issuer,
		ClientID:     "test-client",
		ClientSecret: "test-secret",
		RedirectURI:  "http://localhost:8080/auth/oidc/callback",
		DisplayName:  "GitLab",
		Scopes:       []string{"openid", "profile", "email"},
		GroupsClaim:  "groups",
		PKCE:         true,
		UseUserInfo:  true,
	}
	if mutate != nil {
		mutate(&cfg)
	}

	provider, err := NewOIDCProvider(cfg)
	if err != nil {
		t.Fatalf("创建 OIDC provider 失败: %v", err)
	}
	return provider
}

// TestOIDCProviderFullFlow 端到端验证 discovery + PKCE + id_token 验签 + userinfo 补全
func TestOIDCProviderFullFlow(t *testing.T) {
	idp := newFakeIdP(t)
	provider := newTestOIDCProvider(t, idp, nil)

	verifier := "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ-._~"
	authURL, err := provider.AuthCodeURL("state-1", verifier)
	if err != nil {
		t.Fatalf("生成授权地址失败: %v", err)
	}

	parsed, err := url.Parse(authURL)
	if err != nil {
		t.Fatalf("解析授权地址失败: %v", err)
	}
	query := parsed.Query()
	if got := query.Get("response_type"); got != "code" {
		t.Errorf("response_type = %q，期望 code", got)
	}
	if got := query.Get("client_id"); got != "test-client" {
		t.Errorf("client_id = %q", got)
	}
	if got := query.Get("code_challenge_method"); got != "S256" {
		t.Errorf("code_challenge_method = %q，期望 S256", got)
	}
	if got := query.Get("redirect_uri"); got != "http://localhost:8080/auth/oidc/callback" {
		t.Errorf("redirect_uri = %q", got)
	}
	challenge := query.Get("code_challenge")
	if challenge == "" {
		t.Fatal("缺少 code_challenge")
	}
	if strings.Contains(query.Get("scope"), "openid") == false {
		t.Errorf("scope 中缺少 openid: %q", query.Get("scope"))
	}

	// 模拟 IdP 记住 challenge，然后回调换 code
	idp.setChallenge(challenge)

	identity, err := provider.Exchange(context.Background(), "good-code", verifier)
	if err != nil {
		t.Fatalf("换取身份失败: %v", err)
	}

	if idp.verifier() != verifier {
		t.Errorf("token 请求未携带正确的 code_verifier: %q", idp.verifier())
	}
	if identity.Provider != oidcProviderName {
		t.Errorf("provider = %q，期望 %q", identity.Provider, oidcProviderName)
	}
	if identity.Subject != "user-123" {
		t.Errorf("subject = %q，期望 user-123", identity.Subject)
	}
	if identity.Username != "alice" {
		t.Errorf("username = %q，期望 alice（来自 userinfo preferred_username）", identity.Username)
	}
	if identity.Nickname != "Alice Wang" {
		t.Errorf("nickname = %q", identity.Nickname)
	}
	if identity.Email != "alice@example.com" {
		t.Errorf("email = %q", identity.Email)
	}
	if identity.AvatarURL != "https://example.com/alice.png" {
		t.Errorf("avatar = %q", identity.AvatarURL)
	}
	if len(identity.Groups) != 2 || identity.Groups[0] != "linglong-devs" {
		t.Errorf("groups = %v，期望来自 userinfo 的 [linglong-devs packagers]", identity.Groups)
	}

	// 显示名与 PKCE 开关来自配置
	if provider.DisplayName() != "GitLab" {
		t.Errorf("DisplayName = %q", provider.DisplayName())
	}
	if !provider.UsesPKCE() {
		t.Error("PKCE 应默认开启")
	}
}

// TestOIDCProviderRejectsWrongPKCEVerifier code_verifier 不匹配时登录失败
func TestOIDCProviderRejectsWrongPKCEVerifier(t *testing.T) {
	idp := newFakeIdP(t)
	provider := newTestOIDCProvider(t, idp, nil)

	authURL, err := provider.AuthCodeURL("state-1", "correct-verifier-0123456789-0123456789-0123")
	if err != nil {
		t.Fatalf("生成授权地址失败: %v", err)
	}
	parsed, _ := url.Parse(authURL)
	idp.setChallenge(parsed.Query().Get("code_challenge"))

	if _, err := provider.Exchange(context.Background(), "good-code", "wrong-verifier-0123456789-0123456789-0123456"); err == nil {
		t.Fatal("PKCE 校验失败时应返回错误")
	}
}

// TestOIDCProviderUserInfoFailureIsNotFatal userinfo 不可用时仍能用 id_token 登录
func TestOIDCProviderUserInfoFailureIsNotFatal(t *testing.T) {
	idp := newFakeIdP(t)
	idp.userinfoFails = true
	provider := newTestOIDCProvider(t, idp, nil)

	identity, err := provider.Exchange(context.Background(), "good-code", "")
	if err != nil {
		t.Fatalf("userinfo 失败不应导致登录失败: %v", err)
	}
	if identity.Subject != "user-123" {
		t.Errorf("subject = %q", identity.Subject)
	}
	if identity.Nickname != "Alice Wang" || identity.Email != "alice@example.com" {
		t.Errorf("id_token 中的资料未生效: %+v", identity)
	}
	if len(identity.Groups) != 0 {
		t.Errorf("userinfo 不可用时不应有 groups，实际 %v", identity.Groups)
	}
}

// TestOIDCProviderRejectsBadSignature id_token 签名不匹配时登录失败
func TestOIDCProviderRejectsBadSignature(t *testing.T) {
	idp := newFakeIdP(t)
	idp.tamperSignature = true
	provider := newTestOIDCProvider(t, idp, nil)

	if _, err := provider.Exchange(context.Background(), "good-code", ""); err == nil {
		t.Fatal("签名校验失败时应返回错误")
	}
}

// TestOIDCProviderRejectsNonOIDCIssuer 非 OIDC issuer（如 GitHub）应报错
func TestOIDCProviderRejectsNonOIDCIssuer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.NotFound(w, nil)
	}))
	defer srv.Close()

	provider, err := NewOIDCProvider(config.OIDCConfig{
		Issuer:       srv.URL,
		ClientID:     "c",
		ClientSecret: "s",
		RedirectURI:  "http://localhost/callback",
		Scopes:       []string{"openid"},
	})
	if err != nil {
		t.Fatalf("创建 provider 失败: %v", err)
	}

	if _, err := provider.AuthCodeURL("state", ""); err == nil {
		t.Fatal("discovery 失败时应返回错误")
	}
}

// TestNewOIDCProviderValidation 配置校验
func TestNewOIDCProviderValidation(t *testing.T) {
	base := config.OIDCConfig{
		Issuer:       "https://gitlab.com",
		ClientID:     "c",
		ClientSecret: "s",
		RedirectURI:  "http://localhost/callback",
		Scopes:       []string{"openid"},
	}

	if _, err := NewOIDCProvider(base); err != nil {
		t.Fatalf("合法配置不应报错: %v", err)
	}

	cases := map[string]func(*config.OIDCConfig){
		"缺少 issuer": func(c *config.OIDCConfig) { c.Issuer = "" },
		"缺少 client": func(c *config.OIDCConfig) { c.ClientID = "" },
		"缺少 secret": func(c *config.OIDCConfig) { c.ClientSecret = "" },
		"缺少 openid": func(c *config.OIDCConfig) { c.Scopes = []string{"profile"} },
	}
	for name, mutate := range cases {
		cfg := base
		mutate(&cfg)
		if _, err := NewOIDCProvider(cfg); err == nil {
			t.Errorf("%s 时应报错", name)
		}
	}
}
