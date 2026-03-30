package ostree

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/wrj97/linglong-hub/internal/sign"
)

// Manager OSTree 管理器
type Manager struct {
	GlobalRepo   string
	ReposBase    string
	CollectionID string
	signManager  *sign.Manager
}

// NewManager 创建 OSTree 管理器
func NewManager(globalRepo, reposBase, collectionID string, signManager *sign.Manager) *Manager {
	// 转换为绝对路径，避免在不同目录下执行命令时路径错误
	absGlobalRepo, _ := filepath.Abs(globalRepo)
	absReposBase, _ := filepath.Abs(reposBase)

	return &Manager{
		GlobalRepo:   absGlobalRepo,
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

// Commit 提交到 Global OSTree 仓库
// 接收一个 tar 包 Reader，解压并提交到 OSTree
func (m *Manager) Commit(tarFile io.Reader, username, channel, appID, version, arch, module string) (string, error) {
	ref := m.BuildGlobalRef(username, channel, appID, version, arch, module)

	// 创建临时目录用于解压
	tempDir := fmt.Sprintf("/tmp/ostree-temp-%d", time.Now().UnixNano())

	// 1. 先将 tar 包写到临时文件
	tempTarFile := fmt.Sprintf("/tmp/upload-%d.tar.xz", time.Now().UnixNano())
	tempTar, err := os.Create(tempTarFile)
	if err != nil {
		return "", fmt.Errorf("创建临时文件失败: %w", err)
	}
	defer os.Remove(tempTarFile)
	defer tempTar.Close()

	if _, err := io.Copy(tempTar, tarFile); err != nil {
		return "", fmt.Errorf("写入临时文件失败: %w", err)
	}
	tempTar.Close()

	// 2. 创建临时目录供 ostree commit 使用
	if err := os.MkdirAll(tempDir, 0755); err != nil {
		return "", fmt.Errorf("创建临时目录失败: %w", err)
	}
	defer os.RemoveAll(tempDir)

	// 3. 解压 tar 包到临时目录
	cmd := exec.Command("tar", "-xf", tempTarFile, "-C", tempDir)
	if output, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("解压 tar 包失败: %w, 输出: %s", err, string(output))
	}

	// 4. 验证 info.json 是否存在
	infoFile := fmt.Sprintf("%s/info.json", tempDir)
	if _, err := os.Stat(infoFile); os.IsNotExist(err) {
		return "", fmt.Errorf("info.json 文件不存在")
	}

	// 5. 执行 ostree commit（在仓库目录下执行）
	args := []string{
		"commit",
		"--branch=" + ref,
		"--tree=dir=" + tempDir,
		"--generate-sizes",
		"--no-bindings",
		fmt.Sprintf("--subject=Upload %s by %s", version, username),
	}

	// 添加 ed25519 签名支持（传递密钥内容的 base64 字符串而不是路径）
	if m.signManager != nil && m.signManager.GetKeyContent() != "" {
		args = append(args, "--sign="+m.signManager.GetKeyContent())
		args = append(args, "--sign-type=ed25519")
	}

	output, err := m.runOstree(m.GlobalRepo, args...)
	if err != nil {
		return "", fmt.Errorf("OSTree commit 失败: %w, 输出: %s", err, output)
	}

	// 6. 获取 commit 的 checksum
	output, err = m.runOstree(m.GlobalRepo, "rev-parse", ref)
	if err != nil {
		return "", fmt.Errorf("获取 commit checksum 失败: %w, 输出: %s", err, output)
	}
	commitID := strings.TrimSpace(output)

	return commitID, nil
}

// PullLocal 从 Global OSTree 复制到 Dev OSTree (使用硬链接)
func (m *Manager) PullLocal(username, commitID string) error {
	devRepo := m.buildDevRepoPath(username)

	// 确保 Dev 仓库存在
	if err := m.EnsureDevRepo(username); err != nil {
		return fmt.Errorf("确保 Dev 仓库存在失败: %w", err)
	}

	// 执行 ostree pull-local（在目标仓库目录下执行）
	args := []string{
		"pull-local",
		"--disable-verify-bindings",
		m.GlobalRepo,
		commitID,
	}

	output, err := m.runOstree(devRepo, args...)
	if err != nil {
		return fmt.Errorf("OSTree pull-local 失败: %w, 输出: %s", err, output)
	}

	return nil
}

// PullLocalWithRef 使用 commitID 从 Global OSTree 复制到 Dev OSTree，并创建指定的 ref
func (m *Manager) PullLocalWithRef(username, commitID, devRef string) error {
	devRepo := m.buildDevRepoPath(username)

	// 确保 Dev 仓库存在
	if err := m.EnsureDevRepo(username); err != nil {
		return fmt.Errorf("确保 Dev 仓库存在失败: %w", err)
	}

	// 使用 commitID pull 数据（不创建 ref）
	args := []string{
		"pull-local",
		"--disable-verify-bindings",
		m.GlobalRepo,
		commitID,
	}

	output, err := m.runOstree(devRepo, args...)
	if err != nil {
		return fmt.Errorf("OSTree pull-local 失败: %w, 输出: %s", err, output)
	}

	// 创建 devRef 指向该 commit
	args = []string{
		"refs",
		"--create=" + devRef,
		commitID,
	}

	output, err = m.runOstree(devRepo, args...)
	if err != nil {
		return fmt.Errorf("OSTree refs --create 失败: %w, 输出: %s", err, output)
	}

	// 刷新 summary
	if err := m.updateSummary(devRepo); err != nil {
		return fmt.Errorf("刷新 summary 失败: %w", err)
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

// Delete 从仓库删除引用
// 先从 Dev 删除，再从 Global 删除
func (m *Manager) Delete(username, refGlobal, refDev string) error {
	// 先从 Global 仓库删除
	if refGlobal != "" {
		args := []string{
			"refs",
			"--delete",
			refGlobal,
		}
		output, err := m.runOstree(m.GlobalRepo, args...)
		if err != nil {
			// 删除失败记录日志但不中断
			fmt.Printf("从 Global 删除引用失败: %s, 输出: %s\n", err, output)
		}
	}

	// 从 Dev 仓库删除
	if refDev != "" && username != "" {
		devRepo := m.buildDevRepoPath(username)
		args := []string{
			"refs",
			"--delete",
			refDev,
		}
		output, err := m.runOstree(devRepo, args...)
		if err != nil {
			return fmt.Errorf("从 Dev 删除引用失败: %w, 输出: %s", err, output)
		}

		// 刷新 summary
		if err := m.updateSummary(devRepo); err != nil {
			return fmt.Errorf("刷新 summary 失败: %w", err)
		}
	}

	return nil
}

// Prune 清理孤立对象
func (m *Manager) Prune() error {
	args := []string{
		"prune",
		"--refs-only",
		"--depth=0",
	}

	output, err := m.runOstree(m.GlobalRepo, args...)
	if err != nil {
		return fmt.Errorf("OSTree prune 失败: %w, 输出: %s", err, output)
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

// EnsureDevRepo 确保用户 Dev 仓库存在
func (m *Manager) EnsureDevRepo(username string) error {
	devRepo := m.buildDevRepoPath(username)

	// 检查仓库目录是否存在
	if _, err := os.Stat(devRepo); os.IsNotExist(err) {
		// 仓库不存在，初始化
		return m.InitRepo(devRepo)
	}

	// 检查是否是有效的 OSTree 仓库
	_, err := m.runOstree(devRepo, "refs", "--list")
	if err != nil {
		// 不是有效的仓库，重新初始化
		if err := os.RemoveAll(devRepo); err != nil {
			return fmt.Errorf("删除无效仓库失败: %w", err)
		}
		return m.InitRepo(devRepo)
	}

	return nil
}

// BuildGlobalRef 构建 Global OSTree 引用
func (m *Manager) BuildGlobalRef(username, channel, appID, version, arch, module string) string {
	return fmt.Sprintf("%s/%s/%s/%s/%s/%s", username, channel, appID, version, arch, module)
}

// BuildDevRef 构建 Dev OSTree 引用
func (m *Manager) BuildDevRef(channel, appID, version, arch, module string) string {
	return fmt.Sprintf("%s/%s/%s/%s/%s", channel, appID, version, arch, module)
}

// buildDevRepoPath 构建 Dev OSTree 仓库路径
func (m *Manager) buildDevRepoPath(username string) string {
	return fmt.Sprintf("%s/%s", m.ReposBase, username)
}

// GetRepoPath 获取仓库路径
func (m *Manager) GetRepoPath(repoType string, username string) string {
	if repoType == "global" {
		return m.GlobalRepo
	}
	return m.buildDevRepoPath(username)
}

// GetSize 获取引用对应的数据大小
func (m *Manager) GetSize(ref string) (string, error) {
	if _, err := os.Stat(m.GlobalRepo); os.IsNotExist(err) {
		return "0 B", fmt.Errorf("仓库不存在: %s", m.GlobalRepo)
	}

	args := []string{
		"ls",
		"-R",
		"-l",
		ref,
	}

	output, err := m.runOstree(m.GlobalRepo, args...)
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

// Health 检查 OSTree 仓库健康状态
func (m *Manager) Health() (bool, error) {
	// 检查 Global 仓库
	if _, err := os.Stat(m.GlobalRepo); os.IsNotExist(err) {
		return false, fmt.Errorf("Global 仓库不存在: %s", m.GlobalRepo)
	}

	// 检查 Global 仓库是否有效
	output, err := m.runOstree(m.GlobalRepo, "refs", "--list")
	if err != nil {
		return false, fmt.Errorf("Global 仓库检查失败: %w, 输出: %s", err, output)
	}

	return true, nil
}

// ListRefs 列出仓库中的所有引用
func (m *Manager) ListRefs(repoType string, username string) ([]string, error) {
	var repoPath string
	if repoType == "global" {
		repoPath = m.GlobalRepo
	} else if repoType == "dev" && username != "" {
		repoPath = m.buildDevRepoPath(username)
	} else {
		return nil, fmt.Errorf("无效的仓库类型或 username")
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

// Show 显示引用的详细信息
func (m *Manager) Show(ref string) (string, error) {
	output, err := m.runOstree(m.GlobalRepo, "show", ref)
	if err != nil {
		return "", fmt.Errorf("OSTree show 失败: %w, 输出: %s", err, output)
	}
	return output, nil
}
