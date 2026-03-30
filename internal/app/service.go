package app

import (
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/wrj97/linglong-hub/internal/database"
	"github.com/wrj97/linglong-hub/internal/model"
	"github.com/wrj97/linglong-hub/internal/ostree"
	"github.com/wrj97/linglong-hub/internal/sign"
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
	signManager   *sign.Manager
	tempDir       string
	maxFileSize   int64
}

// NewManager 创建应用管理器
func NewManager(ostreeManager *ostree.Manager, signManager *sign.Manager, tempDir string, maxFileSize int64) *Manager {
	return &Manager{
		ostreeManager: ostreeManager,
		signManager:   signManager,
		tempDir:       tempDir,
		maxFileSize:   maxFileSize,
	}
}

// Upload 上传应用
func (m *Manager) Upload(userID int64, username string, fileHeader *multipart.FileHeader) (*model.Application, *model.AppVersion, error) {
	// 验证文件大小
	if fileHeader.Size > m.maxFileSize {
		return nil, nil, fmt.Errorf("file size exceeds limit (%d bytes)", m.maxFileSize)
	}

	// 验证文件类型
	if !strings.HasSuffix(fileHeader.Filename, ".tar.xz") && !strings.HasSuffix(fileHeader.Filename, ".tgz") {
		return nil, nil, fmt.Errorf("invalid file type, only .tar.xz is supported")
	}

	// 打开上传的文件
	file, err := fileHeader.Open()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to open file: %w", err)
	}
	defer file.Close()

	// 创建临时目录
	tempDir := filepath.Join(m.tempDir, extractBasename(fileHeader.Filename))
	if err := os.MkdirAll(tempDir, 0755); err != nil {
		return nil, nil, fmt.Errorf("failed to create temp directory: %w", err)
	}
	defer os.RemoveAll(tempDir)

	// 保存文件到临时目录
	tempTarFile := filepath.Join(m.tempDir, filepath.Base(fileHeader.Filename))
	tempTar, err := os.Create(tempTarFile)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create temp file: %w", err)
	}
	defer os.Remove(tempTarFile)
	defer tempTar.Close()

	if _, err := io.Copy(tempTar, file); err != nil {
		return nil, nil, fmt.Errorf("failed to copy file: %w", err)
	}
	tempTar.Close()

	// 解压 tar.xz 文件到临时目录
	if err := m.extractTarXZ(tempTarFile, tempDir); err != nil {
		return nil, nil, fmt.Errorf("failed to extract tar.xz: %w", err)
	}

	// 查找并读取 info.json
	infoPath := filepath.Join(tempDir, "info.json")
	infoData, err := os.ReadFile(infoPath)
	if err != nil {
		return nil, nil, fmt.Errorf("info.json not found: %w", err)
	}

	var appInfo AppInfo
	if err := json.Unmarshal(infoData, &appInfo); err != nil {
		return nil, nil, fmt.Errorf("failed to parse info.json: %w", err)
	}

	// 验证必需字段
	if appInfo.ID == "" {
		return nil, nil, fmt.Errorf("missing required field: id")
	}
	if appInfo.Name == "" {
		return nil, nil, fmt.Errorf("missing required field: name")
	}
	if appInfo.Version == "" {
		return nil, nil, fmt.Errorf("missing required field: version")
	}
	if appInfo.Channel == "" {
		appInfo.Channel = "stable" // 默认通道
	}
	if len(appInfo.Arch) == 0 {
		return nil, nil, fmt.Errorf("missing required field: arch")
	}

	// 计算解压后的大小
	extractedSize := m.calculateDirSize(tempDir)

	// 确保 Global 仓库存在
	if err := m.ostreeManager.InitRepo(m.ostreeManager.GlobalRepo); err != nil {
		// 忽略如果仓库已存在的错误
		if !strings.Contains(err.Error(), "already exists") && !strings.Contains(err.Error(), "not empty") {
			return nil, nil, fmt.Errorf("failed to ensure global repo: %w", err)
		}
	}

	// 确保用户 Dev 仓库存在
	if err := m.ostreeManager.EnsureDevRepo(username); err != nil {
		return nil, nil, fmt.Errorf("failed to ensure dev repo: %w", err)
	}

	// 重新打开临时文件用于传递给 OSTree commit
	tarFile, err := os.Open(tempTarFile)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to open tar file: %w", err)
	}
	defer tarFile.Close()

	// 提交到 Global OSTree
	commitID, err := m.ostreeManager.Commit(
		tarFile,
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

	// 构建 Dev 引用并 Pull-local 到 Dev OSTree
	refDev := m.ostreeManager.BuildDevRef(
		appInfo.Channel,
		appInfo.ID,
		appInfo.Version,
		appInfo.Arch[0],
		appInfo.Module,
	)

	// Pull-local 到 Dev OSTree（使用 commitID，然后创建 devRef）
	if err := m.ostreeManager.PullLocalWithRef(username, commitID, refDev); err != nil {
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
	} else {
		// 应用已存在，更新应用信息
		app.Name = appInfo.Name
		app.Description = appInfo.Description
		app.Kind = appInfo.Kind
		app.Base = appInfo.Base
		if err := database.DB.Save(&app).Error; err != nil {
			return nil, nil, fmt.Errorf("failed to update application: %w", err)
		}
	}

	// 检查版本是否已存在
	var existingVersion model.AppVersion
	err = database.DB.Where("app_id = ? AND version = ? AND channel = ? AND arch = ? AND module = ? AND deleted_at IS NULL",
		app.ID, appInfo.Version, appInfo.Channel, appInfo.Arch[0], appInfo.Module).First(&existingVersion).Error

	if err == nil {
		// 版本已存在，返回错误
		return nil, nil, fmt.Errorf("version %s/%s/%s already exists", appInfo.Channel, appInfo.Arch[0], appInfo.Version)
	}

	// 创建版本记录
	version := model.AppVersion{
		AppID:    app.ID,
		Version:  appInfo.Version,
		Channel:  appInfo.Channel,
		Arch:     appInfo.Arch[0],
		Module:   appInfo.Module,
		CommitID: commitID,
		Size:     extractedSize,
	}

	if err := database.DB.Create(&version).Error; err != nil {
		return nil, nil, fmt.Errorf("failed to create version: %w", err)
	}

	return &app, &version, nil
}

// DeleteVersion 删除应用版本
func (m *Manager) DeleteVersion(userID int64, appID, versionID int64) error {
	// 使用正确的表名 app_versions
	var version model.AppVersion
	err := database.DB.
		Joins("JOIN applications ON app_versions.app_id = applications.id").
		Where("app_versions.id = ? AND applications.user_id = ? AND app_versions.deleted_at IS NULL", versionID, userID).
		First(&version).Error

	if err != nil {
		return fmt.Errorf("version not found: %w", err)
	}

	// 查询应用以获取用户名
	var app model.Application
	if err := database.DB.First(&app, appID).Error; err != nil {
		return fmt.Errorf("application not found: %w", err)
	}

	// 查询用户名
	var user model.User
	if err := database.DB.First(&user, app.UserID).Error; err != nil {
		return fmt.Errorf("user not found: %w", err)
	}

	// 动态构建 ref
	refGlobal := m.ostreeManager.BuildGlobalRef(
		user.Username, version.Channel, app.IDStr,
		version.Version, version.Arch, version.Module,
	)
	refDev := m.ostreeManager.BuildDevRef(
		version.Channel, app.IDStr,
		version.Version, version.Arch, version.Module,
	)

	// 从 OSTree 删除（先 Global，后 Dev）
	if err := m.ostreeManager.Delete(user.Username, refGlobal, refDev); err != nil {
		return fmt.Errorf("failed to delete from OSTree: %w", err)
	}

	// 软删除数据库记录
	if err := database.DB.Delete(&version).Error; err != nil {
		return fmt.Errorf("failed to delete version from database: %w", err)
	}

	return nil
}

// DeleteApp 删除应用及其所有版本
func (m *Manager) DeleteApp(userID int64, appID int64) error {
	// 查询应用并验证所有权
	var app model.Application
	err := database.DB.Where("id = ? AND user_id = ?", appID, userID).First(&app).Error
	if err != nil {
		return fmt.Errorf("application not found or no permission: %w", err)
	}

	// 查询用户名
	var user model.User
	if err := database.DB.First(&user, app.UserID).Error; err != nil {
		return fmt.Errorf("user not found: %w", err)
	}

	// 查询所有版本
	var versions []model.AppVersion
	if err := database.DB.Where("app_id = ? AND deleted_at IS NULL", appID).Find(&versions).Error; err != nil {
		return fmt.Errorf("failed to query versions: %w", err)
	}

	// 删除所有版本的 OSTree 引用
	for _, version := range versions {
		refGlobal := m.ostreeManager.BuildGlobalRef(
			user.Username, version.Channel, app.IDStr,
			version.Version, version.Arch, version.Module,
		)
		refDev := m.ostreeManager.BuildDevRef(
			version.Channel, app.IDStr,
			version.Version, version.Arch, version.Module,
		)
		if err := m.ostreeManager.Delete(user.Username, refGlobal, refDev); err != nil {
			// 记录错误但继续删除其他版本
			fmt.Printf("Failed to delete OSTree refs for version %d: %v\n", version.ID, err)
		}
	}

	// 软删除所有版本
	if err := database.DB.Where("app_id = ?", appID).Delete(&model.AppVersion{}).Error; err != nil {
		return fmt.Errorf("failed to delete versions: %w", err)
	}

	// 软删除应用
	if err := database.DB.Delete(&app).Error; err != nil {
		return fmt.Errorf("failed to delete application: %w", err)
	}

	return nil
}

// extractTarXZ 解压 tar.xz 文件
func (m *Manager) extractTarXZ(tarFile, destDir string) error {
	// 使用 tar 命令解压（更可靠）
	cmd := exec.Command("tar", "-xf", tarFile, "-C", destDir)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("tar extraction failed: %w, output: %s", err, string(output))
	}
	return nil
}

// calculateDirSize 计算目录总大小
func (m *Manager) calculateDirSize(dir string) int64 {
	var size int64
	filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			size += info.Size()
		}
		return err
	})
	return size
}

// extractBasename 提取基础名称（移除扩展名）
func extractBasename(filename string) string {
	basename := filepath.Base(filename)
	// 移除 .tar.xz 扩展名
	basename = strings.TrimSuffix(basename, ".tar.xz")
	basename = strings.TrimSuffix(basename, ".tar")
	basename = strings.TrimSuffix(basename, ".tgz")
	return basename
}
