package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/wrj97/linglong-hub/internal/database"
	"github.com/wrj97/linglong-hub/internal/model"
)

// FuzzySearchReq 模糊搜索请求
type FuzzySearchReq struct {
	AppID    string `json:"appId"`
	Arch     string `json:"arch"`
	Channel  string `json:"channel"`
	RepoName string `json:"repoName"`
	Version  string `json:"version"`
}

// RegisterStruct 注册结构体（响应格式）
type RegisterStruct struct {
	AppID       string `json:"appId"`
	Arch        string `json:"arch"`
	Base        string `json:"base"`
	Channel     string `json:"channel"`
	Description string `json:"description"`
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Module      string `json:"module"`
	Name        string `json:"name"`
	RepoName    string `json:"repoName"`
	Runtime     string `json:"runtime"`
	Size        int64  `json:"size"`
	UabURL      string `json:"uabUrl"`
	Version     string `json:"version"`
}

// FuzzySearchApp 模糊查找App（兼容客户端接口）
func (h *Handlers) FuzzySearchApp(c *gin.Context) {
	var req FuzzySearchReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"code": 10001,
			"msg":  "invalid request: " + err.Error(),
		})
		return
	}

	// 构建查询
	query := database.DB.Model(&model.Application{}).
		Joins("JOIN app_versions ON applications.id = app_versions.app_id").
		Where("applications.deleted_at IS NULL AND app_versions.deleted_at IS NULL")

	// 按 appId 模糊匹配
	if req.AppID != "" {
		query = query.Where("applications.id_str LIKE ?", "%"+req.AppID+"%")
	}
	// 按 arch 过滤
	if req.Arch != "" {
		query = query.Where("app_versions.arch = ?", req.Arch)
	}
	// 按 channel 过滤
	if req.Channel != "" {
		query = query.Where("app_versions.channel = ?", req.Channel)
	}
	// 按 version 过滤
	if req.Version != "" {
		query = query.Where("app_versions.version LIKE ?", "%"+req.Version+"%")
	}

	// 查询结果
	var results []struct {
		model.Application
		Version string `gorm:"column:version"`
		Channel string `gorm:"column:channel"`
		Arch    string `gorm:"column:arch"`
		Module  string `gorm:"column:module"`
		Size    int64  `gorm:"column:size"`
	}

	if err := query.Select("applications.*, app_versions.version, app_versions.channel, app_versions.arch, app_versions.module, app_versions.size").
		Find(&results).Error; err != nil {
		c.JSON(http.StatusOK, gin.H{
			"code": 50001,
			"msg":  "query failed: " + err.Error(),
		})
		return
	}

	// 构建响应
	items := make([]RegisterStruct, 0, len(results))
	for _, r := range results {
		items = append(items, RegisterStruct{
			AppID:       r.IDStr,
			Arch:        r.Arch,
			Base:        r.Base,
			Channel:     r.Channel,
			Description: r.Description,
			ID:          r.IDStr,
			Kind:        r.Kind,
			Module:      r.Module,
			Name:        r.Name,
			RepoName:    "myml",
			Runtime:     "",
			Size:        r.Size,
			UabURL:      "",
			Version:     r.Version,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 200,
		"msg":  "success",
		"data": items,
	})
}
