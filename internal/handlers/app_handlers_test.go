package handlers

import (
	"net/url"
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

	h := New(nil, nil, t.TempDir(), 1<<20, nil)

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

// TestListAppsChannelFilterNoDuplicate 按通道筛选时，一个应用有多个同通道版本也只应出现一次
func TestListAppsChannelFilterNoDuplicate(t *testing.T) {
	r := newAppTestRouter(t)
	appID := seedAppWithVersions(t)

	// 追加两个 main 通道版本（不同架构/模块），筛选 main 时不能让应用重复出现
	extra := []model.AppVersion{
		{AppID: appID, Version: "1.1.0", Channel: "main", Arch: "x86_64", Module: "binary", CommitID: "commit-3", Size: 10},
		{AppID: appID, Version: "1.1.0", Channel: "main", Arch: "arm64", Module: "binary", CommitID: "commit-4", Size: 11},
	}
	for i := range extra {
		if err := database.DB.Create(&extra[i]).Error; err != nil {
			t.Fatalf("创建版本失败: %v", err)
		}
	}

	rec := doRequest(r, "/api/apps?channel=main&page=1&page_size=20", nil)
	body := decodeResponse(t, rec)

	data, ok := body["data"].(map[string]interface{})
	if !ok {
		t.Fatalf("响应缺少 data 对象: %s", rec.Body.String())
	}
	if got, _ := data["total"].(float64); int64(got) != 1 {
		t.Errorf("total = %v，期望 1", data["total"])
	}
	items, ok := data["items"].([]interface{})
	if !ok || len(items) != 1 {
		t.Fatalf("期望 1 个应用，实际 %d 个，body=%s", len(items), rec.Body.String())
	}
}

// TestListAppsSearchKeywordWithKindFilter 搜索关键词与其它筛选条件必须同时生效（OR 需要括号）
func TestListAppsSearchKeywordWithKindFilter(t *testing.T) {
	r := newAppTestRouter(t)
	seedAppWithVersions(t)

	rec := doRequest(r, "/api/apps?kind=runtime&q=%E6%BC%94%E7%A4%BA", nil)
	body := decodeResponse(t, rec)

	data, ok := body["data"].(map[string]interface{})
	if !ok {
		t.Fatalf("响应缺少 data 对象: %s", rec.Body.String())
	}
	items, ok := data["items"].([]interface{})
	if !ok || len(items) != 0 {
		t.Fatalf("kind=runtime 时不应命中 kind=app 的应用，实际 %d 个，body=%s", len(items), rec.Body.String())
	}
}

// TestListAppsLatestVersionTieBreak created_at 完全相同（同一批上传）时，最新版本必须稳定取 id 最大的那条
func TestListAppsLatestVersionTieBreak(t *testing.T) {
	r := newAppTestRouter(t)
	appID := seedAppWithVersions(t)

	sameTime := time.Now().Add(time.Hour)
	tie := []model.AppVersion{
		{AppID: appID, Version: "2.0.0", Channel: "main", Arch: "x86_64", Module: "binary", CommitID: "c-1", Size: 100, CreatedAt: sameTime, UploadedAt: sameTime},
		{AppID: appID, Version: "2.0.1", Channel: "main", Arch: "x86_64", Module: "binary", CommitID: "c-2", Size: 200, CreatedAt: sameTime, UploadedAt: sameTime},
	}
	for i := range tie {
		if err := database.DB.Create(&tie[i]).Error; err != nil {
			t.Fatalf("创建版本失败: %v", err)
		}
	}

	body := decodeResponse(t, doRequest(r, "/api/apps", nil))
	items, _ := body["data"].(map[string]interface{})["items"].([]interface{})
	if len(items) != 1 {
		t.Fatalf("期望 1 个应用，实际 %d 个，body=%s", len(items), body)
	}
	item := items[0].(map[string]interface{})
	if got := item["latest_version"]; got != "2.0.1" {
		t.Errorf("latest_version = %v，期望 2.0.1", got)
	}
	if got, _ := item["latest_size"].(float64); int64(got) != 200 {
		t.Errorf("latest_size = %v，期望 200", item["latest_size"])
	}
}

// seedMultiModuleApp 追加一个包含多个 module 的最新版本：
// 2.0.0 的 binary + develop 是最新版本，1.9.0 的 lang 是旧版本，不应混入。
func seedMultiModuleApp(t *testing.T) int64 {
	t.Helper()

	appID := seedAppWithVersions(t)
	base := time.Now().Add(time.Hour)
	versions := []model.AppVersion{
		{AppID: appID, Version: "1.9.0", Channel: "main", Arch: "x86_64", Module: "lang", CommitID: "old-lang", Size: 9999, CreatedAt: base.Add(-2 * time.Hour), UploadedAt: base.Add(-2 * time.Hour)},
		{AppID: appID, Version: "2.0.0", Channel: "main", Arch: "x86_64", Module: "binary", CommitID: "new-binary", Size: 3000, CreatedAt: base, UploadedAt: base},
		{AppID: appID, Version: "2.0.0", Channel: "main", Arch: "x86_64", Module: "develop", CommitID: "new-develop", Size: 500, CreatedAt: base.Add(time.Minute), UploadedAt: base.Add(time.Minute)},
	}
	for i := range versions {
		if err := database.DB.Create(&versions[i]).Error; err != nil {
			t.Fatalf("创建版本失败: %v", err)
		}
	}
	return appID
}

// assertLatestModules 校验 latest_modules 的数量、顺序与大小
func assertLatestModules(t *testing.T, data map[string]interface{}) {
	t.Helper()

	modules, ok := data["latest_modules"].([]interface{})
	if !ok {
		t.Fatalf("响应缺少 latest_modules 数组: %v", data["latest_modules"])
	}
	if len(modules) != 2 {
		t.Fatalf("latest_modules 数量 = %d，期望 2，data=%v", len(modules), data)
	}

	first, _ := modules[0].(map[string]interface{})
	if first["module"] != "binary" {
		t.Errorf("第一个模块 = %v，期望 binary（大小降序）", first["module"])
	}
	if got, _ := first["size"].(float64); int64(got) != 3000 {
		t.Errorf("binary 大小 = %v，期望 3000", first["size"])
	}

	second, _ := modules[1].(map[string]interface{})
	if second["module"] != "develop" {
		t.Errorf("第二个模块 = %v，期望 develop", second["module"])
	}
	if got, _ := second["size"].(float64); int64(got) != 500 {
		t.Errorf("develop 大小 = %v，期望 500", second["size"])
	}
}

// TestGetAppReturnsAllLatestModules 同一版本按 module 拆成多行时，
// 详情接口必须返回每个模块的大小，而不是只取最新一行（develop）。
func TestGetAppReturnsAllLatestModules(t *testing.T) {
	r := newAppTestRouter(t)
	appID := seedMultiModuleApp(t)

	body := decodeResponse(t, doRequest(r, "/api/apps/"+strconv.FormatInt(appID, 10), nil))
	data, ok := body["data"].(map[string]interface{})
	if !ok {
		t.Fatalf("响应缺少 data 对象: %v", body)
	}
	if got := data["latest_version"]; got != "2.0.0" {
		t.Errorf("latest_version = %v，期望 2.0.0", got)
	}
	if got, _ := data["latest_size"].(float64); int64(got) != 3500 {
		t.Errorf("latest_size = %v，期望 3500（binary+develop）", data["latest_size"])
	}
	assertLatestModules(t, data)
}

// TestListAppsReturnsAllLatestModules 列表接口（弹窗数据来源）同样要返回所有模块。
func TestListAppsReturnsAllLatestModules(t *testing.T) {
	r := newAppTestRouter(t)
	seedMultiModuleApp(t)

	body := decodeResponse(t, doRequest(r, "/api/apps", nil))
	data, _ := body["data"].(map[string]interface{})
	items, _ := data["items"].([]interface{})
	if len(items) != 1 {
		t.Fatalf("期望 1 个应用，实际 %d 个，body=%v", len(items), body)
	}
	item, _ := items[0].(map[string]interface{})

	if got := item["latest_version"]; got != "2.0.0" {
		t.Errorf("latest_version = %v，期望 2.0.0", got)
	}
	if got, _ := item["latest_size"].(float64); int64(got) != 3500 {
		t.Errorf("latest_size = %v，期望 3500（binary+develop）", item["latest_size"])
	}
	assertLatestModules(t, item)
}

// TestListAppsPaginationNoOverlap 分页结果必须稳定且不重叠
func TestListAppsPaginationNoOverlap(t *testing.T) {
	r := newAppTestRouter(t)

	user := model.User{Username: "bob", Nickname: "Bob"}
	if err := database.DB.Create(&user).Error; err != nil {
		t.Fatalf("创建用户失败: %v", err)
	}
	for i := 0; i < 5; i++ {
		app := model.Application{
			UserID: user.ID,
			Name:   "app-" + strconv.Itoa(i),
			IDStr:  "com.example.app" + strconv.Itoa(i),
			Kind:   "app",
		}
		if err := database.DB.Create(&app).Error; err != nil {
			t.Fatalf("创建应用失败: %v", err)
		}
	}

	seen := make(map[float64]bool)
	for page := 1; page <= 3; page++ {
		body := decodeResponse(t, doRequest(r, "/api/apps?page="+strconv.Itoa(page)+"&page_size=2", nil))
		items, _ := body["data"].(map[string]interface{})["items"].([]interface{})
		for _, raw := range items {
			id := raw.(map[string]interface{})["id"].(float64)
			if seen[id] {
				t.Fatalf("应用 id=%v 在多页中重复出现", id)
			}
			seen[id] = true
		}
	}
	if len(seen) != 5 {
		t.Errorf("翻页共取到 %d 个应用，期望 5 个", len(seen))
	}
}

// TestListAppsAuthorFilter 按作者筛选：匹配用户名或昵称，支持大小写与中文
func TestListAppsAuthorFilter(t *testing.T) {
	r := newAppTestRouter(t)
	seedAppWithVersions(t) // alice / Alice，应用 demo

	bob := model.User{Provider: "test", Subject: "bob", Username: "bob", Nickname: "李四"}
	if err := database.DB.Create(&bob).Error; err != nil {
		t.Fatalf("创建用户失败: %v", err)
	}
	base := model.Application{
		UserID: bob.ID,
		Name:   "bob-base",
		IDStr:  "com.example.bob",
		Kind:   "base",
	}
	if err := database.DB.Create(&base).Error; err != nil {
		t.Fatalf("创建应用失败: %v", err)
	}

	cases := []struct {
		query    string
		wantName string
	}{
		{"author=ali", "demo"},
		{"author=ALICE", "demo"},
		{"author=" + url.QueryEscape("李四"), "bob-base"},
		{"author=" + url.QueryEscape("李"), "bob-base"},
	}
	for _, tc := range cases {
		body := decodeResponse(t, doRequest(r, "/api/apps?"+tc.query, nil))
		data, _ := body["data"].(map[string]interface{})
		items, _ := data["items"].([]interface{})
		if len(items) != 1 {
			t.Fatalf("%s 期望 1 个应用，实际 %d 个，body=%s", tc.query, len(items), body)
		}
		if got := items[0].(map[string]interface{})["name"]; got != tc.wantName {
			t.Errorf("%s 命中 %v，期望 %s", tc.query, got, tc.wantName)
		}
	}

	// 作者与类型组合筛选：alice 没有 runtime 应用
	body := decodeResponse(t, doRequest(r, "/api/apps?author=ali&kind=runtime", nil))
	items, _ := body["data"].(map[string]interface{})["items"].([]interface{})
	if len(items) != 0 {
		t.Fatalf("author=ali&kind=runtime 期望 0 个，实际 %d 个", len(items))
	}

	// 作者直接传 user_id 时仍按用户过滤
	body = decodeResponse(t, doRequest(r, "/api/apps?user_id="+strconv.FormatInt(bob.ID, 10), nil))
	items, _ = body["data"].(map[string]interface{})["items"].([]interface{})
	if len(items) != 1 {
		t.Fatalf("user_id 过滤期望 1 个，实际 %d 个", len(items))
	}
}
