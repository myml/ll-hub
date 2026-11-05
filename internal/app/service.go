package app

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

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

	// uploadLocks 按「用户 + 应用」串行化上传，避免并发请求互相覆盖 ref
	// 或同时插入重复版本记录（单实例部署下的进程内锁）
	uploadLocks sync.Map // map[string]*sync.Mutex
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

	// 同一用户同一应用的上传串行化，避免并发请求同时通过版本检查、
	// 互相覆盖 ref 或插入重复版本；不同应用之间仍可并行
	unlock := m.lockUpload(username + "|" + appInfo.ID)
	defer unlock()

	// 计算解压后的大小
	extractedSize := m.calculateDirSize(tempDir)

	// 确保用户仓库存在（上传直接提交到用户仓库，不再经过全局父仓库）
	if err := m.ostreeManager.EnsureUserRepo(username); err != nil {
		return nil, nil, fmt.Errorf("failed to ensure user repo: %w", err)
	}

	// 查找或创建应用记录
	createdApp := false
	var app model.Application
	err = database.DB.Where("user_id = ? AND id_str = ?", userID, appInfo.ID).First(&app).Error

	if err != nil {
		// 应用不存在，创建新应用
		createdApp = true
		app = model.Application{
			UserID:      userID,
			Name:        appInfo.Name,
			IDStr:       appInfo.ID,
			Description: appInfo.Description,
			Kind:        appInfo.Kind,
			Base:        appInfo.Base,
		}
		if err := database.DB.Create(&app).Error; err != nil {
			// 并发创建同一应用时唯一索引会冲突，复用已经写入的记录
			if requeryErr := database.DB.Where("user_id = ? AND id_str = ?", userID, appInfo.ID).First(&app).Error; requeryErr != nil {
				return nil, nil, fmt.Errorf("failed to create application: %w", err)
			}
			createdApp = false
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
	err = database.DB.Where("app_id = ? AND version = ? AND channel = ? AND arch = ? AND module = ?",
		app.ID, appInfo.Version, appInfo.Channel, appInfo.Arch[0], appInfo.Module).First(&existingVersion).Error

	if err == nil {
		// 版本已存在，返回错误
		return nil, nil, fmt.Errorf("version %s/%s/%s already exists", appInfo.Channel, appInfo.Arch[0], appInfo.Version)
	}

	// 版本不存在，把解压后的内容直接提交到用户仓库
	ref := m.ostreeManager.BuildRef(
		appInfo.Channel,
		appInfo.ID,
		appInfo.Version,
		appInfo.Arch[0], // 使用第一个架构
		appInfo.Module,
	)
	commitID, err := m.ostreeManager.CommitDir(
		tempDir,
		username,
		appInfo.Channel,
		appInfo.ID,
		appInfo.Version,
		appInfo.Arch[0],
		appInfo.Module,
	)
	if err != nil {
		// 新创建的应用还没有成功上传的版本，清理掉这条空记录
		if createdApp {
			database.DB.Delete(&app)
		}
		return nil, nil, fmt.Errorf("failed to commit to OSTree: %w", err)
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
		// 补偿：并发上传同版本时唯一索引会让其中一个失败。
		// 若胜出的记录已经写入，把 ref 恢复为它指向的 commit，保证 ref 与数据库一致；
		// 没有胜出记录时，只有 ref 仍指向本次 commit 才删除。
		var winner model.AppVersion
		winnerErr := database.DB.Where("app_id = ? AND version = ? AND channel = ? AND arch = ? AND module = ?",
			app.ID, appInfo.Version, appInfo.Channel, appInfo.Arch[0], appInfo.Module).First(&winner).Error
		if winnerErr == nil && winner.CommitID != "" && winner.CommitID != commitID {
			if setErr := m.ostreeManager.SetRef(username, ref, winner.CommitID); setErr != nil {
				log.Printf("failed to restore ref %s to %s: %v", ref, winner.CommitID, setErr)
			}
		} else if current, resolveErr := m.ostreeManager.ResolveRef(username, ref); resolveErr == nil && current == commitID {
			if delErr := m.ostreeManager.DeleteRef(username, ref); delErr != nil {
				log.Printf("failed to rollback ref %s: %v", ref, delErr)
			}
		}
		if createdApp {
			database.DB.Delete(&app)
		}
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
		Where("app_versions.id = ? AND applications.user_id = ?", versionID, userID).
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

	// 动态构建用户仓库中的 ref
	ref := m.ostreeManager.BuildRef(
		version.Channel, app.IDStr,
		version.Version, version.Arch, version.Module,
	)

	// 从用户仓库删除引用
	if err := m.ostreeManager.DeleteRef(user.Username, ref); err != nil {
		return fmt.Errorf("failed to delete from OSTree: %w", err)
	}

	// 删除数据库记录
	if err := database.DB.Delete(&version).Error; err != nil {
		return fmt.Errorf("failed to delete version from database: %w", err)
	}

	// 异步清理不再被引用的对象（与其他用户仓库共享的硬链接不受影响）
	m.pruneAsync(user.Username)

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
	if err := database.DB.Where("app_id = ?", appID).Find(&versions).Error; err != nil {
		return fmt.Errorf("failed to query versions: %w", err)
	}

	// 删除所有版本在用户仓库中的引用
	for _, version := range versions {
		ref := m.ostreeManager.BuildRef(
			version.Channel, app.IDStr,
			version.Version, version.Arch, version.Module,
		)
		if err := m.ostreeManager.DeleteRef(user.Username, ref); err != nil {
			// 记录错误但继续删除其他版本
			log.Printf("failed to delete OSTree ref %s for version %d: %v", ref, version.ID, err)
		}
	}

	// 删除所有版本的数据库记录
	if err := database.DB.Where("app_id = ?", appID).Delete(&model.AppVersion{}).Error; err != nil {
		return fmt.Errorf("failed to delete versions: %w", err)
	}

	// 删除应用记录
	if err := database.DB.Delete(&app).Error; err != nil {
		return fmt.Errorf("failed to delete application: %w", err)
	}

	// 异步清理不再被引用的对象（与其他用户仓库共享的硬链接不受影响）
	m.pruneAsync(user.Username)

	return nil
}

// lockUpload 获取「用户 + 应用」维度的上传锁，返回解锁函数
func (m *Manager) lockUpload(key string) func() {
	value, _ := m.uploadLocks.LoadOrStore(key, &sync.Mutex{})
	mutex := value.(*sync.Mutex)
	mutex.Lock()
	return mutex.Unlock
}

// pruneAsync 异步清理用户仓库中不再被引用的对象
func (m *Manager) pruneAsync(username string) {
	go func() {
		if err := m.ostreeManager.Prune(username); err != nil {
			log.Printf("prune user repo %s failed: %v", username, err)
		}
	}()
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
