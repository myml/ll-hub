package handlers

import (
	"log"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/wrj97/linglong-hub/internal/auth"
	"github.com/wrj97/linglong-hub/internal/config"
	"github.com/wrj97/linglong-hub/internal/database"
	"github.com/wrj97/linglong-hub/internal/model"
)

// GetUserInfo 获取用户信息
func (h *Handlers) GetUserInfo(c *gin.Context) {
	user, err := h.GetCurrentUser(c)
	if err != nil {
		ErrorResponse(c, 20001, "user not found")
		return
	}
	if user == nil {
		ErrorResponse(c, 40001, "not authenticated")
		return
	}

	SuccessResponse(c, gin.H{
		"id":         user.ID,
		"username":   user.Username,
		"nickname":   user.Nickname,
		"avatar_url": user.AvatarURL,
		"created_at": user.CreatedAt,
	})
}

// GitHubOAuth GitHub OAuth 登录
func (h *Handlers) GitHubOAuth(c *gin.Context) {
	// 从配置中获取 GitHub OAuth 配置（已从环境变量加载）
	cfg, err := config.Load()
	if err != nil {
		ErrorResponse(c, 50001, "failed to load config")
		return
	}

	// 创建 GitHub OAuth 处理器
	oauthHandler := auth.NewGitHubOAuthHandler(
		cfg.GitHub.ClientID,
		cfg.GitHub.ClientSecret,
		cfg.GitHub.RedirectURI,
	)

	// 生成随机 state 参数用于 CSRF 防护
	state, err := generateState()
	if err != nil {
		ErrorResponse(c, 50001, "failed to generate state")
		return
	}

	// 将 state 存储到 cookie 中（用于回调时验证）
	c.SetCookie("oauth_state", state, 300, "/", "", false, true)

	// 重定向到 GitHub 授权页面
	authURL := oauthHandler.GetAuthURL(state)
	c.Redirect(http.StatusTemporaryRedirect, authURL)
}

// GitHubOAuthCallback GitHub OAuth 回调处理
func (h *Handlers) GitHubOAuthCallback(c *gin.Context) {
	// 验证 state 参数（CSRF 防护）
	state := c.Query("state")
	if state == "" {
		ErrorResponse(c, 40001, "missing state parameter")
		return
	}

	// 从 cookie 中获取之前存储的 state
	savedState, err := c.Cookie("oauth_state")
	if err != nil || savedState != state {
		ErrorResponse(c, 40001, "invalid state parameter")
		return
	}

	// 清除 state cookie
	c.SetCookie("oauth_state", "", -1, "/", "", false, true)

	// 从配置中获取 GitHub OAuth 配置
	cfg, err := config.Load()
	if err != nil {
		ErrorResponse(c, 50001, "failed to load config")
		return
	}

	// 创建 GitHub OAuth 处理器
	oauthHandler := auth.NewGitHubOAuthHandler(
		cfg.GitHub.ClientID,
		cfg.GitHub.ClientSecret,
		cfg.GitHub.RedirectURI,
	)

	// 获取授权码
	code := c.Query("code")
	if code == "" {
		ErrorResponse(c, 40001, "missing authorization code")
		return
	}

	// 交换授权码获取 token
	token, err := oauthHandler.ExchangeCode(c.Request.Context(), code)
	if err != nil {
		ErrorResponse(c, 40002, "failed to exchange code: "+err.Error())
		return
	}

	// 获取用户信息
	githubUser, err := oauthHandler.GetUserInfo(c.Request.Context(), token)
	if err != nil {
		ErrorResponse(c, 40003, "failed to get user info: "+err.Error())
		return
	}

	// 创建或更新用户
	user, err := auth.CreateOrUpdateUser(githubUser)
	if err != nil {
		ErrorResponse(c, 50001, "failed to create/update user: "+err.Error())
		return
	}

	// 将用户 ID 存储到 cookie 中，用于后续请求的认证
	c.SetCookie("user_id", strconv.FormatInt(user.ID, 10), 86400*7, "/", "", false, true)

	// 重定向到首页
	c.Redirect(http.StatusTemporaryRedirect, "/")
}

// RepoHandler OSTree 仓库访问
func (h *Handlers) RepoHandler(c *gin.Context) {
	username := c.Param("username")

	// 检查用户是否存在
	var user model.User
	if err := database.DB.Where("username = ?", username).First(&user).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error": "user not found",
		})
		return
	}

	// 获取用户的 Dev 仓库引用列表
	refs, err := h.ostreeManager.ListRefs("dev", username)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to list refs: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"username": username,
		"refs":     refs,
	})
}

// SignIn 登录接口（兼容旧客户端）
// 用户名忽略，密码字段直接作为token返回
func (h *Handlers) SignIn(c *gin.Context) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password" binding:"required"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		ErrorResponse(c, ErrCodeInvalidRequest, "invalid request: "+err.Error())
		return
	}
	log.Println(req)
	// 忽略用户名，直接将密码作为token返回
	SuccessResponse(c, gin.H{
		"token": req.Password,
	})
}
