package app

import (
	"debug/elf"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/myml/linglong-tools/v2/pkg/uab"
	"github.com/wrj97/linglong-hub/internal/database"
	"github.com/wrj97/linglong-hub/internal/model"
	"github.com/wrj97/linglong-hub/internal/ostree"
	"github.com/wrj97/linglong-hub/internal/sign"
)

// defaultAllowedTypes 默认允许上传的包格式：
//   - .tgz：玲珑 layer 的 tgz 包，解压后读取 info.json
//   - .uab：玲珑离线包，用 linglong-tools 读取元信息并解压出应用层
var defaultAllowedTypes = []string{".tgz", ".uab"}

// AppInfo 应用信息 (info.json)
type AppInfo struct {
	SchemaVersion string                 `json:"schema_version"`
	ID            string                 `json:"id"`
	Appid         string                 `json:"appid"`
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
	allowedTypes  []string

	// uploadLocks 按「用户 + 应用」串行化上传，避免并发请求互相覆盖 ref
	// 或同时插入重复版本记录（单实例部署下的进程内锁）
	uploadLocks sync.Map // map[string]*sync.Mutex
}

// NewManager 创建应用管理器
func NewManager(ostreeManager *ostree.Manager, signManager *sign.Manager, tempDir string, maxFileSize int64, allowedTypes []string) *Manager {
	if len(allowedTypes) == 0 {
		allowedTypes = defaultAllowedTypes
	}
	return &Manager{
		ostreeManager: ostreeManager,
		signManager:   signManager,
		tempDir:       tempDir,
		maxFileSize:   maxFileSize,
		allowedTypes:  allowedTypes,
	}
}

// Upload 上传应用
//
// 支持两种格式：
//   - .tgz：解压后读取根目录的 info.json，整个目录提交到 OSTree；
//   - .uab：用 linglong-tools 的 Extract 解压 bundle 和签名，
//     要求 layers/ 下只有一条 layers/<id>/<module>，提交该目录。
func (m *Manager) Upload(userID int64, username string, fileHeader *multipart.FileHeader) (*model.Application, *model.AppVersion, error) {
	// 验证文件大小
	if fileHeader.Size > m.maxFileSize {
		return nil, nil, fmt.Errorf("file size exceeds limit (%d bytes)", m.maxFileSize)
	}

	// 验证文件类型。不能用 filepath.Ext：它只看最后一段扩展名
	ext := m.matchUploadType(fileHeader.Filename)
	if ext == "" {
		return nil, nil, fmt.Errorf("invalid file type %q, only %s is supported", fileHeader.Filename, strings.Join(m.allowedTypes, ", "))
	}

	if err := os.MkdirAll(m.tempDir, 0755); err != nil {
		return nil, nil, fmt.Errorf("failed to create temp directory: %w", err)
	}
	// 每次上传使用独立目录，避免并发上传同名文件互相覆盖
	workDir, err := os.MkdirTemp(m.tempDir, "upload-")
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create temp directory: %w", err)
	}
	defer os.RemoveAll(workDir)

	// 保存上传的文件。.uab 的读取依赖扩展名，因此临时文件保留原扩展名
	archivePath := filepath.Join(workDir, "upload"+ext)
	if err := saveUploadedFile(fileHeader, archivePath); err != nil {
		return nil, nil, err
	}

	var appInfo *AppInfo
	var contentDir string
	if ext == ".uab" {
		appInfo, contentDir, err = m.prepareUAB(archivePath, workDir)
	} else {
		contentDir = filepath.Join(workDir, "content")
		if err := os.MkdirAll(contentDir, 0755); err != nil {
			return nil, nil, fmt.Errorf("failed to create temp directory: %w", err)
		}
		if err := m.extractArchive(archivePath, contentDir); err != nil {
			return nil, nil, fmt.Errorf("failed to extract %s: %w", ext, err)
		}
		appInfo, err = readAppInfo(contentDir)
	}
	if err != nil {
		return nil, nil, err
	}

	appInfo.normalize()
	if err := appInfo.validate(); err != nil {
		return nil, nil, err
	}

	return m.saveApp(userID, username, appInfo, contentDir)
}

// prepareUAB 用 linglong-tools 解析 .uab：元信息来自 ELF 的 linglong.meta 段，
// 应用内容位于解压后 bundle 的 layers/<id>/<module> 目录。
func (m *Manager) prepareUAB(archivePath, workDir string) (*AppInfo, string, error) {
	file, err := uab.Open(archivePath)
	if err != nil {
		return nil, "", fmt.Errorf("failed to open uab: %w", err)
	}
	defer file.Close()

	bundleDir := filepath.Join(workDir, "bundle")
	// 部分发行版的 fsck.erofs 不会自动创建 --extract 目标目录，
	// 会报 "path is not a directory"，这里先建好
	if err := os.MkdirAll(bundleDir, 0755); err != nil {
		return nil, "", fmt.Errorf("failed to create uab extract directory: %w", err)
	}
	if err := extractUAB(file, archivePath, bundleDir); err != nil {
		return nil, "", fmt.Errorf("failed to extract uab (fsck.erofs from erofs-utils is required): %w", err)
	}

	contentDir, err := findSingleUABLayerDir(bundleDir)
	if err != nil {
		return nil, "", err
	}

	appInfo, err := readAppInfo(contentDir)
	if err != nil {
		return nil, "", err
	}
	return appInfo, contentDir, nil
}

// extractUAB 解压 bundle 和签名。
//
// erofs-utils 1.9 的 fsck.erofs 在 --extract 时会先把 packed inode 当成
// 根文件写到目标目录，导致 "path is not a directory" 或 "File exists"。
// 1.9 新增的 --path=/ 可以只从根目录开始解压，绕过这个问题；旧版本没有
// --path，仍使用 uab.Extract 的默认逻辑。
func extractUAB(file *uab.UAB, archivePath, bundleDir string) error {
	if !fsckSupportsPathRoot() {
		return file.Extract(bundleDir)
	}

	if err := extractUABBundleWithPathRoot(file, archivePath, bundleDir); err != nil {
		return err
	}
	return extractUABSign(file, bundleDir)
}

func fsckSupportsPathRoot() bool {
	out, err := exec.Command("fsck.erofs", "--help").CombinedOutput()
	return err == nil && strings.Contains(string(out), "--path=")
}

func extractUABBundleWithPathRoot(file *uab.UAB, archivePath, bundleDir string) error {
	bundleName, ok := file.MetaInfo().Sections["bundle"]
	if !ok {
		return errors.New("couldn't find bundle section name")
	}

	elfFile, err := elf.Open(archivePath)
	if err != nil {
		return fmt.Errorf("open uab elf: %w", err)
	}
	defer elfFile.Close()

	bundle := elfFile.Section(bundleName)
	if bundle == nil {
		return fmt.Errorf("couldn't find section %s in %s", bundleName, archivePath)
	}

	out, err := exec.Command("fsck.erofs",
		"--path=/",
		fmt.Sprintf("--offset=%d", bundle.Offset),
		fmt.Sprintf("--extract=%s", bundleDir),
		archivePath,
	).CombinedOutput()
	if err != nil {
		return fmt.Errorf("fsck erofs failed: %w %s", err, out)
	}
	return nil
}

// extractUABSign 与 uab.Extract 的签名处理保持一致，等 upstream 修复
// erofs-utils 1.9 的 --extract 问题后可以删掉。
func extractUABSign(file *uab.UAB, bundleDir string) error {
	if !file.HasSign() {
		return nil
	}

	appLayerPath, err := file.AppLayerPath()
	if err != nil {
		return fmt.Errorf("get app layer path error: %w", err)
	}
	signPath := filepath.Join(bundleDir, appLayerPath, "entries/share/deepin-elf-verify/.elfsign")
	if err := os.MkdirAll(signPath, 0755); err != nil && !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("mkdir sign path: %w", err)
	}
	if err := file.ExtractSign(signPath); err != nil {
		return fmt.Errorf("extract uab sign: %w", err)
	}
	return nil
}

// findSingleUABLayerDir 返回 layers/<id>/<module>。
// 只接受 layers 下唯一一个层目录，且该层目录下唯一一个 module 目录；
// 多于一个（或没有）直接报错，避免一次上传悄悄丢掉其他层。
func findSingleUABLayerDir(bundleDir string) (string, error) {
	layersDir := filepath.Join(bundleDir, "layers")
	idDir, err := singleSubdir(layersDir, "layers")
	if err != nil {
		return "", err
	}

	layerDir, err := singleSubdir(idDir, filepath.Join("layers", filepath.Base(idDir)))
	if err != nil {
		return "", err
	}
	return layerDir, nil
}

func singleSubdir(parent, label string) (string, error) {
	entries, err := os.ReadDir(parent)
	if err != nil {
		return "", fmt.Errorf("read %s directory: %w", label, err)
	}

	var dirs []string
	for _, entry := range entries {
		if entry.IsDir() {
			dirs = append(dirs, entry.Name())
		}
	}
	if len(dirs) != 1 {
		return "", fmt.Errorf("%s must contain exactly one directory, found %d", label, len(dirs))
	}
	return filepath.Join(parent, dirs[0]), nil
}

// saveApp 把应用内容提交到用户仓库并写入数据库
func (m *Manager) saveApp(userID int64, username string, appInfo *AppInfo, contentDir string) (*model.Application, *model.AppVersion, error) {
	// 同一用户同一应用的上传串行化，避免并发请求同时通过版本检查、
	// 互相覆盖 ref 或插入重复版本；不同应用之间仍可并行
	unlock := m.lockUpload(username + "|" + appInfo.ID)
	defer unlock()

	// 计算解压后的大小
	extractedSize := m.calculateDirSize(contentDir)

	// 确保用户仓库存在（上传直接提交到用户仓库，不再经过全局父仓库）
	if err := m.ostreeManager.EnsureUserRepo(username); err != nil {
		return nil, nil, fmt.Errorf("failed to ensure user repo: %w", err)
	}

	// 查找或创建应用记录
	createdApp := false
	var app model.Application
	err := database.DB.Where("user_id = ? AND id_str = ?", userID, appInfo.ID).First(&app).Error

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
		contentDir,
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

// matchUploadType 返回文件名匹配到的上传格式（忽略大小写），不匹配时返回空串
func (m *Manager) matchUploadType(filename string) string {
	name := strings.ToLower(filename)
	for _, allowed := range m.allowedTypes {
		if strings.HasSuffix(name, strings.ToLower(allowed)) {
			return strings.ToLower(allowed)
		}
	}
	return ""
}

// saveUploadedFile 把 multipart 文件保存到指定路径
func saveUploadedFile(fileHeader *multipart.FileHeader, dest string) error {
	file, err := fileHeader.Open()
	if err != nil {
		return fmt.Errorf("failed to open file: %w", err)
	}
	defer file.Close()

	out, err := os.Create(dest)
	if err != nil {
		return fmt.Errorf("failed to create temp file: %w", err)
	}
	if _, err := io.Copy(out, file); err != nil {
		out.Close()
		return fmt.Errorf("failed to copy file: %w", err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("failed to close temp file: %w", err)
	}
	return nil
}

// readAppInfo 读取解压目录根部的 info.json
func readAppInfo(dir string) (*AppInfo, error) {
	infoData, err := os.ReadFile(filepath.Join(dir, "info.json"))
	if err != nil {
		return nil, fmt.Errorf("info.json not found: %w", err)
	}

	var appInfo AppInfo
	if err := json.Unmarshal(infoData, &appInfo); err != nil {
		return nil, fmt.Errorf("failed to parse info.json: %w", err)
	}
	return &appInfo, nil
}

// normalize 兼容新旧字段并补默认值
func (info *AppInfo) normalize() {
	// 老版本 info.json 使用 appid 字段
	if info.ID == "" {
		info.ID = info.Appid
	}
	if info.Channel == "" {
		info.Channel = "stable" // 默认通道
	}
}

// validate 验证上传所需的必需字段
func (info *AppInfo) validate() error {
	if info.ID == "" {
		return fmt.Errorf("missing required field: id")
	}
	if info.Name == "" {
		return fmt.Errorf("missing required field: name")
	}
	if info.Version == "" {
		return fmt.Errorf("missing required field: version")
	}
	if len(info.Arch) == 0 || info.Arch[0] == "" {
		return fmt.Errorf("missing required field: arch")
	}
	return nil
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

// extractArchive 解压 tgz 文件
func (m *Manager) extractArchive(tarFile, destDir string) error {
	// 使用 tar 命令解压（更可靠，自动识别压缩格式）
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
