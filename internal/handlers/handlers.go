package handlers

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wrj97/linglong-hub/internal/app"
	"github.com/wrj97/linglong-hub/internal/auth"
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

	// 上传任务相关错误 60000-69999
	ErrCodeTaskNotFound      = 60001
	ErrCodeTaskInvalidState  = 60002
	ErrCodeTaskCreateFailed  = 60003
	ErrCodeTaskUpdateFailed  = 60004
	ErrCodeFileUploadFailed2 = 60005
)

type Handlers struct {
	appManager    *app.Manager
	ostreeManager *ostree.Manager
	signManager   *sign.Manager
}

// New 创建处理器
func New(ostreeManager *ostree.Manager, signManager *sign.Manager, tempDir string, maxFileSize int64, allowedTypes []string) *Handlers {
	return &Handlers{
		appManager:    app.NewManager(ostreeManager, signManager, tempDir, maxFileSize, allowedTypes),
		ostreeManager: ostreeManager,
		signManager:   signManager,
	}
}

// Response 统一响应格式（符合swagger.json中的api.JSONResult定义）
type Response struct {
	Code    int         `json:"code"`
	Msg     string      `json:"msg"`
	Data    interface{} `json:"data,omitempty"`
	TraceID string      `json:"trace_id,omitempty"`
}

// SuccessResponse 成功响应
func SuccessResponse(c *gin.Context, data interface{}) {
	c.JSON(http.StatusOK, Response{
		Code: 200,
		Msg:  "success",
		Data: data,
	})
}

// ErrorResponse 错误响应
func ErrorResponse(c *gin.Context, code int, msg string) {
	c.JSON(http.StatusOK, Response{
		Code: code,
		Msg:  msg,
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

// AuthMiddleware 认证中间件（支持 Bearer Token、X-Token 和 Cookie 三重认证）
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

		// 方式2: 从 X-Token header 获取 token
		if userID == 0 {
			tokenString := c.GetHeader("X-Token")
			if tokenString != "" {
				tokenRecord, err := auth.ValidateAPIToken(tokenString)
				if err == nil {
					// Token 有效，获取用户 ID
					userID = tokenRecord.UserID

					// 更新最后使用时间
					now := time.Now()
					database.DB.Model(&model.Token{}).
						Where("id = ?", tokenRecord.ID).
						Update("last_used_at", &now)
				}
			}
		}

		// 方式3: 从 Cookie 中获取用户 ID（向后兼容）
		if userID == 0 {
			userIDCookieValue, err := c.Cookie(userIDCookie)
			if err == nil {
				// 验证用户 ID 是否有效
				var user model.User
				if err := database.DB.First(&user, userIDCookieValue).Error; err == nil {
					userID = user.ID
				} else {
					// 用户不存在，清除 cookie
					c.SetCookie(userIDCookie, "", -1, "/", "", false, true)
				}
			}
		}

		// 如果三种方式都无法获取有效的用户 ID，返回认证失败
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
	c.SetCookie(userIDCookie, "", -1, "/", "", false, true)
	SuccessResponse(c, nil)
}
