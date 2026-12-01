package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/oauth2"
)

// TestGitHubProviderExchange 验证 GitHub 的 OAuth2 + /user 流程
// （GitHub 没有 OIDC，只能走 access token + REST 接口）
func TestGitHubProviderExchange(t *testing.T) {
	mux := http.NewServeMux()

	var (
		tokenForm url.Values
		basicUser string
		basicPass string
		basicOK   bool
	)
	mux.HandleFunc("/login/oauth/access_token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		tokenForm = r.PostForm
		basicUser, basicPass, basicOK = r.BasicAuth()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"access_token": "gho_test_token",
			"token_type":   "bearer",
			"scope":        "user:email",
		})
	})

	var userAuthHeader string
	mux.HandleFunc("/user", func(w http.ResponseWriter, r *http.Request) {
		userAuthHeader = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		// 用户隐藏了公开邮箱，返回空字符串
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"login":      "octocat",
			"name":       "The Octocat",
			"avatar_url": "https://avatars.githubusercontent.com/u/583231",
			"email":      "",
			"id":         583231,
		})
	})

	mux.HandleFunc("/user/emails", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]interface{}{
			{"email": "octocat@github.com", "primary": true, "verified": true},
			{"email": "other@github.com", "primary": false, "verified": true},
		})
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	provider := NewGitHubProvider("test-client", "test-secret", "http://localhost:8080/auth/github/callback")
	provider.config.Endpoint = oauth2.Endpoint{
		AuthURL:  srv.URL + "/login/oauth/authorize",
		TokenURL: srv.URL + "/login/oauth/access_token",
	}
	provider.apiBaseURL = srv.URL

	identity, err := provider.Exchange(context.Background(), "test-code", "")
	if err != nil {
		t.Fatalf("GitHub 登录失败: %v", err)
	}

	// oauth2 客户端默认先用 HTTP Basic 传凭据，失败后才退回表单参数
	if basicOK {
		if basicUser != "test-client" || basicPass != "test-secret" {
			t.Errorf("Basic 凭据错误: %q/%q", basicUser, basicPass)
		}
	} else if tokenForm.Get("client_id") != "test-client" || tokenForm.Get("client_secret") != "test-secret" {
		t.Errorf("token 请求缺少客户端凭据: %v", tokenForm)
	}
	if tokenForm.Get("code") != "test-code" {
		t.Errorf("token 请求 code 错误: %q", tokenForm.Get("code"))
	}
	if userAuthHeader != "Bearer gho_test_token" {
		t.Errorf("/user 请求未携带 access token: %q", userAuthHeader)
	}

	if identity.Provider != githubProviderName {
		t.Errorf("provider = %q", identity.Provider)
	}
	if identity.Subject != "583231" {
		t.Errorf("subject = %q，期望 GitHub 数字 ID", identity.Subject)
	}
	if identity.Username != "octocat" || identity.Nickname != "The Octocat" {
		t.Errorf("用户资料错误: %+v", identity)
	}
	if identity.Email != "octocat@github.com" {
		t.Errorf("email 应回退到主邮箱，实际 %q", identity.Email)
	}
}

// TestGitHubProviderAuthCodeURL 授权地址参数
func TestGitHubProviderAuthCodeURL(t *testing.T) {
	provider := NewGitHubProvider("test-client", "test-secret", "http://localhost:8080/auth/github/callback")

	authURL, err := provider.AuthCodeURL("state-xyz", "")
	if err != nil {
		t.Fatalf("生成授权地址失败: %v", err)
	}

	for _, want := range []string{
		"client_id=test-client",
		"redirect_uri=http%3A%2F%2Flocalhost%3A8080%2Fauth%2Fgithub%2Fcallback",
		"state=state-xyz",
		"user%3Aemail",
	} {
		if !strings.Contains(authURL, want) {
			t.Errorf("授权地址缺少 %q: %s", want, authURL)
		}
	}

	if provider.Name() != "github" {
		t.Errorf("Name = %q", provider.Name())
	}
	if provider.DisplayName() != "GitHub" {
		t.Errorf("DisplayName = %q", provider.DisplayName())
	}
	if provider.UsesPKCE() {
		t.Error("GitHub 保持原有流程，不应启用 PKCE")
	}
}

// TestGitHubProviderUnconfigured 未配置 client id 时报错
func TestGitHubProviderUnconfigured(t *testing.T) {
	provider := NewGitHubProvider("", "", "http://localhost/callback")
	if _, err := provider.AuthCodeURL("state", ""); err == nil {
		t.Fatal("未配置 client id 时应报错")
	}
}
