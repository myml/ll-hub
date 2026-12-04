package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/wrj97/linglong-hub/internal/auth"
	"github.com/wrj97/linglong-hub/internal/config"
	"github.com/wrj97/linglong-hub/internal/database"
	"github.com/wrj97/linglong-hub/internal/model"
)

// stubProvider 测试用的登录提供方
type stubProvider struct {
	name        string
	displayName string
	pkce        bool
	identity    *auth.Identity
	exchangeErr error
}

func (s *stubProvider) Name() string        { return s.name }
func (s *stubProvider) DisplayName() string { return s.displayName }
func (s *stubProvider) UsesPKCE() bool      { return s.pkce }

func (s *stubProvider) AuthCodeURL(state, codeVerifier string) (string, error) {
	url := fmt.Sprintf("https://idp.example/authorize?state=%s", state)
	if codeVerifier != "" {
		url += "&code_challenge=" + codeVerifier
	}
	return url, nil
}

func (s *stubProvider) Exchange(_ context.Context, code, _ string) (*auth.Identity, error) {
	if s.exchangeErr != nil {
		return nil, s.exchangeErr
	}
	if code != "good-code" {
		return nil, errors.New("bad code")
	}
	return s.identity, nil
}

// newAuthTestRouter 初始化测试路由与临时数据库
func newAuthTestRouter(t *testing.T, providers ...auth.Provider) *gin.Engine {
	t.Helper()

	gin.SetMode(gin.TestMode)

	dsn := filepath.Join(t.TempDir(), "test.db")
	if err := database.Init(&config.DatabaseConfig{DSN: dsn}); err != nil {
		t.Fatalf("初始化测试数据库失败: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	auth.ResetProviders()
	for _, provider := range providers {
		auth.RegisterProvider(provider)
	}
	t.Cleanup(auth.ResetProviders)

	h := New(nil, nil, t.TempDir(), 1<<20, nil)

	r := gin.New()
	r.GET("/auth/:provider", h.LoginHandler)
	r.GET("/auth/:provider/callback", h.LoginCallbackHandler)
	r.GET("/api/auth/providers", h.AuthProvidersHandler)
	return r
}

// doRequest 发起请求并返回响应
func doRequest(r *gin.Engine, target string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

// findCookie 从响应中查找 Cookie
func findCookie(t *testing.T, rec *httptest.ResponseRecorder, name string) *http.Cookie {
	t.Helper()

	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	return nil
}

// cookieValue 读取响应 Cookie 的明文值（gin 写 Cookie 时会做 url.QueryEscape）
func cookieValue(t *testing.T, rec *httptest.ResponseRecorder, name string) string {
	t.Helper()

	cookie := findCookie(t, rec, name)
	if cookie == nil {
		t.Fatalf("响应中缺少 Cookie %q", name)
	}
	value, err := url.QueryUnescape(cookie.Value)
	if err != nil {
		t.Fatalf("解码 Cookie %q 失败: %v", name, err)
	}
	return value
}

// decodeResponse 解析统一响应体
func decodeResponse(t *testing.T, rec *httptest.ResponseRecorder) map[string]interface{} {
	t.Helper()

	var body map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析响应失败: %v，body=%s", err, rec.Body.String())
	}
	return body
}

// TestAuthProvidersHandler 前端依赖该接口渲染登录按钮
func TestAuthProvidersHandler(t *testing.T) {
	router := newAuthTestRouter(t,
		&stubProvider{name: "github", displayName: "GitHub", identity: &auth.Identity{Provider: "github", Subject: "1"}},
		&stubProvider{name: "oidc", displayName: "GitLab", identity: &auth.Identity{Provider: "oidc", Subject: "2"}},
	)

	rec := doRequest(router, "/api/auth/providers", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 %d", rec.Code)
	}

	body := decodeResponse(t, rec)
	if body["code"].(float64) != 200 {
		t.Fatalf("业务码错误: %v", body)
	}

	data := body["data"].(map[string]interface{})
	providers := data["providers"].([]interface{})
	if len(providers) != 2 {
		t.Fatalf("期望 2 个提供方，实际 %d: %v", len(providers), providers)
	}

	// 按名称排序，github 在前
	first := providers[0].(map[string]interface{})
	if first["name"] != "github" || first["display_name"] != "GitHub" || first["login_url"] != "/auth/github" {
		t.Errorf("第一个提供方错误: %v", first)
	}
	second := providers[1].(map[string]interface{})
	if second["name"] != "oidc" || second["display_name"] != "GitLab" || second["login_url"] != "/auth/oidc" {
		t.Errorf("第二个提供方错误: %v", second)
	}
}

// TestLoginHandlerRedirects LoginHandler 应写入 state Cookie 并跳转到 IdP
func TestLoginHandlerRedirects(t *testing.T) {
	router := newAuthTestRouter(t, &stubProvider{
		name: "stub", displayName: "Stub", pkce: true,
		identity: &auth.Identity{Provider: "stub", Subject: "s-1", Username: "alice", Nickname: "Alice"},
	})

	rec := doRequest(router, "/auth/stub", nil)
	if rec.Code != http.StatusTemporaryRedirect {
		t.Fatalf("状态码 %d，期望 307", rec.Code)
	}

	location := rec.Header().Get("Location")
	if !strings.HasPrefix(location, "https://idp.example/authorize?state=stub:") {
		t.Fatalf("跳转地址错误: %s", location)
	}

	stateCookie := findCookie(t, rec, oauthStateCookie)
	if stateCookie == nil || stateCookie.Value == "" {
		t.Fatal("未写入 oauth_state Cookie")
	}
	if !stateCookie.HttpOnly {
		t.Error("oauth_state 应为 HttpOnly")
	}

	state := cookieValue(t, rec, oauthStateCookie)
	if !strings.HasPrefix(state, "stub:") {
		t.Errorf("state 应带 provider 前缀，实际 %q", state)
	}
	authURL, err := url.Parse(location)
	if err != nil {
		t.Fatalf("解析跳转地址失败: %v", err)
	}
	if got := authURL.Query().Get("state"); got != state {
		t.Errorf("跳转地址中的 state (%q) 与 Cookie 中的 state (%q) 不一致", got, state)
	}

	// PKCE provider 需要额外写入 code_verifier Cookie
	if cookieValue(t, rec, pkceVerifierCookie) == "" {
		t.Error("PKCE provider 未写入 oauth_pkce_verifier Cookie")
	}
}

// TestLoginCallbackCreatesUser 回调成功后建立用户并写入登录 Cookie
func TestLoginCallbackCreatesUser(t *testing.T) {
	router := newAuthTestRouter(t, &stubProvider{
		name: "stub", displayName: "Stub",
		identity: &auth.Identity{
			Provider: "stub", Subject: "s-1", Username: "alice", Nickname: "Alice",
			AvatarURL: "https://example.com/a.png", Email: "alice@example.com",
		},
	})

	// 第一步：拿 state Cookie
	first := doRequest(router, "/auth/stub", nil)
	state := cookieValue(t, first, oauthStateCookie)
	stateCookie := findCookie(t, first, oauthStateCookie)

	// 第二步：带 state 回调
	rec := doRequest(router,
		"/auth/stub/callback?code=good-code&state="+url.QueryEscape(state),
		[]*http.Cookie{stateCookie},
	)
	if rec.Code != http.StatusTemporaryRedirect {
		t.Fatalf("状态码 %d，期望 307，body=%s", rec.Code, rec.Body.String())
	}
	if location := rec.Header().Get("Location"); location != "/" {
		t.Errorf("成功后应跳转首页，实际 %s", location)
	}

	userCookie := findCookie(t, rec, userIDCookie)
	if userCookie == nil || userCookie.Value == "" {
		t.Fatal("未写入 user_id 登录 Cookie")
	}

	var user model.User
	if err := database.DB.Where("username = ?", "alice").First(&user).Error; err != nil {
		t.Fatalf("用户未落库: %v", err)
	}
	if user.Provider != "stub" || user.Subject != "s-1" {
		t.Errorf("身份字段错误: %+v", user)
	}
	if userCookie.Value != fmt.Sprint(user.ID) {
		t.Errorf("登录 Cookie 与用户 ID 不一致: %s vs %d", userCookie.Value, user.ID)
	}
	if user.Email != "alice@example.com" {
		t.Errorf("邮箱未保存: %q", user.Email)
	}

	// 再次登录不应重复建号
	again := doRequest(router, "/auth/stub", nil)
	againState := cookieValue(t, again, oauthStateCookie)
	doRequest(router,
		"/auth/stub/callback?code=good-code&state="+url.QueryEscape(againState),
		[]*http.Cookie{findCookie(t, again, oauthStateCookie)},
	)

	var count int64
	if err := database.DB.Model(&model.User{}).Count(&count).Error; err != nil {
		t.Fatalf("统计用户失败: %v", err)
	}
	if count != 1 {
		t.Fatalf("重复登录不应新建用户，实际 %d 个", count)
	}
}

// TestLoginCallbackRejectsBadState state 不匹配时拒绝登录
func TestLoginCallbackRejectsBadState(t *testing.T) {
	router := newAuthTestRouter(t, &stubProvider{
		name: "stub", displayName: "Stub",
		identity: &auth.Identity{Provider: "stub", Subject: "s-1"},
	})

	first := doRequest(router, "/auth/stub", nil)
	stateCookie := findCookie(t, first, oauthStateCookie)
	state := cookieValue(t, first, oauthStateCookie)

	cases := []struct {
		name    string
		target  string
		cookies []*http.Cookie
	}{
		{"缺少 state", "/auth/stub/callback?code=good-code", []*http.Cookie{stateCookie}},
		{"state 不匹配", "/auth/stub/callback?code=good-code&state=stub:forged", []*http.Cookie{stateCookie}},
		{"没有 Cookie", "/auth/stub/callback?code=good-code&state=" + url.QueryEscape(state), nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequest(router, tc.target, tc.cookies)
			body := decodeResponse(t, rec)
			if body["code"].(float64) != float64(ErrCodeNotAuthenticated) {
				t.Fatalf("期望认证错误码 %d，实际 %v", ErrCodeNotAuthenticated, body["code"])
			}
		})
	}

	var count int64
	if err := database.DB.Model(&model.User{}).Count(&count).Error; err != nil {
		t.Fatalf("统计用户失败: %v", err)
	}
	if count != 0 {
		t.Fatalf("非法回调不应创建用户，实际 %d 个", count)
	}
}

// TestLoginCallbacks 各种回调异常
func TestLoginCallbacks(t *testing.T) {
	router := newAuthTestRouter(t,
		&stubProvider{name: "bad", displayName: "Bad", exchangeErr: errors.New("boom")},
	)

	// 未知 provider
	rec := doRequest(router, "/auth/unknown", nil)
	if body := decodeResponse(t, rec); body["code"].(float64) != float64(ErrCodeInvalidRequest) {
		t.Errorf("未知 provider 应返回 10001，实际 %v", body["code"])
	}

	// IdP 拒绝授权
	rec = doRequest(router, "/auth/bad/callback?error=access_denied&error_description=user+denied", nil)
	if body := decodeResponse(t, rec); body["code"].(float64) != float64(ErrCodeNotAuthenticated) {
		t.Errorf("IdP 错误应返回 40001，实际 %v", body["code"])
	}

	// state 合法但换取身份失败
	first := doRequest(router, "/auth/bad", nil)
	state := cookieValue(t, first, oauthStateCookie)
	rec = doRequest(router,
		"/auth/bad/callback?code=good-code&state="+url.QueryEscape(state),
		[]*http.Cookie{findCookie(t, first, oauthStateCookie)},
	)
	if body := decodeResponse(t, rec); body["code"].(float64) != float64(ErrCodeNotAuthenticated) {
		t.Errorf("换取身份失败应返回 40001，实际 %v", body["code"])
	}
}
