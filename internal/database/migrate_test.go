package database_test

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/wrj97/linglong-hub/internal/config"
	"github.com/wrj97/linglong-hub/internal/database"
	"github.com/wrj97/linglong-hub/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// legacyUser 升级前的 users 表结构（只有 github_id，没有 provider/subject）
type legacyUser struct {
	ID        int64     `gorm:"primaryKey;autoIncrement"`
	GithubID  string    `gorm:"type:varchar(64);uniqueIndex;not null"`
	Username  string    `gorm:"type:varchar(64);uniqueIndex;not null;index"`
	Nickname  string    `gorm:"type:varchar(128);not null"`
	AvatarURL string    `gorm:"type:varchar(512)"`
	CreatedAt time.Time `gorm:"not null;default:CURRENT_TIMESTAMP"`
	UpdatedAt time.Time `gorm:"not null;default:CURRENT_TIMESTAMP"`
}

// TableName 指定表名
func (legacyUser) TableName() string { return "users" }

// seedLegacyDB 用升级前的模型创建数据库并写入历史数据
func seedLegacyDB(t *testing.T, dsn string) {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("打开历史数据库失败: %v", err)
	}

	if err := db.AutoMigrate(&legacyUser{}); err != nil {
		t.Fatalf("创建历史表结构失败: %v", err)
	}

	rows := []legacyUser{
		{GithubID: "1001", Username: "alice", Nickname: "Alice", AvatarURL: "https://example.com/a.png"},
		{GithubID: "1002", Username: "bob", Nickname: "Bob", AvatarURL: ""},
	}
	for _, row := range rows {
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("初始化历史数据失败: %v", err)
		}
	}

	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("获取连接失败: %v", err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatalf("关闭历史数据库失败: %v", err)
	}
}

// TestMigrateLegacyUsers 验证旧库升级：provider/subject 回填、(provider,subject) 唯一索引、
// github_id 允许为空（OIDC 用户），以及迁移可重复执行。
func TestMigrateLegacyUsers(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "legacy.db")
	seedLegacyDB(t, dsn)

	cfg := &config.DatabaseConfig{DSN: dsn}
	if err := database.Init(cfg); err != nil {
		t.Fatalf("迁移历史数据库失败: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	// 1. 历史用户被回填为 provider=github、subject=github_id
	var users []model.User
	if err := database.DB.Order("id").Find(&users).Error; err != nil {
		t.Fatalf("查询用户失败: %v", err)
	}
	if len(users) != 2 {
		t.Fatalf("期望 2 个历史用户，实际 %d", len(users))
	}
	for i, want := range []struct{ githubID, provider string }{{"1001", "github"}, {"1002", "github"}} {
		user := users[i]
		if user.Provider != want.provider {
			t.Errorf("用户 %s 的 provider = %q，期望 %q", user.Username, user.Provider, want.provider)
		}
		if user.Subject != want.githubID {
			t.Errorf("用户 %s 的 subject = %q，期望 %q", user.Username, user.Subject, want.githubID)
		}
		if user.GithubID == nil || *user.GithubID != want.githubID {
			t.Errorf("用户 %s 的 github_id 丢失: %v", user.Username, user.GithubID)
		}
	}

	// 2. (provider, subject) 唯一索引生效
	dup := model.User{Provider: "github", Subject: "1001", Username: "alice-dup", Nickname: "dup"}
	if err := database.DB.Create(&dup).Error; err == nil {
		t.Fatal("期望 (provider, subject) 重复插入触发唯一约束错误，但没有报错")
	}

	// 3. 重建表后原有索引仍然有效（username、github_id 唯一）
	dupUsername := model.User{Provider: "github", Subject: "9999", Username: "alice", Nickname: "dup"}
	if err := database.DB.Create(&dupUsername).Error; err == nil {
		t.Fatal("期望 username 重复插入触发唯一约束错误，但没有报错")
	}
	sameGithubID := "1001"
	dupGithub := model.User{Provider: "github", Subject: "8888", GithubID: &sameGithubID, Username: "alice-dup-github", Nickname: "dup"}
	if err := database.DB.Create(&dupGithub).Error; err == nil {
		t.Fatal("期望 github_id 重复插入触发唯一约束错误，但没有报错")
	}

	// 4. OIDC 新用户的 github_id 为 NULL，且允许存在多条 NULL
	for i := 0; i < 2; i++ {
		user := model.User{
			Provider: "oidc",
			Subject:  fmt.Sprintf("gitlab-sub-%d", i),
			Username: fmt.Sprintf("gitlab_user_%d", i),
			Nickname: "GitLab 用户",
		}
		if err := database.DB.Create(&user).Error; err != nil {
			t.Fatalf("创建 OIDC 用户失败（github_id 应允许为空）: %v", err)
		}
	}

	// 5. 迁移可重复执行（服务重启不会报错）
	if err := database.Init(cfg); err != nil {
		t.Fatalf("重复执行迁移失败: %v", err)
	}

	var count int64
	if err := database.DB.Model(&model.User{}).Count(&count).Error; err != nil {
		t.Fatalf("统计用户失败: %v", err)
	}
	if count != 4 {
		t.Fatalf("期望 4 个用户，实际 %d", count)
	}
}
