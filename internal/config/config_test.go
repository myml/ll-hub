package config

import (
	"strings"
	"testing"
)

// clearAuthEnv 清空登录相关的环境变量，避免宿主机环境影响测试
func clearAuthEnv(t *testing.T) {
	t.Helper()

	for _, key := range []string{
		"GITHUB_ENABLED", "GITHUB_CLIENT_ID", "GITHUB_CLIENT_SECRET", "GITHUB_REDIRECT_URI",
		"OIDC_ENABLED", "OIDC_ISSUER", "OIDC_CLIENT_ID", "OIDC_CLIENT_SECRET",
		"OIDC_REDIRECT_URI", "OIDC_DISPLAY_NAME", "OIDC_SCOPES",
		"OIDC_GROUPS_CLAIM", "OIDC_PKCE", "OIDC_USE_USERINFO",
	} {
		t.Setenv(key, "")
	}
}

// TestLoadNoProvider 既没配 GitHub 也没配 OIDC 时应启动失败
func TestLoadNoProvider(t *testing.T) {
	clearAuthEnv(t)

	if _, err := Load(); err == nil {
		t.Fatal("未配置任何登录方式时应报错")
	} else if !strings.Contains(err.Error(), "no login provider configured") {
		t.Fatalf("错误信息应提示未配置登录方式，实际: %v", err)
	}
}

// TestLoadGitHubOnly 只配置 GitHub（向后兼容：未设 GITHUB_ENABLED 也算启用）
func TestLoadGitHubOnly(t *testing.T) {
	clearAuthEnv(t)
	t.Setenv("GITHUB_CLIENT_ID", "gh-id")
	t.Setenv("GITHUB_CLIENT_SECRET", "gh-secret")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	if !cfg.GitHub.Enabled {
		t.Error("配置了 GITHUB_CLIENT_ID 应默认启用 GitHub 登录")
	}
	if cfg.OIDC.Enabled {
		t.Error("未配置 OIDC 时不应启用 OIDC")
	}
	if cfg.GitHub.RedirectURI != "http://localhost:8080/auth/github/callback" {
		t.Errorf("默认回调地址错误: %q", cfg.GitHub.RedirectURI)
	}
}

// TestLoadOIDCOnly 关闭 GitHub，仅启用 OIDC
func TestLoadOIDCOnly(t *testing.T) {
	clearAuthEnv(t)
	t.Setenv("GITHUB_ENABLED", "false")
	t.Setenv("OIDC_ENABLED", "true")
	t.Setenv("OIDC_ISSUER", "https://gitlab.com/")
	t.Setenv("OIDC_CLIENT_ID", "oidc-id")
	t.Setenv("OIDC_CLIENT_SECRET", "oidc-secret")
	t.Setenv("OIDC_DISPLAY_NAME", "GitLab")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	if cfg.GitHub.Enabled {
		t.Error("GITHUB_ENABLED=false 时不应启用 GitHub")
	}
	if !cfg.OIDC.Enabled {
		t.Error("OIDC 应启用")
	}
	if cfg.OIDC.Issuer != "https://gitlab.com" {
		t.Errorf("issuer 应去掉末尾斜杠，实际 %q", cfg.OIDC.Issuer)
	}
	if cfg.OIDC.DisplayName != "GitLab" {
		t.Errorf("DisplayName = %q", cfg.OIDC.DisplayName)
	}
	if cfg.OIDC.RedirectURI != "http://localhost:8080/auth/oidc/callback" {
		t.Errorf("默认回调地址错误: %q", cfg.OIDC.RedirectURI)
	}
	if strings.Join(cfg.OIDC.Scopes, ",") != "openid,profile,email" {
		t.Errorf("默认 scopes 错误: %v", cfg.OIDC.Scopes)
	}
	if cfg.OIDC.GroupsClaim != "groups" || !cfg.OIDC.PKCE || !cfg.OIDC.UseUserInfo {
		t.Errorf("OIDC 默认值错误: %+v", cfg.OIDC)
	}
}

// TestLoadBothProviders 同时启用 GitHub 与 OIDC
func TestLoadBothProviders(t *testing.T) {
	clearAuthEnv(t)
	t.Setenv("GITHUB_ENABLED", "true")
	t.Setenv("GITHUB_CLIENT_ID", "gh-id")
	t.Setenv("GITHUB_CLIENT_SECRET", "gh-secret")
	t.Setenv("OIDC_ENABLED", "true")
	t.Setenv("OIDC_ISSUER", "https://keycloak.example.com/realms/main")
	t.Setenv("OIDC_CLIENT_ID", "oidc-id")
	t.Setenv("OIDC_CLIENT_SECRET", "oidc-secret")
	t.Setenv("OIDC_SCOPES", "openid, profile, email, groups")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	if !cfg.GitHub.Enabled || !cfg.OIDC.Enabled {
		t.Fatalf("两种登录方式都应启用: %+v %+v", cfg.GitHub, cfg.OIDC)
	}
	if len(cfg.OIDC.Scopes) != 4 || cfg.OIDC.Scopes[3] != "groups" {
		t.Errorf("scope 解析错误: %v", cfg.OIDC.Scopes)
	}
}

// TestLoadOIDCInvalid 各种非法 OIDC 配置
func TestLoadOIDCInvalid(t *testing.T) {
	cases := []struct {
		name    string
		env     map[string]string
		wantErr string
	}{
		{
			name:    "缺少 issuer",
			env:     map[string]string{"OIDC_CLIENT_ID": "id", "OIDC_CLIENT_SECRET": "s"},
			wantErr: "OIDC_ISSUER is required",
		},
		{
			name:    "issuer 不是 URL",
			env:     map[string]string{"OIDC_ISSUER": "gitlab.com", "OIDC_CLIENT_ID": "id", "OIDC_CLIENT_SECRET": "s"},
			wantErr: "must be an absolute http(s) URL",
		},
		{
			name:    "缺少 client id",
			env:     map[string]string{"OIDC_ISSUER": "https://gitlab.com", "OIDC_CLIENT_SECRET": "s"},
			wantErr: "OIDC_CLIENT_ID is required",
		},
		{
			name:    "缺少 client secret",
			env:     map[string]string{"OIDC_ISSUER": "https://gitlab.com", "OIDC_CLIENT_ID": "id"},
			wantErr: "OIDC_CLIENT_SECRET is required",
		},
		{
			name:    "scopes 缺少 openid",
			env:     map[string]string{"OIDC_ISSUER": "https://gitlab.com", "OIDC_CLIENT_ID": "id", "OIDC_CLIENT_SECRET": "s", "OIDC_SCOPES": "profile,email"},
			wantErr: "must contain the openid scope",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearAuthEnv(t)
			t.Setenv("OIDC_ENABLED", "true")
			for key, value := range tc.env {
				t.Setenv(key, value)
			}

			_, err := Load()
			if err == nil {
				t.Fatalf("期望报错，但没有")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("错误信息应包含 %q，实际: %v", tc.wantErr, err)
			}
		})
	}
}

// TestLoadGitHubEnabledWithoutCredentials 显式启用 GitHub 但缺少凭据
func TestLoadGitHubEnabledWithoutCredentials(t *testing.T) {
	clearAuthEnv(t)
	t.Setenv("GITHUB_ENABLED", "true")

	if _, err := Load(); err == nil {
		t.Fatal("启用 GitHub 但缺少凭据时应报错")
	} else if !strings.Contains(err.Error(), "GITHUB_CLIENT_ID is required") {
		t.Fatalf("错误信息不符: %v", err)
	}
}
