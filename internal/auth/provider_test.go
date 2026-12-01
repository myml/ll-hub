package auth

import (
	"testing"

	"github.com/wrj97/linglong-hub/internal/config"
)

// TestInitProviders 根据配置构建登录提供方注册表
func TestInitProviders(t *testing.T) {
	t.Cleanup(ResetProviders)

	cases := []struct {
		name      string
		cfg       *config.Config
		wantNames []string
		wantErr   bool
	}{
		{
			name: "只启用 GitHub",
			cfg: &config.Config{GitHub: config.GitHubConfig{
				Enabled: true, ClientID: "id", ClientSecret: "secret",
				RedirectURI: "http://localhost:8080/auth/github/callback",
			}},
			wantNames: []string{"github"},
		},
		{
			name: "只启用 OIDC",
			cfg: &config.Config{OIDC: config.OIDCConfig{
				Enabled: true, Issuer: "https://gitlab.com", ClientID: "id",
				ClientSecret: "secret", RedirectURI: "http://localhost:8080/auth/oidc/callback",
				DisplayName: "GitLab", Scopes: []string{"openid", "profile", "email"},
				GroupsClaim: "groups", PKCE: true, UseUserInfo: true,
			}},
			wantNames: []string{"oidc"},
		},
		{
			name: "两者都启用",
			cfg: &config.Config{
				GitHub: config.GitHubConfig{
					Enabled: true, ClientID: "id", ClientSecret: "secret",
					RedirectURI: "http://localhost:8080/auth/github/callback",
				},
				OIDC: config.OIDCConfig{
					Enabled: true, Issuer: "https://gitlab.com", ClientID: "id",
					ClientSecret: "secret", RedirectURI: "http://localhost:8080/auth/oidc/callback",
					DisplayName: "GitLab", Scopes: []string{"openid"},
					GroupsClaim: "groups", PKCE: true, UseUserInfo: true,
				},
			},
			wantNames: []string{"github", "oidc"},
		},
		{
			name:    "都没启用",
			cfg:     &config.Config{},
			wantErr: true,
		},
		{
			name: "OIDC 配置非法",
			cfg: &config.Config{OIDC: config.OIDCConfig{
				Enabled: true, ClientID: "id", ClientSecret: "secret",
				RedirectURI: "http://localhost:8080/auth/oidc/callback",
				Scopes:      []string{"profile"},
			}},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := InitProviders(tc.cfg)
			if tc.wantErr {
				if err == nil {
					t.Fatal("期望报错，但没有")
				}
				return
			}
			if err != nil {
				t.Fatalf("初始化失败: %v", err)
			}

			providers := Providers()
			if len(providers) != len(tc.wantNames) {
				t.Fatalf("期望 %d 个提供方，实际 %d", len(tc.wantNames), len(providers))
			}
			for i, want := range tc.wantNames {
				if providers[i].Name() != want {
					t.Errorf("第 %d 个提供方 = %q，期望 %q", i, providers[i].Name(), want)
				}
				if providers[i].DisplayName() == "" {
					t.Errorf("提供方 %q 缺少展示名", want)
				}
			}
		})
	}
}

// TestGetProvider OIDC 展示名与路由名分离：路由固定为 oidc，按钮文案可配置
func TestGetProvider(t *testing.T) {
	t.Cleanup(ResetProviders)

	cfg := &config.Config{OIDC: config.OIDCConfig{
		Enabled: true, Issuer: "https://gitlab.example.com", ClientID: "id",
		ClientSecret: "secret", RedirectURI: "http://localhost:8080/auth/oidc/callback",
		DisplayName: "公司统一登录", Scopes: []string{"openid"},
		GroupsClaim: "groups", PKCE: true, UseUserInfo: true,
	}}
	if err := InitProviders(cfg); err != nil {
		t.Fatalf("初始化失败: %v", err)
	}

	provider, ok := GetProvider("oidc")
	if !ok {
		t.Fatal("未注册 oidc 提供方")
	}
	if provider.DisplayName() != "公司统一登录" {
		t.Errorf("DisplayName = %q", provider.DisplayName())
	}

	if _, ok := GetProvider("github"); ok {
		t.Error("未启用 GitHub 时不应能取到 github 提供方")
	}
}
