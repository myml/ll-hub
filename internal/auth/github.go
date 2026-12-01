package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/github"
)

const (
	// githubProviderName GitHub 提供方标识，对应 /auth/github 与 users.provider
	githubProviderName = "github"
	githubAPIBaseURL   = "https://api.github.com"
	// githubTimeout 访问 GitHub API 的超时时间
	githubTimeout = 15 * time.Second
)

// GitHubUser GitHub 用户信息（/user 接口返回）
type GitHubUser struct {
	Login     string `json:"login"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
	Email     string `json:"email"`
	ID        int64  `json:"id"`
}

// GitHubEmail GitHub /user/emails 接口返回的单条邮箱
type GitHubEmail struct {
	Email    string `json:"email"`
	Primary  bool   `json:"primary"`
	Verified bool   `json:"verified"`
}

// GitHubProvider GitHub OAuth 2.0 提供方
//
// GitHub 没有实现 OpenID Connect：没有 id_token、没有 discovery，用户信息
// 只能通过受限的 REST 接口获取。因此它保留一份专门实现，但对外暴露的
// 仍然是统一的 Provider 接口，上层无需区分。
type GitHubProvider struct {
	config *oauth2.Config
	// apiBaseURL 便于测试替换为 httptest 服务
	apiBaseURL string
}

// NewGitHubProvider 创建 GitHub 登录提供方
func NewGitHubProvider(clientID, clientSecret, redirectURL string) *GitHubProvider {
	return &GitHubProvider{
		config: &oauth2.Config{
			ClientID:     clientID,
			ClientSecret: clientSecret,
			RedirectURL:  redirectURL,
			Scopes:       []string{"user:email"},
			Endpoint:     github.Endpoint,
		},
		apiBaseURL: githubAPIBaseURL,
	}
}

// Name 实现 Provider
func (p *GitHubProvider) Name() string { return githubProviderName }

// DisplayName 实现 Provider
func (p *GitHubProvider) DisplayName() string { return "GitHub" }

// UsesPKCE GitHub 走原有流程，不启用 PKCE
func (p *GitHubProvider) UsesPKCE() bool { return false }

// AuthCodeURL 实现 Provider
func (p *GitHubProvider) AuthCodeURL(state, _ string) (string, error) {
	if p.config.ClientID == "" {
		return "", fmt.Errorf("github client id is not configured")
	}
	return p.config.AuthCodeURL(state), nil
}

// Exchange 实现 Provider：授权码 → access token → /user
func (p *GitHubProvider) Exchange(ctx context.Context, code, _ string) (*Identity, error) {
	ctx, cancel := context.WithTimeout(ctx, githubTimeout)
	defer cancel()

	token, err := p.config.Exchange(ctx, code)
	if err != nil {
		return nil, fmt.Errorf("failed to exchange code: %w", err)
	}

	user, err := p.getUserInfo(ctx, token)
	if err != nil {
		return nil, err
	}

	identity := &Identity{
		Provider:  p.Name(),
		Subject:   strconv.FormatInt(user.ID, 10),
		Username:  user.Login,
		Nickname:  user.Name,
		AvatarURL: user.AvatarURL,
		Email:     user.Email,
	}

	// GitHub 的 /user 接口在用户隐藏邮箱时返回空，额外查一次主邮箱（尽力而为）
	if identity.Email == "" {
		if email, err := p.getPrimaryEmail(ctx, token); err == nil && email != "" {
			identity.Email = email
		}
	}

	return identity, nil
}

// getUserInfo 获取 GitHub 用户信息
func (p *GitHubProvider) getUserInfo(ctx context.Context, token *oauth2.Token) (*GitHubUser, error) {
	var user GitHubUser
	if err := p.getJSON(ctx, token, "/user", &user); err != nil {
		return nil, err
	}
	if user.ID == 0 {
		return nil, fmt.Errorf("failed to get user info: empty user id")
	}
	return &user, nil
}

// getPrimaryEmail 获取主邮箱（需要 user:email scope）
func (p *GitHubProvider) getPrimaryEmail(ctx context.Context, token *oauth2.Token) (string, error) {
	var emails []GitHubEmail
	if err := p.getJSON(ctx, token, "/user/emails", &emails); err != nil {
		return "", err
	}
	for _, e := range emails {
		if e.Primary && e.Verified {
			return e.Email, nil
		}
	}
	return "", nil
}

// getJSON 带 access token 请求 GitHub API 并解析 JSON
func (p *GitHubProvider) getJSON(ctx context.Context, token *oauth2.Token, path string, out interface{}) error {
	client := p.config.Client(ctx, token)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.apiBaseURL+path, nil)
	if err != nil {
		return fmt.Errorf("failed to build request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to call github api %s: %w", path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("github api %s returned %d: %s", path, resp.StatusCode, string(body))
	}

	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("failed to parse github api %s response: %w", path, err)
	}
	return nil
}
