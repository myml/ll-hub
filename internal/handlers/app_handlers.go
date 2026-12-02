package handlers

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/wrj97/linglong-hub/internal/database"
	"github.com/wrj97/linglong-hub/internal/model"
)

// ListApps 获取应用列表
func (h *Handlers) ListApps(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	channel := c.Query("channel")
	kind := c.Query("kind")
	q := c.Query("q")
	userID := c.Query("user_id")
	author := strings.TrimSpace(c.Query("author"))

	query := database.DB.Model(&model.Application{})

	// 按用户过滤
	if userID != "" {
		query = query.Where("user_id = ?", userID)
	}

	// 按作者过滤：用户名或昵称的部分匹配，不区分大小写
	// 同样走子查询，避免 JOIN 用户表后影响分页行数
	if author != "" {
		authorSubQuery := database.DB.Model(&model.User{}).
			Select("id").
			Where("LOWER(username) LIKE LOWER(?) OR LOWER(nickname) LIKE LOWER(?)",
				"%"+author+"%", "%"+author+"%")
		query = query.Where("applications.user_id IN (?)", authorSubQuery)
	}

	// 筛选条件
	// 通道是版本级属性：同一应用在同一通道下可能有多个版本（架构/模块不同）。
	// 这里必须用子查询而不是 JOIN，否则该应用会按版本数重复出现、total 也会被放大。
	if channel != "" {
		versionSubQuery := database.DB.Model(&model.AppVersion{}).
			Select("app_id").
			Where("channel = ?", channel)
		query = query.Where("applications.id IN (?)", versionSubQuery)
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
	// 必须给出稳定排序：OFFSET/LIMIT 在没有 ORDER BY 时行序由数据库决定（PostgreSQL 不保证），
	// 翻页时同一个应用可能出现在两页里，或者被整页跳过。
	var apps []model.Application
	offset := (page - 1) * pageSize
	query.Preload("User").
		Order("applications.id ASC").
		Offset(offset).Limit(pageSize).Find(&apps)

	// 批量获取最新版本和版本数量
	appIDs := make([]int64, len(apps))
	for i, a := range apps {
		appIDs[i] = a.ID
	}

	// 获取每个应用的最新版本（版本号与包大小）
	type LatestVersion struct {
		AppID   int64
		Version string
		Size    int64
	}
	var latestVersions []LatestVersion
	if len(appIDs) > 0 {
		// 用 id 作为 created_at 相同时的兜底排序，保证每个应用只取到一行；
		// 原来的 (app_id, created_at) IN (...) 在时间戳打平时会返回多行，版本和大小会变成随机值。
		database.DB.Model(&model.AppVersion{}).
			Select("app_id, version, size").
			Where("app_id IN ?", appIDs).
			Where(`app_versions.id = (
				SELECT v2.id FROM app_versions v2
				WHERE v2.app_id = app_versions.app_id
				ORDER BY v2.created_at DESC, v2.id DESC
				LIMIT 1
			)`).
			Find(&latestVersions)
	}
	latestVersionMap := make(map[int64]string)
	latestSizeMap := make(map[int64]int64)
	for _, lv := range latestVersions {
		latestVersionMap[lv.AppID] = lv.Version
		latestSizeMap[lv.AppID] = lv.Size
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
			Where("app_id IN ?", appIDs).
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
			"latest_size":    latestSizeMap[a.ID],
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
	// 支持数字 ID 与 id_str（方便分享链接使用 com.example.app 这样的稳定标识）
	idParam := c.Param("id")
	query := database.DB.Preload("User")
	if appID, err := strconv.ParseInt(idParam, 10, 64); err == nil {
		query = query.Where("id = ?", appID)
	} else {
		query = query.Where("id_str = ?", idParam)
	}

	var app model.Application
	if err := query.First(&app).Error; err != nil {
		ErrorResponse(c, 30001, "app not found")
		return
	}

	// 最新版本用于在应用信息里展示版本号与包大小（没有版本时保持空/0）
	var latest model.AppVersion
	var latestVersion string
	var latestSize int64
	if err := database.DB.Where("app_id = ?", app.ID).
		Order("created_at DESC, id DESC").
		First(&latest).Error; err == nil {
		latestVersion = latest.Version
		latestSize = latest.Size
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
		"latest_version": latestVersion,
		"latest_size":    latestSize,
		"created_at":     app.CreatedAt,
		"updated_at":     app.UpdatedAt,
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
		Where("app_id = ?", appID)

	var total int64
	query.Count(&total)

	var versions []model.AppVersion
	offset := (page - 1) * pageSize
	// created_at 相同时（同一批上传）用 id 兜底，否则分页顺序不稳定，同一版本可能翻页重复出现
	query.Order("created_at DESC, id DESC").Offset(offset).Limit(pageSize).Find(&versions)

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
