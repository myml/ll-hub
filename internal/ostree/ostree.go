package ostree

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/wrj97/linglong-hub/internal/sign"
)

// Manager OSTree 仓库管理器
//
// 每个用户一个独立仓库，上传时直接把内容 commit 到用户自己的仓库，
// 不再维护全局父仓库、也不再使用 pull-local 复制对象。
// 不同用户仓库之间的重复内容由 DedupObjects 定时扫描 objects 目录、
// 用硬链接合并成同一份磁盘数据（见 dedup.go）。
type Manager struct {
	ReposBase    string
	CollectionID string
	signManager  *sign.Manager

	// maintenanceMu 串行化去重扫描和 prune，避免两者同时改写 objects 目录
	maintenanceMu sync.Mutex
}

// NewManager 创建 OSTree 管理器
func NewManager(reposBase, collectionID string, signManager *sign.Manager) *Manager {
	// 转换为绝对路径，避免在不同目录下执行命令时路径错误
	absReposBase, _ := filepath.Abs(reposBase)

	return &Manager{
		ReposBase:    absReposBase,
		CollectionID: collectionID,
		signManager:  signManager,
	}
}

// runOstree 在指定仓库目录下执行 ostree 命令
func (m *Manager) runOstree(repoPath string, args ...string) (string, error) {
	cmd := exec.Command("ostree", args...)
	cmd.Dir = repoPath
	output, err := cmd.CombinedOutput()
	return string(output), err
}

// CommitDir 把解压好的目录直接提交到用户仓库
// 返回该 ref 对应的 commit id
func (m *Manager) CommitDir(dir, username, channel, appID, version, arch, module string) (string, error) {
	if err := m.EnsureUserRepo(username); err != nil {
		return "", err
	}

	repoPath := m.UserRepoPath(username)
	ref := m.BuildRef(channel, appID, version, arch, module)

	args := []string{
		"commit",
		"--branch=" + ref,
		"--tree=dir=" + dir,
		"--generate-sizes",
		"--no-bindings",
		fmt.Sprintf("--subject=Upload %s by %s", version, username),
	}

	// 添加 ed25519 签名支持（传递密钥内容的 base64 字符串而不是路径）
	if m.signManager != nil && m.signManager.GetKeyContent() != "" {
		args = append(args, "--sign="+m.signManager.GetKeyContent())
		args = append(args, "--sign-type=ed25519")
	}

	output, err := m.runOstree(repoPath, args...)
	if err != nil {
		return "", fmt.Errorf("OSTree commit 失败: %w, 输出: %s", err, output)
	}

	// 刷新 summary，客户端通过 /repos/<user>/summary 解析可用 ref
	if err := m.updateSummary(repoPath); err != nil {
		return "", fmt.Errorf("刷新 summary 失败: %w", err)
	}

	// 获取 commit 的 checksum
	output, err = m.runOstree(repoPath, "rev-parse", ref)
	if err != nil {
		return "", fmt.Errorf("获取 commit checksum 失败: %w, 输出: %s", err, output)
	}

	return strings.TrimSpace(output), nil
}

// DeleteRef 删除用户仓库中的引用并刷新 summary
func (m *Manager) DeleteRef(username, ref string) error {
	if ref == "" {
		return nil
	}

	repoPath := m.UserRepoPath(username)

	output, err := m.runOstree(repoPath, "refs", "--delete", ref)
	if err != nil {
		// ref 不存在时视为已删除，保证删除接口幂等
		if strings.Contains(output, "not found") || strings.Contains(output, "No such ref") {
			return nil
		}
		return fmt.Errorf("删除引用 %s 失败: %w, 输出: %s", ref, err, output)
	}

	return m.updateSummary(repoPath)
}

// Prune 清理用户仓库中不再被引用的对象
//
// 对象可能与其他用户仓库共享硬链接，这里只会删掉本仓库的目录项，
// 其他仓库仍然保留数据，因此可以安全执行。
func (m *Manager) Prune(username string) error {
	m.maintenanceMu.Lock()
	defer m.maintenanceMu.Unlock()

	repoPath := m.UserRepoPath(username)
	args := []string{
		"prune",
		"--refs-only",
		"--depth=0",
	}

	output, err := m.runOstree(repoPath, args...)
	if err != nil {
		return fmt.Errorf("OSTree prune 失败: %w, 输出: %s", err, output)
	}

	return nil
}

// updateSummary 刷新仓库的 summary 文件
func (m *Manager) updateSummary(repoPath string) error {
	args := []string{
		"summary",
		"-u",
	}

	// 添加签名支持到 summary（传递密钥内容的 base64 字符串而不是路径）
	if m.signManager != nil && m.signManager.GetKeyContent() != "" {
		args = append(args, "--sign="+m.signManager.GetKeyContent())
		args = append(args, "--sign-type=ed25519")
	}

	output, err := m.runOstree(repoPath, args...)
	if err != nil {
		return fmt.Errorf("OSTree summary -u 失败: %w, 输出: %s", err, output)
	}
	return nil
}

// InitRepo 初始化 OSTree 仓库
func (m *Manager) InitRepo(repoPath string) error {
	if err := os.MkdirAll(repoPath, 0755); err != nil {
		return fmt.Errorf("创建仓库目录失败: %w", err)
	}

	// init 命令需要使用绝对路径
	absRepoPath, _ := filepath.Abs(repoPath)
	args := []string{
		"init",
		"--repo=" + absRepoPath,
		"--mode=archive-z2",
		"--collection-id=" + m.CollectionID,
	}

	cmd := exec.Command("ostree", args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("failed to initialize OSTree repo: %w, 输出: %s", err, string(output))
	}
	return nil
}

// EnsureUserRepo 确保用户仓库存在
func (m *Manager) EnsureUserRepo(username string) error {
	repoPath := m.UserRepoPath(username)

	// 检查仓库目录是否存在
	if _, err := os.Stat(repoPath); os.IsNotExist(err) {
		// 仓库不存在，初始化；并发上传时可能已被其他请求创建
		if initErr := m.InitRepo(repoPath); initErr != nil {
			if _, refErr := m.runOstree(repoPath, "refs", "--list"); refErr != nil {
				return initErr
			}
		}
		return nil
	}

	// 检查是否是有效的 OSTree 仓库
	_, err := m.runOstree(repoPath, "refs", "--list")
	if err != nil {
		// 不是有效的仓库，重新初始化
		if err := os.RemoveAll(repoPath); err != nil {
			return fmt.Errorf("删除无效仓库失败: %w", err)
		}
		return m.InitRepo(repoPath)
	}

	return nil
}

// BuildRef 构建用户仓库中的引用：channel/appID/version/arch/module
func (m *Manager) BuildRef(channel, appID, version, arch, module string) string {
	return fmt.Sprintf("%s/%s/%s/%s/%s", channel, appID, version, arch, module)
}

// UserRepoPath 用户仓库路径
func (m *Manager) UserRepoPath(username string) string {
	return filepath.Join(m.ReposBase, username)
}

// GetSize 获取引用对应的数据大小
func (m *Manager) GetSize(username, ref string) (string, error) {
	repoPath := m.UserRepoPath(username)
	if _, err := os.Stat(repoPath); os.IsNotExist(err) {
		return "0 B", fmt.Errorf("仓库不存在: %s", repoPath)
	}

	args := []string{
		"ls",
		"-R",
		"-l",
		ref,
	}

	output, err := m.runOstree(repoPath, args...)
	if err != nil {
		return "0 B", fmt.Errorf("OSTree ls 失败: %w, 输出: %s", err, output)
	}

	// 解析输出计算总大小
	lines := strings.Split(output, "\n")
	var totalSize int64
	for _, line := range lines {
		if line == "" {
			continue
		}
		// 格式类似: -rw-r--r--    0 root root 1234567 Jan 01 00:00 file
		fields := strings.Fields(line)
		if len(fields) >= 6 {
			var size int64
			_, err := fmt.Sscanf(fields[5], "%d", &size)
			if err == nil {
				totalSize += size
			}
		}
	}

	return formatSize(totalSize), nil
}

// formatSize 格式化文件大小
func formatSize(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(bytes)/float64(div), "KMGTPE"[exp])
}

// Health 检查仓库根目录健康状态
func (m *Manager) Health() (bool, error) {
	info, err := os.Stat(m.ReposBase)
	if os.IsNotExist(err) {
		return false, fmt.Errorf("仓库目录不存在: %s", m.ReposBase)
	}
	if err != nil {
		return false, fmt.Errorf("仓库目录不可访问: %w", err)
	}
	if !info.IsDir() {
		return false, fmt.Errorf("仓库路径不是目录: %s", m.ReposBase)
	}

	return true, nil
}

// ListRefs 列出用户仓库中的所有引用
func (m *Manager) ListRefs(username string) ([]string, error) {
	repoPath := m.UserRepoPath(username)
	if _, err := os.Stat(repoPath); os.IsNotExist(err) {
		return []string{}, nil
	}

	output, err := m.runOstree(repoPath, "refs", "--list")
	if err != nil {
		return nil, fmt.Errorf("获取引用列表失败: %w, 输出: %s", err, output)
	}

	refs := strings.Split(strings.TrimSpace(output), "\n")
	if len(refs) == 1 && refs[0] == "" {
		return []string{}, nil
	}

	return refs, nil
}

// SetRef 强制把引用指向指定 commit（并发冲突时用于恢复 ref 与数据库一致）
func (m *Manager) SetRef(username, ref, commitID string) error {
	repoPath := m.UserRepoPath(username)

	output, err := m.runOstree(repoPath, "refs", "--create="+ref, "--force", commitID)
	if err != nil {
		return fmt.Errorf("设置引用 %s -> %s 失败: %w, 输出: %s", ref, commitID, err, output)
	}

	return m.updateSummary(repoPath)
}

// ResolveRef 返回引用当前指向的 commit id
func (m *Manager) ResolveRef(username, ref string) (string, error) {
	output, err := m.runOstree(m.UserRepoPath(username), "rev-parse", ref)
	if err != nil {
		return "", fmt.Errorf("解析引用 %s 失败: %w, 输出: %s", ref, err, output)
	}
	return strings.TrimSpace(output), nil
}

// Show 显示引用的详细信息
func (m *Manager) Show(username, ref string) (string, error) {
	repoPath := m.UserRepoPath(username)
	output, err := m.runOstree(repoPath, "show", ref)
	if err != nil {
		return "", fmt.Errorf("OSTree show 失败: %w, 输出: %s", err, output)
	}
	return output, nil
}

// ListUserRepos 列出所有用户仓库目录名
func (m *Manager) ListUserRepos() ([]string, error) {
	entries, err := os.ReadDir(m.ReposBase)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取仓库目录失败: %w", err)
	}

	users := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		// 只保留有效的 OSTree 仓库
		if _, err := os.Stat(filepath.Join(m.ReposBase, entry.Name(), "objects")); err != nil {
			continue
		}
		users = append(users, entry.Name())
	}
	return users, nil
}
