package handlers

import (
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/wrj97/linglong-hub/internal/auth"
	"github.com/wrj97/linglong-hub/internal/database"
	"github.com/wrj97/linglong-hub/internal/model"
	"golang.org/x/oauth2"
)

const (
	// oauthStateCookie 存放 OAuth state 的 Cookie 名（CSRF 防护）
	oauthStateCookie = "oauth_state"
	// pkceVerifierCookie 存放 PKCE code_verifier 的 Cookie 名
	pkceVerifierCookie = "oauth_pkce_verifier"
	// userIDCookie 登录成功后写入的用户 ID Cookie
	userIDCookie = "user_id"
	// userIDCookieTTL 登录态有效期（秒），7 天
	userIDCookieTTL = 86400 * 7
	// authFlowCookieTTL 登录流程中间态 Cookie 的有效期（秒），5 分钟
	authFlowCookieTTL = 300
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
		"provider":   user.Provider,
		"created_at": user.CreatedAt,
	})
}

// AuthProvidersHandler 返回已启用的登录方式（GET /api/auth/providers）
//
// 前端据此动态渲染登录按钮，新增提供方时前端无需改动。
func (h *Handlers) AuthProvidersHandler(c *gin.Context) {
	providers := auth.Providers()

	list := make([]gin.H, 0, len(providers))
	for _, provider := range providers {
		list = append(list, gin.H{
			"name":         provider.Name(),
			"display_name": provider.DisplayName(),
			"login_url":    "/auth/" + provider.Name(),
		})
	}

	SuccessResponse(c, gin.H{"providers": list})
}

// LoginHandler 登录入口（GET /auth/:provider）
//
// 生成 state（防 CSRF）与可选的 PKCE code_verifier，写入 HttpOnly Cookie 后
// 跳转到身份提供方的授权页。
func (h *Handlers) LoginHandler(c *gin.Context) {
	provider, ok := auth.GetProvider(c.Param("provider"))
	if !ok {
		ErrorResponse(c, ErrCodeInvalidRequest, "unknown login provider")
		return
	}

	state, err := generateState()
	if err != nil {
		ErrorResponse(c, ErrCodeInternalError, "failed to generate state")
		return
	}
	// state 带上 provider 前缀，防止一个提供方签发的 state 被用于另一个提供方
	state = provider.Name() + ":" + state

	codeVerifier := ""
	if provider.UsesPKCE() {
		codeVerifier = oauth2.GenerateVerifier()
		c.SetCookie(pkceVerifierCookie, codeVerifier, authFlowCookieTTL, "/", "", false, true)
	}

	authURL, err := provider.AuthCodeURL(state, codeVerifier)
	if err != nil {
		log.Printf("生成 %s 授权地址失败：%v", provider.Name(), err)
		ErrorResponse(c, ErrCodeInternalError, "failed to build authorization url")
		return
	}

	c.SetCookie(oauthStateCookie, state, authFlowCookieTTL, "/", "", false, true)
	c.Redirect(http.StatusTemporaryRedirect, authURL)
}

// LoginCallbackHandler 登录回调（GET /auth/:provider/callback）
func (h *Handlers) LoginCallbackHandler(c *gin.Context) {
	provider, ok := auth.GetProvider(c.Param("provider"))
	if !ok {
		ErrorResponse(c, ErrCodeInvalidRequest, "unknown login provider")
		return
	}

	// 用户取消授权时 IdP 会带回 error 参数
	if idpErr := c.Query("error"); idpErr != "" {
		desc := c.Query("error_description")
		if desc != "" {
			idpErr += ": " + desc
		}
		ErrorResponse(c, ErrCodeNotAuthenticated, "authorization failed: "+idpErr)
		return
	}

	// 校验 state（CSRF 防护）
	state := c.Query("state")
	if state == "" {
		ErrorResponse(c, ErrCodeNotAuthenticated, "missing state parameter")
		return
	}

	savedState, err := c.Cookie(oauthStateCookie)
	if err != nil || savedState == "" || savedState != state {
		ErrorResponse(c, ErrCodeNotAuthenticated, "invalid state parameter")
		return
	}
	if !strings.HasPrefix(state, provider.Name()+":") {
		ErrorResponse(c, ErrCodeNotAuthenticated, "state does not match login provider")
		return
	}

	// 中间态 Cookie 一次性使用，立即清除
	c.SetCookie(oauthStateCookie, "", -1, "/", "", false, true)

	codeVerifier := ""
	if provider.UsesPKCE() {
		codeVerifier, _ = c.Cookie(pkceVerifierCookie)
		c.SetCookie(pkceVerifierCookie, "", -1, "/", "", false, true)
	}

	code := c.Query("code")
	if code == "" {
		ErrorResponse(c, ErrCodeNotAuthenticated, "missing authorization code")
		return
	}

	identity, err := provider.Exchange(c.Request.Context(), code, codeVerifier)
	if err != nil {
		log.Printf("%s 登录失败：%v", provider.Name(), err)
		ErrorResponse(c, ErrCodeNotAuthenticated, "failed to exchange authorization code: "+err.Error())
		return
	}

	user, err := auth.UpsertUser(identity)
	if err != nil {
		log.Printf("%s 用户落库失败：%v", provider.Name(), err)
		ErrorResponse(c, ErrCodeInternalError, "failed to create/update user")
		return
	}

	log.Printf("用户登录成功：id=%d username=%s provider=%s", user.ID, user.Username, provider.Name())

	// 将用户 ID 存储到 cookie 中，用于后续请求的认证
	c.SetCookie(userIDCookie, strconv.FormatInt(user.ID, 10), userIDCookieTTL, "/", "", false, true)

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

	// 获取用户仓库的引用列表
	refs, err := h.ostreeManager.ListRefs(username)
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
