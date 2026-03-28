package app

import (
	"encoding/json"
	"fmt"
	"mime/multipart"
	"os"
	"path/filepath"

	"github.com/wrj97/linglong-hub/internal/database"
	"github.com/wrj97/linglong-hub/internal/model"
	"github.com/wrj97/linglong-hub/internal/ostree"
)

// AppInfo 应用信息 (info.json)
type AppInfo struct {
	SchemaVersion string                 `json:"schema_version"`
	ID            string                 `json:"id"`
	Arch          []string               `json:"arch"`
	Base          string                 `json:"base"`
	Description   string                 `json:"description"`
	Kind          string                 `json:"kind"`
	Module        string                 `json:"module"`
	Name          string                 `json:"name"`
	Overlayfs     map[string]interface{} `json:"overlayfs"`
	Permissions   map[string]interface{} `json:"permissions"`
	Runtime       string                 `json:"runtime"`
	Size          int64                  `json:"size"`
	Version       string                 `json:"version"`
	Channel       string                 `json:"channel"`
}

// Manager 应用管理器
type Manager struct {
	ostreeManager *ostree.Manager
	tempDir       string
	maxFileSize   int64
}

// NewManager 创建应用管理器
func NewManager(ostreeManager *ostree.Manager, tempDir string, maxFileSize int64) *Manager {
	return &Manager{
		ostreeManager: ostreeManager,
		tempDir:       tempDir,
		maxFileSize:   maxFileSize,
	}
}

// Upload 上传应用
func (m *Manager) Upload(userID int64, username string, fileHeader *multipart.FileHeader) (*model.Application, *model.AppVersion, error) {
	// 验证文件大小
	if fileHeader.Size > m.maxFileSize {
		return nil, nil, fmt.Errorf("file size exceeds limit")
	}

	// 验证文件类型
	if filepath.Ext(fileHeader.Filename) != ".tar.xz" {
		return nil, nil, fmt.Errorf("invalid file type, only .tar.xz is supported")
	}

	// 打开上传的文件
	file, err := fileHeader.Open()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to open file: %w", err)
	}
	defer file.Close()

	// 创建临时目录
	tempPath := filepath.Join(m.tempDir, filepath.Base(fileHeader.Filename))
	defer os.RemoveAll(tempPath)

	// 保存文件到临时目录
	if err := os.WriteFile(tempPath, nil, 0644); err != nil {
		return nil, nil, fmt.Errorf("failed to save file: %w", err)
	}

	// 解压文件并提取 info.json
	appInfo, extractedSize, err := m.extractAndParseInfo(fileHeader.Filename, tempPath)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to extract info.json: %w", err)
	}

	// 确保用户 Dev 仓库存在
	if err := m.ostreeManager.EnsureDevRepo(username); err != nil {
		return nil, nil, fmt.Errorf("failed to ensure dev repo: %w", err)
	}

	// 提交到 Global OSTree
	commitID, err := m.ostreeManager.Commit(
		username,
		appInfo.Channel,
		appInfo.ID,
		appInfo.Version,
		appInfo.Arch[0], // 使用第一个架构
		appInfo.Module,
	)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to commit to OSTree: %w", err)
	}

	// Pull-local 到 Dev OSTree
	refGlobal := m.ostreeManager.BuildGlobalRef(
		username,
		appInfo.Channel,
		appInfo.ID,
		appInfo.Version,
		appInfo.Arch[0],
		appInfo.Module,
	)
	refDev := m.ostreeManager.BuildDevRef(
		appInfo.Channel,
		appInfo.ID,
		appInfo.Version,
		appInfo.Arch[0],
		appInfo.Module,
	)

	if err := m.ostreeManager.PullLocal(username, commitID, refDev); err != nil {
		return nil, nil, fmt.Errorf("failed to pull-local: %w", err)
	}

	// 查找或创建应用记录
	var app model.Application
	err = database.DB.Where("user_id = ? AND id_str = ?", userID, appInfo.ID).First(&app).Error

	if err != nil {
		// 应用不存在，创建新应用
		app = model.Application{
			UserID:      userID,
			Name:        appInfo.Name,
			IDStr:       appInfo.ID,
			Description: appInfo.Description,
			Kind:        appInfo.Kind,
			Base:        appInfo.Base,
		}
		if err := database.DB.Create(&app).Error; err != nil {
			return nil, nil, fmt.Errorf("failed to create application: %w", err)
		}
	}

	// 创建版本记录
	version := model.AppVersion{
		AppID:     app.ID,
		Version:   appInfo.Version,
		Channel:   appInfo.Channel,
		Arch:      appInfo.Arch[0],
		Module:    appInfo.Module,
		CommitID:  commitID,
		Size:      extractedSize,
		RefGlobal: refGlobal,
		RefDev:    refDev,
	}

	if err := database.DB.Create(&version).Error; err != nil {
		return nil, nil, fmt.Errorf("failed to create version: %w", err)
	}

	return &app, &version, nil
}

// DeleteVersion 删除应用版本
func (m *Manager) DeleteVersion(userID int64, appID, versionID int64) error {
	// 查询版本记录
	var version model.AppVersion
	err := database.DB.Table("app_versions").
		Joins("JOIN applications ON apps_versions.app_id = applications.id").
		Where("app_versions.id = ? AND applications.user_id = ?", versionID, userID).
		First(&version).Error

	if err != nil {
		return fmt.Errorf("version not found")
	}

	// 查询应用以获取用户名
	var app model.Application
	if err := database.DB.First(&app, appID).Error; err != nil {
		return fmt.Errorf("application not found")
	}

	// 查询用户名
	var user model.User
	if err := database.DB.First(&user, app.UserID).Error; err != nil {
		return fmt.Errorf("user not found")
	}

	// 从 OSTree 删除
	if err := m.ostreeManager.Delete(user.Username, version.RefGlobal, version.RefDev); err != nil {
		return fmt.Errorf("failed to delete from OSTree: %w", err)
	}

	// 软删除数据库记录
	if err := database.DB.Delete(&version).Error; err != nil {
		return fmt.Errorf("failed to delete version from database: %w", err)
	}

	return nil
}

// extractAndParseInfo 解压文件并解析 info.json
func (m *Manager) extractAndParseInfo(filename, tempPath string) (*AppInfo, int64, error) {
	// TODO: 实现实际的解压和文件提取
	// 这里需要使用 tar.xz 解压工具

	// 示例：读取 info.json
	infoPath := filepath.Join(tempPath, "info.json")
	data, err := os.ReadFile(infoPath)
	if err != nil {
		return nil, 0, err
	}

	var appInfo AppInfo
	if err := json.Unmarshal(data, &appInfo); err != nil {
		return nil, 0, fmt.Errorf("failed to parse info.json: %w", err)
	}

	// 获取总大小
	var size int64
	filepath.Walk(tempPath, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			size += info.Size()
		}
		return err
	})

	return &appInfo, size, nil
}
