package auth

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"time"

	"github.com/wrj97/linglong-hub/internal/database"
	"github.com/wrj97/linglong-hub/internal/model"
)

// GenerateAPIToken 生成 API Token
func GenerateAPIToken() (string, error) {
	b := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		return "", err
	}
	return fmt.Sprintf("llh_token_%s", hex.EncodeToString(b)), nil
}

// ValidateAPIToken 验证 API Token
func ValidateAPIToken(token string) (*model.Token, error) {
	// 将 token 转换为 SHA-256 哈希（暂时使用直接存储的方式）
	var tokenRecord model.Token

	// 查询 Token（未过期且未删除）
	err := database.DB.Where("token_hash = ? AND deleted_at IS NULL", token).
		First(&tokenRecord).Error
	if err != nil {
		return nil, fmt.Errorf("invalid token")
	}

	// 检查是否过期
	if tokenRecord.ExpiresAt != nil && tokenRecord.ExpiresAt.Before(time.Now()) {
		return nil, fmt.Errorf("token expired")
	}

	return &tokenRecord, nil
}

// CreateToken 创建新的 Token
func CreateToken(userID int64, name string, scopes string, expireDays int) (*model.Token, error) {
	tokenString, err := GenerateAPIToken()
	if err != nil {
		return nil, err
	}

	token := &model.Token{
		UserID:    userID,
		TokenHash: tokenString, // 暂时直接存储，生产环境应使用 SHA-256 哈希
		Name:      name,
		Scopes:    scopes,
	}

	if expireDays > 0 {
		expireTime := time.Now().AddDate(0, 0, expireDays)
		token.ExpiresAt = &expireTime
	}

	if err := database.DB.Create(token).Error; err != nil {
		return nil, err
	}

	return token, nil
}

// RevokeToken 撤销 Token（软删除）
func RevokeToken(tokenID int64) error {
	return database.DB.Delete(&model.Token{}, tokenID).Error
}
