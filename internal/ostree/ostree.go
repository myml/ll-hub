package ostree

import (
	"fmt"
	"os/exec"
	"strings"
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
func (m *Manager) Commit(username, channel, appID, version, arch, module string) (string, error) {
	ref := m.BuildGlobalRef(username, channel, appID, version, arch, module)

	// TODO: 实际实现 OSTree commit
	// 这是示例代码，实际实现需要调用 ostree 命令行工具
	commitID := fmt.Sprintf("commit_%s", strings.ReplaceAll(ref, "/", "_"))

	return commitID, nil
}

// PullLocal 从 Global OSTree 复制到 Dev OSTree (使用硬链接)
func (m *Manager) PullLocal(username, commitID string, devRef string) error {
	// TODO: 实际实现 OSTree pull-local
	// ostree --repo=$devRepo pull-local $globalRepo $commitID
	// _ = m.GlobalRepo
	// _ = m.buildDevRepoPath(username)

	return nil
}

// Delete 从仓库删除引用
func (m *Manager) Delete(username, refGlobal, refDev string) error {
	// 从 dev 仓库删除
	// ostree --repo=$devRepo refs --delete $refDev

	// 从 global 仓库删除
	// ostree --repo=$globalRepo refs --delete $refGlobal
	// _ = m.GlobalRepo
	// _ = m.buildDevRepoPath(username)

	return nil
}

// Prune 清理孤立对象
func (m *Manager) Prune() error {
	// TODO: 实现孤立对象清理
	// ostree --repo=$globalRepo prune --refs-only --depth=0
	return nil
}

// InitRepo 初始化 OSTree 仓库
func (m *Manager) InitRepo(repoPath string) error {
	if err := exec.Command("ostree", "init", "--repo", repoPath, "--mode=archive-z2").Run(); err != nil {
		return fmt.Errorf("failed to initialize OSTree repo: %w", err)
	}
	return nil
}

// EnsureDevRepo 确保用户 Dev 仓库存在
func (m *Manager) EnsureDevRepo(username string) error {
	devRepo := m.buildDevRepoPath(username)

	// 检查仓库是否存在
	if _, err := exec.Command("test", "-d", devRepo).CombinedOutput(); err != nil {
		// 仓库不存在，初始化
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
func (m *Manager) GetRepoPath(repoType, username string) string {
	if repoType == "global" {
		return m.GlobalRepo
	}
	return m.buildDevRepoPath(username)
}
