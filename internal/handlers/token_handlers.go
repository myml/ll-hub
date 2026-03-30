package handlers

import (
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/wrj97/linglong-hub/internal/auth"
	"github.com/wrj97/linglong-hub/internal/database"
	"github.com/wrj97/linglong-hub/internal/model"
)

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
