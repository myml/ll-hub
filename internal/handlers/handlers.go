package handlers

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wrj97/linglong-hub/internal/app"
	"github.com/wrj97/linglong-hub/internal/auth"
	"github.com/wrj97/linglong-hub/internal/config"
	"github.com/wrj97/linglong-hub/internal/database"
	"github.com/wrj97/linglong-hub/internal/model"
	"github.com/wrj97/linglong-hub/internal/ostree"
	"github.com/wrj97/linglong-hub/internal/sign"
)

// 错误码定义
const (
	// 通用错误 10000-19999
	ErrCodeInvalidRequest   = 10001
	ErrCodeFileUploadFailed = 10002
	ErrCodeFileTooLarge     = 10003
	ErrCodeInvalidFileType  = 10004

	// 应用相关错误 20000-29999
	ErrCodeAppNotFound     = 20001
	ErrCodeVersionNotFound = 20002
	ErrCodeVersionExists   = 20003
	ErrCodeUploadFailed    = 20004

	// 用户相关错误 30000-39999
	ErrCodeUserNotFound = 30001
	ErrCodeUserExists   = 30002

	// 认证相关错误 40000-49999
	ErrCodeNotAuthenticated  = 40001
	ErrCodeInvalidToken      = 40002
	ErrCodeTokenExpired      = 40003
	ErrCodeTokenCreateFailed = 40004

	// 系统错误 50000-59999
	ErrCodeInternalError = 50001
	ErrCodeConfigError   = 50002
	ErrCodeDatabaseError = 50003
)

type Handlers struct {
	appManager    *app.Manager
	ostreeManager *ostree.Manager
	signManager   *sign.Manager
}

// New 创建处理器
func New(ostreeManager *ostree.Manager, signManager *sign.Manager, tempDir string, maxFileSize int64) *Handlers {
	return &Handlers{
		appManager:    app.NewManager(ostreeManager, signManager, tempDir, maxFileSize),
		ostreeManager: ostreeManager,
		signManager:   signManager,
	}
}

// Response 统一响应格式
type Response struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}

// SuccessResponse 成功响应
func SuccessResponse(c *gin.Context, data interface{}) {
	c.JSON(http.StatusOK, Response{
		Code:    0,
		Message: "success",
		Data:    data,
	})
}

// ErrorResponse 错误响应
func ErrorResponse(c *gin.Context, code int, message string) {
	c.JSON(http.StatusOK, Response{
		Code:    code,
		Message: message,
	})
}

// generateState 生成随机state用于OAuth CSRF防护
func generateState() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// AuthMiddleware 认证中间件（支持 Bearer Token 和 Cookie 双重认证）
func AuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		var userID int64

		// 方式1: 从 Authorization header 获取 Bearer Token
		authHeader := c.GetHeader("Authorization")
		if authHeader != "" {
			// 提取 Bearer Token
			tokenString := ""
			if len(authHeader) > 7 && authHeader[:7] == "Bearer " {
				tokenString = authHeader[7:]
			}

			// 验证 Token
			if tokenString != "" {
				tokenRecord, err := auth.ValidateAPIToken(tokenString)
				if err == nil {
					// Token 有效，获取用户 ID（Token 拥有用户的所有权限）
					userID = tokenRecord.UserID

					// 更新最后使用时间
					now := time.Now()
					database.DB.Model(&model.Token{}).
						Where("id = ?", tokenRecord.ID).
						Update("last_used_at", &now)
				}
			}
		}

		// 方式2: 从 Cookie 中获取用户 ID（向后兼容）
		if userID == 0 {
			userIDCookie, err := c.Cookie("user_id")
			if err == nil {
				// 验证用户 ID 是否有效
				var user model.User
				if err := database.DB.First(&user, userIDCookie).Error; err == nil {
					userID = user.ID
				} else {
					// 用户不存在，清除 cookie
					c.SetCookie("user_id", "", -1, "/", "", false, true)
				}
			}
		}

		// 如果两种方式都无法获取有效的用户 ID，返回认证失败
		if userID == 0 {
			c.Abort()
			ErrorResponse(c, ErrCodeNotAuthenticated, "not authenticated")
			return
		}

		// 用户有效，设置到上下文中
		c.Set("user_id", userID)
		c.Next()
	}
}

// GetCurrentUser 获取当前用户
func (h *Handlers) GetCurrentUser(c *gin.Context) (*model.User, error) {
	userID, exists := c.Get("user_id")
	if !exists {
		return nil, nil
	}

	var user model.User
	if err := database.DB.First(&user, userID).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

// IndexHandler 首页处理器
func (h *Handlers) IndexHandler(c *gin.Context) {
	c.File("static/index.html")
}

// HealthCheck 健康检查
func (h *Handlers) HealthCheck(c *gin.Context) {
	result := map[string]interface{}{
		"database": "ok",
	}

	// 检查数据库
	if err := database.HealthCheck(); err != nil {
		result["database"] = "error: " + err.Error()
	}

	c.JSON(http.StatusOK, result)
}

// Logout 登出
func (h *Handlers) Logout(c *gin.Context) {
	// 清除 cookie
	c.SetCookie("user_id", "", -1, "/", "", false, true)
	SuccessResponse(c, nil)
}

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

// ListApps 获取应用列表
func (h *Handlers) ListApps(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	channel := c.Query("channel")
	kind := c.Query("kind")
	q := c.Query("q")
	userID := c.Query("user_id")

	query := database.DB.Model(&model.Application{}).Where("deleted_at IS NULL")

	// 按用户过滤
	if userID != "" {
		query = query.Where("user_id = ?", userID)
	}

	// 筛选条件
	if channel != "" {
		query = query.Joins("JOIN app_versions ON applications.id = app_versions.app_id").
			Where("app_versions.channel = ?", channel)
	}
	if kind != "" {
		query = query.Where("kind = ?", kind)
	}
	if q != "" {
		query = query.Where("name LIKE ? OR description LIKE ?", "%"+q+"%", "%"+q+"%")
	}

	// 计算总数
	var total int64
	query.Count(&total)

	// 分页查询
	var apps []model.Application
	offset := (page - 1) * pageSize
	query.Preload("User").Offset(offset).Limit(pageSize).Find(&apps)

	// 批量获取最新版本和版本数量
	appIDs := make([]int64, len(apps))
	for i, a := range apps {
		appIDs[i] = a.ID
	}

	// 获取每个应用的最新版本
	type LatestVersion struct {
		AppID   int64
		Version string
	}
	var latestVersions []LatestVersion
	if len(appIDs) > 0 {
		database.DB.Model(&model.AppVersion{}).
			Select("app_id, version").
			Where("app_id IN ? AND deleted_at IS NULL", appIDs).
			Where("(app_id, created_at) IN (SELECT app_id, MAX(created_at) FROM app_versions WHERE deleted_at IS NULL GROUP BY app_id)").
			Find(&latestVersions)
	}
	latestVersionMap := make(map[int64]string)
	for _, lv := range latestVersions {
		latestVersionMap[lv.AppID] = lv.Version
	}

	// 获取每个应用的版本数量
	type VersionCount struct {
		AppID int64
		Count int64
	}
	var versionCounts []VersionCount
	if len(appIDs) > 0 {
		database.DB.Model(&model.AppVersion{}).
			Select("app_id, count(*) as count").
			Where("app_id IN ? AND deleted_at IS NULL", appIDs).
			Group("app_id").
			Find(&versionCounts)
	}
	versionCountMap := make(map[int64]int64)
	for _, vc := range versionCounts {
		versionCountMap[vc.AppID] = vc.Count
	}

	// 构建响应数据
	items := make([]gin.H, 0, len(apps))
	for _, a := range apps {
		items = append(items, gin.H{
			"id":          a.ID,
			"name":        a.Name,
			"id_str":      a.IDStr,
			"description": a.Description,
			"kind":        a.Kind,
			"base":        a.Base,
			"owner": gin.H{
				"username": a.User.Username,
				"nickname": a.User.Nickname,
			},
			"latest_version": latestVersionMap[a.ID],
			"versions_count": versionCountMap[a.ID],
			"created_at":     a.CreatedAt,
			"updated_at":     a.UpdatedAt,
		})
	}

	SuccessResponse(c, gin.H{
		"total":     total,
		"page":      page,
		"page_size": pageSize,
		"items":     items,
	})
}

// SearchApps 搜索应用
func (h *Handlers) SearchApps(c *gin.Context) {
	// 使用 ListApps 的逻辑
	h.ListApps(c)
}

// GetApp 获取应用详情
func (h *Handlers) GetApp(c *gin.Context) {
	appID, _ := strconv.ParseInt(c.Param("id"), 10, 64)

	var app model.Application
	if err := database.DB.Preload("User").First(&app, appID).Error; err != nil {
		ErrorResponse(c, 30001, "app not found")
		return
	}

	SuccessResponse(c, gin.H{
		"id":          app.ID,
		"name":        app.Name,
		"id_str":      app.IDStr,
		"description": app.Description,
		"kind":        app.Kind,
		"base":        app.Base,
		"owner": gin.H{
			"id":         app.User.ID,
			"username":   app.User.Username,
			"nickname":   app.User.Nickname,
			"avatar_url": app.User.AvatarURL,
		},
		"created_at": app.CreatedAt,
		"updated_at": app.UpdatedAt,
	})
}

// ListAppVersions 获取应用版本列表
func (h *Handlers) ListAppVersions(c *gin.Context) {
	appID, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))

	// 验证应用是否存在
	var app model.Application
	if err := database.DB.First(&app, appID).Error; err != nil {
		ErrorResponse(c, 30001, "app not found")
		return
	}

	// 查询版本
	query := database.DB.Model(&model.AppVersion{}).
		Where("app_id = ? AND deleted_at IS NULL", appID)

	var total int64
	query.Count(&total)

	var versions []model.AppVersion
	offset := (page - 1) * pageSize
	query.Order("created_at DESC").Offset(offset).Limit(pageSize).Find(&versions)

	// 构建响应数据
	items := make([]gin.H, 0, len(versions))
	for _, v := range versions {
		items = append(items, gin.H{
			"id":          v.ID,
			"version":     v.Version,
			"channel":     v.Channel,
			"arch":        v.Arch,
			"module":      v.Module,
			"size":        v.Size,
			"commit_id":   v.CommitID,
			"created_at":  v.CreatedAt,
			"uploaded_at": v.UploadedAt,
		})
	}

	SuccessResponse(c, gin.H{
		"total":     total,
		"page":      page,
		"page_size": pageSize,
		"items":     items,
	})
}

// UploadApp 上传应用
func (h *Handlers) UploadApp(c *gin.Context) {
	// 获取当前用户
	user, err := h.GetCurrentUser(c)
	if err != nil || user == nil {
		ErrorResponse(c, 40001, "not authenticated")
		return
	}

	// 获取上传的文件
	file, err := c.FormFile("file")
	if err != nil {
		ErrorResponse(c, 10001, "failed to get uploaded file: "+err.Error())
		return
	}

	// 调用应用管理器上传
	app, version, err := h.appManager.Upload(user.ID, user.Username, file)
	if err != nil {
		ErrorResponse(c, 30001, "failed to upload app: "+err.Error())
		return
	}

	// 返回成功响应
	SuccessResponse(c, gin.H{
		"app_id":     app.ID,
		"version_id": version.ID,
		"name":       app.Name,
		"version":    version.Version,
		"channel":    version.Channel,
		"arch":       version.Arch,
		"module":     version.Module,
		"commit_id":  version.CommitID,
		"size":       version.Size,
	})
}

// DeleteAppVersion 删除应用版本
func (h *Handlers) DeleteAppVersion(c *gin.Context) {
	user, err := h.GetCurrentUser(c)
	if err != nil || user == nil {
		ErrorResponse(c, 40001, "not authenticated")
		return
	}

	appID, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	versionID, _ := strconv.ParseInt(c.Param("version_id"), 10, 64)

	// 删除版本
	if err := h.appManager.DeleteVersion(user.ID, appID, versionID); err != nil {
		ErrorResponse(c, 30001, "failed to delete version: "+err.Error())
		return
	}

	SuccessResponse(c, nil)
}

// DeleteApp 删除应用及其所有版本
func (h *Handlers) DeleteApp(c *gin.Context) {
	user, err := h.GetCurrentUser(c)
	if err != nil || user == nil {
		ErrorResponse(c, 40001, "not authenticated")
		return
	}

	appID, _ := strconv.ParseInt(c.Param("id"), 10, 64)

	// 删除应用
	if err := h.appManager.DeleteApp(user.ID, appID); err != nil {
		ErrorResponse(c, 30001, "failed to delete app: "+err.Error())
		return
	}

	SuccessResponse(c, nil)
}

// ListTokens 获取 Token 列表
func (h *Handlers) ListTokens(c *gin.Context) {
	user, err := h.GetCurrentUser(c)
	if err != nil || user == nil {
		ErrorResponse(c, 40001, "not authenticated")
		return
	}

	var tokens []model.Token
	database.DB.Where("user_id = ? AND deleted_at IS NULL", user.ID).Find(&tokens)

	items := make([]gin.H, 0, len(tokens))
	for _, t := range tokens {
		items = append(items, gin.H{
			"id":           t.ID,
			"name":         t.Name,
			"created_at":   t.CreatedAt,
			"last_used_at": t.LastUsedAt,
			"expires_at":   t.ExpiresAt,
		})
	}

	SuccessResponse(c, gin.H{
		"items": items,
	})
}

// CreateToken 创建 Token
func (h *Handlers) CreateToken(c *gin.Context) {
	user, err := h.GetCurrentUser(c)
	if err != nil || user == nil {
		ErrorResponse(c, 40001, "not authenticated")
		return
	}

	var req struct {
		Name       string `json:"name" binding:"required"`
		ExpireDays int    `json:"expire_days"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		ErrorResponse(c, 10001, "invalid request: "+err.Error())
		return
	}

	// 创建 Token（Token 拥有用户的所有权限）
	token, err := auth.CreateToken(user.ID, req.Name, "", req.ExpireDays)
	if err != nil {
		ErrorResponse(c, 40001, "failed to create token: "+err.Error())
		return
	}

	SuccessResponse(c, gin.H{
		"id":           token.ID,
		"name":         token.Name,
		"token":        token.TokenHash,
		"created_at":   token.CreatedAt,
		"last_used_at": token.LastUsedAt,
		"expires_at":   token.ExpiresAt,
	})
}

// DeleteToken 删除 Token
func (h *Handlers) DeleteToken(c *gin.Context) {
	user, err := h.GetCurrentUser(c)
	if err != nil || user == nil {
		ErrorResponse(c, 40001, "not authenticated")
		return
	}

	tokenID, _ := strconv.ParseInt(c.Param("id"), 10, 64)

	// 验证 token 属于当前用户
	var token model.Token
	if err := database.DB.Where("id = ? AND user_id = ?", tokenID, user.ID).First(&token).Error; err != nil {
		ErrorResponse(c, 40001, "token not found")
		return
	}

	// 撤销 token
	if err := auth.RevokeToken(tokenID); err != nil {
		ErrorResponse(c, 40001, "failed to delete token: "+err.Error())
		return
	}

	SuccessResponse(c, nil)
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

// FuzzySearchReq 模糊搜索请求
type FuzzySearchReq struct {
	AppID    string `json:"appId"`
	Arch     string `json:"arch"`
	Channel  string `json:"channel"`
	RepoName string `json:"repoName"`
	Version  string `json:"version"`
}

// RegisterStruct 注册结构体（响应格式）
type RegisterStruct struct {
	AppID       string `json:"appId"`
	Arch        string `json:"arch"`
	Base        string `json:"base"`
	Channel     string `json:"channel"`
	Description string `json:"description"`
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Module      string `json:"module"`
	Name        string `json:"name"`
	RepoName    string `json:"repoName"`
	Runtime     string `json:"runtime"`
	Size        int64  `json:"size"`
	UabURL      string `json:"uabUrl"`
	Version     string `json:"version"`
}

// FuzzySearchApp 模糊查找App（兼容客户端接口）
func (h *Handlers) FuzzySearchApp(c *gin.Context) {
	var req FuzzySearchReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"code": 10001,
			"msg":  "invalid request: " + err.Error(),
		})
		return
	}

	// 构建查询
	query := database.DB.Model(&model.Application{}).
		Joins("JOIN app_versions ON applications.id = app_versions.app_id").
		Where("applications.deleted_at IS NULL AND app_versions.deleted_at IS NULL")

	// 按 appId 模糊匹配
	if req.AppID != "" {
		query = query.Where("applications.id_str LIKE ?", "%"+req.AppID+"%")
	}
	// 按 arch 过滤
	if req.Arch != "" {
		query = query.Where("app_versions.arch = ?", req.Arch)
	}
	// 按 channel 过滤
	if req.Channel != "" {
		query = query.Where("app_versions.channel = ?", req.Channel)
	}
	// 按 version 过滤
	if req.Version != "" {
		query = query.Where("app_versions.version LIKE ?", "%"+req.Version+"%")
	}

	// 查询结果
	var results []struct {
		model.Application
		Version string `gorm:"column:version"`
		Channel string `gorm:"column:channel"`
		Arch    string `gorm:"column:arch"`
		Module  string `gorm:"column:module"`
		Size    int64  `gorm:"column:size"`
	}

	if err := query.Select("applications.*, app_versions.version, app_versions.channel, app_versions.arch, app_versions.module, app_versions.size").
		Find(&results).Error; err != nil {
		c.JSON(http.StatusOK, gin.H{
			"code": 50001,
			"msg":  "query failed: " + err.Error(),
		})
		return
	}

	// 构建响应
	items := make([]RegisterStruct, 0, len(results))
	for _, r := range results {
		items = append(items, RegisterStruct{
			AppID:       r.IDStr,
			Arch:        r.Arch,
			Base:        r.Base,
			Channel:     r.Channel,
			Description: r.Description,
			ID:          r.IDStr,
			Kind:        r.Kind,
			Module:      r.Module,
			Name:        r.Name,
			RepoName:    "myml",
			Runtime:     "",
			Size:        r.Size,
			UabURL:      "",
			Version:     r.Version,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 200,
		"msg":  "success",
		"data": items,
	})
}
