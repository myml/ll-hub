package auth

import (
	"path/filepath"
	"testing"

	"github.com/wrj97/linglong-hub/internal/config"
	"github.com/wrj97/linglong-hub/internal/database"
	"github.com/wrj97/linglong-hub/internal/model"
)

// initTestDB 初始化一个临时 SQLite 数据库
func initTestDB(t *testing.T) {
	t.Helper()

	dsn := filepath.Join(t.TempDir(), "test.db")
	if err := database.Init(&config.DatabaseConfig{DSN: dsn}); err != nil {
		t.Fatalf("初始化测试数据库失败: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
}

// TestUpsertUserCreatesAndUpdates 同一身份重复登录只更新资料，不重复建号
func TestUpsertUserCreatesAndUpdates(t *testing.T) {
	initTestDB(t)

	first, err := UpsertUser(&Identity{
		Provider:  "oidc",
		Subject:   "sub-1",
		Username:  "gitlab_user",
		Nickname:  "张三",
		AvatarURL: "https://gitlab.com/a.png",
		Email:     "zhangsan@example.com",
		Groups:    []string{"dev"},
	})
	if err != nil {
		t.Fatalf("首次登录失败: %v", err)
	}
	if first.Provider != "oidc" || first.Subject != "sub-1" {
		t.Fatalf("身份字段错误: provider=%q subject=%q", first.Provider, first.Subject)
	}
	if first.Username != "gitlab_user" || first.Nickname != "张三" || first.Email != "zhangsan@example.com" {
		t.Fatalf("用户资料错误: %+v", first)
	}
	if first.GithubID != nil {
		t.Fatalf("OIDC 用户不应写入 github_id: %v", *first.GithubID)
	}
	if first.Groups != `["dev"]` {
		t.Fatalf("用户组未落库: %q", first.Groups)
	}

	// 第二次登录：昵称变化、头像为空（不应清空已存头像）
	second, err := UpsertUser(&Identity{
		Provider: "oidc",
		Subject:  "sub-1",
		Username: "gitlab_user",
		Nickname: "张三（改名）",
	})
	if err != nil {
		t.Fatalf("二次登录失败: %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("同一身份生成了不同用户: %d vs %d", first.ID, second.ID)
	}
	if second.Nickname != "张三（改名）" {
		t.Fatalf("昵称未更新: %q", second.Nickname)
	}
	if second.AvatarURL != "https://gitlab.com/a.png" {
		t.Fatalf("空头像覆盖了已有头像: %q", second.AvatarURL)
	}
	if second.Email != "zhangsan@example.com" {
		t.Fatalf("空邮箱覆盖了已有邮箱: %q", second.Email)
	}
	if second.Groups != `["dev"]` {
		t.Fatalf("本次登录未返回组信息时不应清空已有组: %q", second.Groups)
	}

	// 第三次登录：IdP 返回新的组列表，应整体覆盖
	third, err := UpsertUser(&Identity{
		Provider: "oidc",
		Subject:  "sub-1",
		Username: "gitlab_user",
		Groups:   []string{"dev", "ops"},
	})
	if err != nil {
		t.Fatalf("三次登录失败: %v", err)
	}
	if third.Groups != `["dev","ops"]` {
		t.Fatalf("用户组未随 IdP 更新: %q", third.Groups)
	}

	var count int64
	if err := database.DB.Model(&model.User{}).Count(&count).Error; err != nil {
		t.Fatalf("统计用户失败: %v", err)
	}
	if count != 1 {
		t.Fatalf("期望只有 1 个用户，实际 %d", count)
	}
}

// TestUpsertUserAdoptsLegacyGitHubUser 升级前的用户（只有 github_id）被认领而不新建
func TestUpsertUserAdoptsLegacyGitHubUser(t *testing.T) {
	initTestDB(t)

	githubID := "12345"
	legacy := model.User{
		GithubID: &githubID,
		Username: "olduser",
		Nickname: "老用户",
	}
	if err := database.DB.Create(&legacy).Error; err != nil {
		t.Fatalf("写入历史用户失败: %v", err)
	}

	user, err := UpsertUser(&Identity{
		Provider:  githubProviderName,
		Subject:   githubID,
		Username:  "olduser",
		Nickname:  "老用户",
		AvatarURL: "https://avatars.githubusercontent.com/u/12345",
	})
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	if user.ID != legacy.ID {
		t.Fatalf("历史用户未被认领: 新建了用户 %d，历史用户 %d", user.ID, legacy.ID)
	}
	if user.Provider != githubProviderName || user.Subject != githubID {
		t.Fatalf("历史用户身份未回填: provider=%q subject=%q", user.Provider, user.Subject)
	}
	if user.Username != "olduser" {
		t.Fatalf("历史用户名被改动: %q", user.Username)
	}
	if user.GithubID == nil || *user.GithubID != githubID {
		t.Fatalf("github_id 丢失: %v", user.GithubID)
	}
}

// TestUpsertUserUsernameConflict 用户名冲突时自动加后缀
func TestUpsertUserUsernameConflict(t *testing.T) {
	initTestDB(t)

	first, err := UpsertUser(&Identity{Provider: "oidc", Subject: "sub-a", Username: "alice"})
	if err != nil {
		t.Fatalf("创建第一个用户失败: %v", err)
	}
	if first.Username != "alice" {
		t.Fatalf("首个用户名应为 alice，实际 %q", first.Username)
	}

	second, err := UpsertUser(&Identity{Provider: "oidc", Subject: "sub-b", Username: "alice"})
	if err != nil {
		t.Fatalf("创建第二个用户失败: %v", err)
	}
	if second.Username != "alice1" {
		t.Fatalf("冲突用户名应变为 alice1，实际 %q", second.Username)
	}
	if second.ID == first.ID {
		t.Fatal("两个不同身份不应映射到同一用户")
	}
}

// TestUpsertUserUsernameConflictAcrossProviders 不同登录方式重名时同样加后缀，账号彼此独立
// 决策：用户名冲突一律加数字后缀（GitHub alice / OIDC alice → alice、alice1）
func TestUpsertUserUsernameConflictAcrossProviders(t *testing.T) {
	initTestDB(t)

	githubUser, err := UpsertUser(&Identity{Provider: githubProviderName, Subject: "12345", Username: "alice"})
	if err != nil {
		t.Fatalf("创建 GitHub 用户失败: %v", err)
	}
	if githubUser.Username != "alice" || githubUser.Provider != githubProviderName {
		t.Fatalf("GitHub 用户应占用 alice，实际 %q/%q", githubUser.Username, githubUser.Provider)
	}

	oidcIdentity := &Identity{Provider: "oidc", Subject: "sub-gitlab-1", Username: "alice"}
	oidcUser, err := UpsertUser(oidcIdentity)
	if err != nil {
		t.Fatalf("创建 OIDC 同名用户失败: %v", err)
	}
	if oidcUser.Username != "alice1" {
		t.Fatalf("OIDC 同名用户应变为 alice1，实际 %q", oidcUser.Username)
	}
	if oidcUser.ID == githubUser.ID {
		t.Fatal("不同提供方的同名用户不应映射到同一账号")
	}

	// 同一身份再次登录必须复用 alice1，不能继续漂移成 alice2
	again, err := UpsertUser(oidcIdentity)
	if err != nil {
		t.Fatalf("OIDC 用户二次登录失败: %v", err)
	}
	if again.ID != oidcUser.ID || again.Username != "alice1" {
		t.Fatalf("二次登录应复用同一账号 alice1，实际 id=%d username=%q", again.ID, again.Username)
	}
}

// TestUpsertUserRejectsInvalidIdentity 非法身份直接报错
func TestUpsertUserRejectsInvalidIdentity(t *testing.T) {
	initTestDB(t)

	cases := []struct {
		name     string
		identity *Identity
	}{
		{"nil", nil},
		{"缺少 provider", &Identity{Subject: "sub-1"}},
		{"缺少 subject", &Identity{Provider: "oidc"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := UpsertUser(tc.identity); err == nil {
				t.Fatal("期望报错，但没有")
			}
		})
	}
}

// TestGenerateUsername 用户名推导与清洗
func TestGenerateUsername(t *testing.T) {
	cases := []struct {
		names []string
		want  string
	}{
		{[]string{"alice"}, "alice"},
		{[]string{"zhang-san"}, "zhangsan"},
		{[]string{"bob@example.com"}, "bob"},
		{[]string{"", "carol@example.com"}, "carol"},
		{[]string{"中文名"}, defaultUsername},
		{[]string{""}, defaultUsername},
		{[]string{"--", "dave"}, "dave"},
	}

	for _, tc := range cases {
		if got := generateUsername(tc.names...); got != tc.want {
			t.Errorf("generateUsername(%v) = %q，期望 %q", tc.names, got, tc.want)
		}
	}
}
