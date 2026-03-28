package ostree

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Manager OSTree 管理器
type Manager struct {
	GlobalRepo string
	ReposBase  string
}

// NewManager 创建 OSTree 管理器
func NewManager(globalRepo, reposBase string) *Manager {
	return &Manager{
		GlobalRepo: globalRepo,
		ReposBase:  reposBase,
	}
}

// Commit 提交到 Global OSTree 仓库
// 接收一个 tar 包 Reader，解压并提交到 OSTree
func (m *Manager) Commit(tarFile io.Reader, username, channel, appID, version, arch, module string) (string, error) {
	ref := m.BuildGlobalRef(username, channel, appID, version, arch, module)

	// 创建临时目录用于挂载 checkout
	tempDir := fmt.Sprintf("/tmp/ostree-temp-%d", time.Now().UnixNano())

	// 1. 使用 ostree commit 提交内容
	// 先将 tar 包写到临时文件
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
	if err := exec.Command("mkdir", "-p", tempDir).Run(); err != nil {
		return "", fmt.Errorf("创建临时目录失败: %w", err)
	}
	defer exec.Command("rm", "-rf", tempDir).Run()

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

	// 5. 执行 ostree commit
	args := []string{
		"--repo=" + m.GlobalRepo,
		"--branch=" + ref,
		"--tree=dir=" + tempDir,
		"--gpg-sign=",
	}

	// 如果有 commit message，可以添加 --subject 参数
	cmd = exec.Command("ostree", args...)
	if output, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("OSTree commit 失败: %w, 输出: %s", err, string(output))
	}

	// 6. 获取 commit 的 checksum
	cmd = exec.Command("ostree", "rev-parse", "--repo="+m.GlobalRepo, ref)
	checksumOutput, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("获取 commit checksum 失败: %w, 输出: %s", err, string(checksumOutput))
	}
	commitID := strings.TrimSpace(string(checksumOutput))

	return commitID, nil
}

// PullLocal 从 Global OSTree 复制到 Dev OSTree (使用硬链接)
func (m *Manager) PullLocal(username, commitID string) error {
	devRepo := m.buildDevRepoPath(username)

	// 确保 Dev 仓库存在
	if err := m.EnsureDevRepo(username); err != nil {
		return fmt.Errorf("确保 Dev 仓库存在失败: %w", err)
	}

	// 执行 ostree pull-local
	args := []string{
		"--repo=" + devRepo,
		"pull-local",
		m.GlobalRepo,
		commitID,
	}

	cmd := exec.Command("ostree", args...)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("OSTree pull-local 失败: %w, 输出: %s", err, string(output))
	}

	// 将 pull 的 commit 设置为当前 ref
	// 需要根据 info.json 的信息构建 ref
	// 这里需要在调用前先解析 info.json 获取 ref 信息
	// 暂时返回 nil，实际需要传入 ref 信息

	return nil
}

// PullLocalWithRef 使用 ref 从 Global OSTree 复制到 Dev OSTree
func (m *Manager) PullLocalWithRef(username, ref string) error {
	devRepo := m.buildDevRepoPath(username)

	// 确保 Dev 仓库存在
	if err := m.EnsureDevRepo(username); err != nil {
		return fmt.Errorf("确保 Dev 仓库存在失败: %w", err)
	}

	// 执行 ostree pull-local
	args := []string{
		"--repo=" + devRepo,
		"pull-local",
		m.GlobalRepo,
		ref,
	}

	cmd := exec.Command("ostree", args...)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("OSTree pull-local 失败: %w, 输出: %s", err, string(output))
	}

	return nil
}

// Delete 从仓库删除引用
// 先从 Dev 删除，再从 Global 删除
func (m *Manager) Delete(username, refGlobal, refDev string) error {
	// 先从 Global 仓库删除
	if refGlobal != "" {
		args := []string{
			"--repo=" + m.GlobalRepo,
			"refs",
			"--delete",
			refGlobal,
		}
		cmd := exec.Command("ostree", args...)
		if output, err := cmd.CombinedOutput(); err != nil {
			// 删除失败记录日志但不中断
			// 因为即使 Global 删除失败，也删除 Dev 引用
			fmt.Printf("从 Global 删除引用失败: %s, 输出: %s\n", err, string(output))
		}
	}

	// 从 Dev 仓库删除
	if refDev != "" && username != "" {
		devRepo := m.buildDevRepoPath(username)
		args := []string{
			"--repo=" + devRepo,
			"refs",
			"--delete",
			refDev,
		}
		cmd := exec.Command("ostree", args...)
		if output, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("从 Dev 删除引用失败: %w, 输出: %s", err, string(output))
		}
	}

	return nil
}

// Prune 清理孤立对象
// 从 Global 仓库删除没有被任何引用引用的对象
func (m *Manager) Prune() error {
	args := []string{
		"--repo=" + m.GlobalRepo,
		"prune",
		"--refs-only",
		"--depth=0",
	}

	cmd := exec.Command("ostree", args...)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("OSTree prune 失败: %w, 输出: %s", err, string(output))
	}

	return nil
}

// InitRepo 初始化 OSTree 仓库
func (m *Manager) InitRepo(repoPath string) error {
	args := []string{
		"init",
		"--repo=",
		repoPath,
		"--mode=archive-z2",
	}

	if err := exec.Command("ostree", args...).Run(); err != nil {
		return fmt.Errorf("failed to initialize OSTree repo: %w", err)
	}
	return nil
}

// EnsureDevRepo 确保用户 Dev 仓库存在
func (m *Manager) EnsureDevRepo(username string) error {
	devRepo := m.buildDevRepoPath(username)

	// 检查仓库目录是否存在
	if _, err := exec.Command("test", "-d", devRepo).CombinedOutput(); err != nil {
		// 仓库不存在，初始化
		return m.InitRepo(devRepo)
	}

	// 检查是否是有效的 OSTree 仓库
	if _, err := exec.Command("ostree", "--repo="+devRepo, "show").CombinedOutput(); err != nil {
		// 不是有效的仓库，重新初始化
		if err := exec.Command("rm", "-rf", devRepo).Run(); err != nil {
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
		"--repo=" + m.GlobalRepo,
		"ls",
		"-R", // 递归
		"-l", // 显示详细信息（包括文件大小）
		ref,
	}

	cmd := exec.Command("ostree", args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return "0 B", fmt.Errorf("OSTree ls 失败: %w, 输出: %s", err, string(output))
	}

	// 解析输出计算总大小
	lines := strings.Split(string(output), "\n")
	var totalSize int64
	for _, line := range lines {
		if line == "" {
			continue
		}
		// 格式类似: -rw-r--r--    0 root root 1234567 Jan 01 00:00 file
		// 需要解析文件大小
		fields := strings.Fields(line)
		if len(fields) >= 6 {
			// 尝试解析第 5 个字段作为大小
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
	cmd := exec.Command("ostree", "--repo="+m.GlobalRepo, "show")
	if output, err := cmd.CombinedOutput(); err != nil {
		return false, fmt.Errorf("Global 仓库检查失败: %w, 输出: %s", err, string(output))
	}

	// 统计引用数量
	cmd = exec.Command("ostree", "--repo="+m.GlobalRepo, "refs", "--list")
	output, err := cmd.CombinedOutput()
	if err != nil {
		return false, fmt.Errorf("获取引用列表失败: %w, 输出: %s", err, string(output))
	}
	refCount := len(strings.Split(strings.TrimSpace(string(output)), "\n"))

	// 如果只有一个空行，说明没有引用
	if refCount == 1 && strings.TrimSpace(string(output)) == "" {
		return true, nil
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

	cmd := exec.Command("ostree", "--repo="+repoPath, "refs", "--list")
	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("获取引用列表失败: %w, 输出: %s", err, string(output))
	}

	refs := strings.Split(strings.TrimSpace(string(output)), "\n")
	if len(refs) == 1 && refs[0] == "" {
		return []string{}, nil
	}

	return refs, nil
}

// Show 显示引用的详细信息
func (m *Manager) Show(ref string) (string, error) {
	cmd := exec.Command("ostree", "--repo="+m.GlobalRepo, "show", ref)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("OSTree show 失败: %w, 输出: %s", err, string(output))
	}
	return string(output), nil
}
