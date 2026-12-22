package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/wrj97/linglong-hub/internal/config"
	"github.com/wrj97/linglong-hub/internal/database"
	"github.com/wrj97/linglong-hub/internal/model"
)

func newFuzzySearchTestRouter(t *testing.T) *gin.Engine {
	t.Helper()

	gin.SetMode(gin.TestMode)

	dsn := filepath.Join(t.TempDir(), "test.db")
	if err := database.Init(&config.DatabaseConfig{DSN: dsn}); err != nil {
		t.Fatalf("初始化测试数据库失败: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	h := New(nil, nil, t.TempDir(), 1<<20, nil)
	r := gin.New()
	r.POST("/api/v0/apps/fuzzysearchapp", h.FuzzySearchApp)
	return r
}

func seedUserApp(t *testing.T, username string) {
	t.Helper()

	user := model.User{Provider: "test", Subject: username, Username: username, Nickname: username}
	if err := database.DB.Create(&user).Error; err != nil {
		t.Fatalf("创建用户失败: %v", err)
	}
	app := model.Application{
		UserID:      user.ID,
		Name:        "UniWecom",
		IDStr:       "com.tencent.uniwecom",
		Description: "UniWecom - 企业微信",
		Kind:        "app",
		Base:        "org.deepin.base/25.2.2",
	}
	if err := database.DB.Create(&app).Error; err != nil {
		t.Fatalf("创建应用失败: %v", err)
	}
	version := model.AppVersion{
		AppID:    app.ID,
		Version:  "5.0.7.7087",
		Channel:  "main",
		Arch:     "x86_64",
		Module:   "binary",
		CommitID: "commit-" + username,
		Size:     1919438528,
	}
	if err := database.DB.Create(&version).Error; err != nil {
		t.Fatalf("创建版本失败: %v", err)
	}
}

func fuzzySearch(t *testing.T, r *gin.Engine, body map[string]string) []map[string]interface{} {
	t.Helper()

	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("序列化请求失败: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v0/apps/fuzzysearchapp", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	response := decodeResponse(t, rec)
	if got, _ := response["code"].(float64); int(got) != 200 {
		t.Fatalf("code = %v，期望 200，body=%s", response["code"], rec.Body.String())
	}
	data, ok := response["data"].([]interface{})
	if !ok {
		t.Fatalf("响应缺少 data 数组: %s", rec.Body.String())
	}
	items := make([]map[string]interface{}, 0, len(data))
	for _, item := range data {
		items = append(items, item.(map[string]interface{}))
	}
	return items
}

// TestFuzzySearchFiltersByRepoName 搜索结果必须只包含请求仓库（用户名）下的应用
func TestFuzzySearchFiltersByRepoName(t *testing.T) {
	r := newFuzzySearchTestRouter(t)
	seedUserApp(t, "ut005422")
	seedUserApp(t, "wurongjie")

	for _, repo := range []string{"ut005422", "wurongjie"} {
		items := fuzzySearch(t, r, map[string]string{
			"appId":    "com.tencent.uniwecom",
			"repoName": repo,
		})
		if len(items) != 1 {
			t.Fatalf("repoName=%s 期望 1 条结果，实际 %d 条: %v", repo, len(items), items)
		}
		if got := items[0]["repoName"]; got != repo {
			t.Errorf("repoName=%s 时响应 repoName = %v，期望 %s", repo, got, repo)
		}
	}

	// 未指定仓库时保持原有行为，返回所有仓库的应用
	items := fuzzySearch(t, r, map[string]string{"appId": "com.tencent.uniwecom"})
	if len(items) != 2 {
		t.Fatalf("未指定 repoName 时期望 2 条结果，实际 %d 条: %v", len(items), items)
	}
}
