package handlers

import (
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wrj97/linglong-hub/internal/config"
	"github.com/wrj97/linglong-hub/internal/database"
	"github.com/wrj97/linglong-hub/internal/model"
)

// newAppTestRouter 初始化应用接口测试路由与临时数据库
func newAppTestRouter(t *testing.T) *gin.Engine {
	t.Helper()

	gin.SetMode(gin.TestMode)

	dsn := filepath.Join(t.TempDir(), "test.db")
	if err := database.Init(&config.DatabaseConfig{DSN: dsn}); err != nil {
		t.Fatalf("初始化测试数据库失败: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	h := New(nil, nil, t.TempDir(), 1<<20)

	r := gin.New()
	r.GET("/api/apps", h.ListApps)
	r.GET("/api/apps/:id", h.GetApp)
	return r
}

// seedAppWithVersions 写入一个用户、一个应用和两个版本，返回应用 ID
func seedAppWithVersions(t *testing.T) int64 {
	t.Helper()

	user := model.User{
		Username: "alice",
		Nickname: "Alice",
	}
	if err := database.DB.Create(&user).Error; err != nil {
		t.Fatalf("创建用户失败: %v", err)
	}

	app := model.Application{
		UserID:      user.ID,
		Name:        "demo",
		IDStr:       "com.example.demo",
		Description: "演示应用",
		Kind:        "app",
		Base:        "org.deepin.foundation/23.0",
	}
	if err := database.DB.Create(&app).Error; err != nil {
		t.Fatalf("创建应用失败: %v", err)
	}

	versions := []model.AppVersion{
		{
			AppID:      app.ID,
			Version:    "1.0.0",
			Channel:    "stable",
			Arch:       "x86_64",
			Module:     "binary",
			CommitID:   "commit-1",
			Size:       1024,
			CreatedAt:  time.Now().Add(-time.Hour),
			UploadedAt: time.Now().Add(-time.Hour),
		},
		{
			AppID:      app.ID,
			Version:    "1.1.0",
			Channel:    "stable",
			Arch:       "x86_64",
			Module:     "binary",
			CommitID:   "commit-2",
			Size:       2 * 1024 * 1024,
			CreatedAt:  time.Now(),
			UploadedAt: time.Now(),
		},
	}
	for i := range versions {
		if err := database.DB.Create(&versions[i]).Error; err != nil {
			t.Fatalf("创建版本失败: %v", err)
		}
	}

	return app.ID
}

// TestGetAppIncludesLatestVersionAndSize 应用详情接口需要返回最新版本号与包大小
func TestGetAppIncludesLatestVersionAndSize(t *testing.T) {
	r := newAppTestRouter(t)
	appID := seedAppWithVersions(t)

	rec := doRequest(r, "/api/apps/"+strconv.FormatInt(appID, 10), nil)
	body := decodeResponse(t, rec)

	if code, _ := body["code"].(float64); code != 200 {
		t.Fatalf("期望 code=200，实际 %v，body=%s", body["code"], rec.Body.String())
	}

	data, ok := body["data"].(map[string]interface{})
	if !ok {
		t.Fatalf("响应缺少 data 对象: %s", rec.Body.String())
	}
	if got := data["latest_version"]; got != "1.1.0" {
		t.Errorf("latest_version = %v，期望 1.1.0", got)
	}
	if got, _ := data["latest_size"].(float64); int64(got) != 2*1024*1024 {
		t.Errorf("latest_size = %v，期望 %d", data["latest_size"], 2*1024*1024)
	}
}

// TestListAppsIncludesLatestSize 应用列表（弹窗数据来源）同样需要返回包大小
func TestListAppsIncludesLatestSize(t *testing.T) {
	r := newAppTestRouter(t)
	seedAppWithVersions(t)

	rec := doRequest(r, "/api/apps", nil)
	body := decodeResponse(t, rec)

	data, ok := body["data"].(map[string]interface{})
	if !ok {
		t.Fatalf("响应缺少 data 对象: %s", rec.Body.String())
	}
	items, ok := data["items"].([]interface{})
	if !ok || len(items) != 1 {
		t.Fatalf("期望 1 个应用，实际 %v，body=%s", data["items"], rec.Body.String())
	}

	item, ok := items[0].(map[string]interface{})
	if !ok {
		t.Fatalf("应用列表项格式错误: %v", items[0])
	}
	if got := item["latest_version"]; got != "1.1.0" {
		t.Errorf("latest_version = %v，期望 1.1.0", got)
	}
	if got, _ := item["latest_size"].(float64); int64(got) != 2*1024*1024 {
		t.Errorf("latest_size = %v，期望 %d", item["latest_size"], 2*1024*1024)
	}
}
