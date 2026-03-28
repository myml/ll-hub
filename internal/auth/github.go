package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"

	"github.com/wrj97/linglong-hub/internal/database"
	"github.com/wrj97/linglong-hub/internal/model"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/github"
)

// GitHubUser GitHub 用户信息
type GitHubUser struct {
	Login     string `json:"login"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
	ID        int    `json:"id"`
}

// GitHubOAuthHandler GitHub OAuth 处理器
type GitHubOAuthHandler struct {
	config *oauth2.Config
}

// NewGitHubOAuthHandler 创建 GitHub OAuth 处理器
func NewGitHubOAuthHandler(clientID, clientSecret, redirectURL string) *GitHubOAuthHandler {
	return &GitHubOAuthHandler{
		config: &oauth2.Config{
			ClientID:     clientID,
			ClientSecret: clientSecret,
			RedirectURL:  redirectURL,
			Scopes:       []string{"user:email"},
			Endpoint:     github.Endpoint,
		},
	}
}

// GetAuthURL 获取授权 URL
func (h *GitHubOAuthHandler) GetAuthURL(state string) string {
	return h.config.AuthCodeURL(state)
}

// ExchangeCode 交换授权码获取 token
func (h *GitHubOAuthHandler) ExchangeCode(ctx context.Context, code string) (*oauth2.Token, error) {
	return h.config.Exchange(ctx, code)
}

// GetUserInfo 获取 GitHub 用户信息
func (h *GitHubOAuthHandler) GetUserInfo(ctx context.Context, token *oauth2.Token) (*GitHubUser, error) {
	client := h.config.Client(ctx, token)
	resp, err := client.Get("https://api.github.com/user")
	if err != nil {
		return nil, fmt.Errorf("failed to get user info: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	var user GitHubUser
	if err := json.Unmarshal(body, &user); err != nil {
		return nil, fmt.Errorf("failed to parse user info: %w", err)
	}

	return &user, nil
}

// CreateOrUpdateUser 创建或更新用户
func CreateOrUpdateUser(githubUser *GitHubUser) (*model.User, error) {
	var user model.User

	// 根据 GitHub ID 查找用户
	githubIDStr := fmt.Sprintf("%d", githubUser.ID)
	err := database.DB.Where("github_id = ?", githubIDStr).First(&user).Error

	if err != nil {
		// 用户不存在，创建新用户
		// 生成唯一的 username
		username := generateUsername(githubUser.Login)

		user = model.User{
			GithubID:  githubIDStr,
			Username:  username,
			Nickname:  githubUser.Name,
			AvatarURL: githubUser.AvatarURL,
		}

		if err := database.DB.Create(&user).Error; err != nil {
			// 如果 username 冲突，尝试其他变体
			for i := 1; i < 100; i++ {
				user.Username = fmt.Sprintf("%s%d", username, i)
				if err := database.DB.Create(&user).Error; err == nil {
					break
				}
				if i == 99 {
					return nil, fmt.Errorf("failed to create user after 100 attempts")
				}
			}
		}
	} else {
		// 用户已存在，更新信息
		user.Nickname = githubUser.Name
		user.AvatarURL = githubUser.AvatarURL
		if err := database.DB.Save(&user).Error; err != nil {
			return nil, fmt.Errorf("failed to update user: %w", err)
		}
	}

	return &user, nil
}

// generateUsername 生成唯一的用户名
func generateUsername(login string) string {
	// 移除特殊字符，只保留字母数字和下划线
	reg := regexp.MustCompile(`[^a-zA-Z0-9_]`)
	username := reg.ReplaceAllString(login, "")
	// 如果为空，使用默认名称
	if username == "" {
		username = "user"
	}
	return username
}
