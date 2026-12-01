package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/wrj97/linglong-hub/internal/database"
	"github.com/wrj97/linglong-hub/internal/model"
	"gorm.io/gorm"
)

const (
	// usernameMaxLen 用户名最大长度，与 users.username 的 varchar(64) 对齐
	usernameMaxLen = 64
	// maxUsernameAttempts 用户名冲突时的最大重试次数
	maxUsernameAttempts = 100
	// defaultUsername 无法从身份信息推导用户名时的兜底值
	defaultUsername = "user"
)

var nonUsernameChars = regexp.MustCompile(`[^a-zA-Z0-9_]`)

// encodeGroups 把用户组编码成 JSON 数组字符串（空列表返回空串，便于判空）
func encodeGroups(groups []string) string {
	if len(groups) == 0 {
		return ""
	}
	data, err := json.Marshal(groups)
	if err != nil {
		return ""
	}
	return string(data)
}

// UpsertUser 按 (provider, subject) 创建或更新用户
//
// 这是所有登录方式的统一入口：外部身份 → 本地用户。同一个 (provider, subject)
// 永远映射到同一个用户；升级前的历史用户只有 github_id，会被自动认领。
func UpsertUser(identity *Identity) (*model.User, error) {
	if identity == nil {
		return nil, fmt.Errorf("identity is nil")
	}

	provider := strings.TrimSpace(identity.Provider)
	subject := strings.TrimSpace(identity.Subject)
	if provider == "" || subject == "" {
		return nil, fmt.Errorf("identity must have both provider and subject")
	}
	if len(provider) > 32 {
		return nil, fmt.Errorf("provider %q is too long", provider)
	}
	if len(subject) > 255 {
		return nil, fmt.Errorf("subject is too long (%d bytes)", len(subject))
	}

	// 1. 正常路径：按 (provider, subject) 命中
	// 用 Find 而不是 First：首次登录一定会查不到，避免 GORM 把 ErrRecordNotFound 打进日志
	var user model.User
	res := database.DB.Where("provider = ? AND subject = ?", provider, subject).Limit(1).Find(&user)
	if res.Error != nil {
		return nil, fmt.Errorf("failed to query user by identity: %w", res.Error)
	}
	if res.RowsAffected > 0 {
		return updateUserProfile(&user, identity)
	}

	// 2. 兼容历史数据：升级前的用户只有 github_id（provider/subject 为空）
	if provider == githubProviderName {
		legacy, err := findLegacyGitHubUser(subject)
		if err != nil {
			return nil, err
		}
		if legacy != nil {
			legacy.Provider = provider
			legacy.Subject = subject
			return updateUserProfile(legacy, identity)
		}
	}

	// 3. 新用户
	created, err := createUser(identity, provider, subject)
	if err != nil {
		return nil, err
	}
	return created, nil
}

// findLegacyGitHubUser 按 github_id 查找升级前的历史用户
func findLegacyGitHubUser(githubID string) (*model.User, error) {
	var user model.User
	err := database.DB.Where("github_id = ?", githubID).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to query legacy user: %w", err)
	}
	return &user, nil
}

// updateUserProfile 更新用户资料（只更新非空字段，避免把已有资料清空）
func updateUserProfile(user *model.User, identity *Identity) (*model.User, error) {
	updates := map[string]interface{}{
		"provider": user.Provider,
		"subject":  user.Subject,
	}

	if identity.Nickname != "" && identity.Nickname != user.Nickname {
		updates["nickname"] = identity.Nickname
		user.Nickname = identity.Nickname
	}
	if identity.AvatarURL != "" && identity.AvatarURL != user.AvatarURL {
		updates["avatar_url"] = identity.AvatarURL
		user.AvatarURL = identity.AvatarURL
	}
	if identity.Email != "" && identity.Email != user.Email {
		updates["email"] = identity.Email
		user.Email = identity.Email
	}
	// 用户组以 IdP 为准：本次登录返回了组信息就整体覆盖
	if groups := encodeGroups(identity.Groups); groups != "" && groups != user.Groups {
		updates["groups"] = groups
		user.Groups = groups
	}

	if err := database.DB.Model(user).Updates(updates).Error; err != nil {
		return nil, fmt.Errorf("failed to update user: %w", err)
	}
	return user, nil
}

// createUser 创建新用户，自动处理用户名冲突
func createUser(identity *Identity, provider, subject string) (*model.User, error) {
	nickname := identity.Nickname
	if nickname == "" {
		nickname = identity.Username
	}

	base := generateUsername(identity.Username, identity.Email)
	for attempt := 0; attempt < maxUsernameAttempts; attempt++ {
		user := model.User{
			Provider:  provider,
			Subject:   subject,
			Username:  usernameWithAttempt(base, attempt),
			Nickname:  nickname,
			AvatarURL: identity.AvatarURL,
			Email:     identity.Email,
			Groups:    encodeGroups(identity.Groups),
		}
		// GitHub 用户继续维护历史字段，方便旧代码/旧数据继续使用
		if provider == githubProviderName {
			githubID := subject
			user.GithubID = &githubID
		}

		err := database.DB.Create(&user).Error
		if err == nil {
			return &user, nil
		}
		if !isUniqueViolation(err) {
			return nil, fmt.Errorf("failed to create user: %w", err)
		}

		// 并发登录时可能是 (provider, subject) 已被另一个请求插入，直接复用
		var existing model.User
		if e := database.DB.Where("provider = ? AND subject = ?", provider, subject).Limit(1).Find(&existing); e.Error == nil && e.RowsAffected > 0 {
			return &existing, nil
		}
	}

	return nil, fmt.Errorf("failed to create user after %d attempts", maxUsernameAttempts)
}

// usernameWithAttempt 第 attempt 次尝试使用的用户名（第 0 次用原名）
func usernameWithAttempt(base string, attempt int) string {
	if attempt == 0 {
		return base
	}
	suffix := fmt.Sprintf("%d", attempt)
	prefix := base
	if max := usernameMaxLen - len(suffix); len(prefix) > max {
		prefix = prefix[:max]
	}
	return prefix + suffix
}

// generateUsername 从身份信息推导一个合法的用户名
func generateUsername(candidates ...string) string {
	for _, candidate := range candidates {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			continue
		}
		// 邮箱取 @ 前面的部分
		if at := strings.Index(candidate, "@"); at > 0 {
			candidate = candidate[:at]
		}
		// 只保留字母数字和下划线
		username := nonUsernameChars.ReplaceAllString(candidate, "")
		if username == "" {
			continue
		}
		if len(username) > usernameMaxLen {
			username = username[:usernameMaxLen]
		}
		return username
	}
	return defaultUsername
}

// isUniqueViolation 判断是否为唯一约束冲突（兼容 SQLite 与 PostgreSQL）
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint failed") ||
		strings.Contains(msg, "duplicate key value violates unique constraint") ||
		strings.Contains(msg, "unique violation")
}
