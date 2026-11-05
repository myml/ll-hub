package ostree

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestDedupWithRealOSTree 用真实的 ostree 命令验证：
// 两个用户仓库提交相同内容后，去重扫描能把同名对象合并为硬链接，
// 且合并后两个仓库仍然可以正常读取。
func TestDedupWithRealOSTree(t *testing.T) {
	if _, err := exec.LookPath("ostree"); err != nil {
		t.Skip("未安装 ostree，跳过集成测试")
	}

	root := t.TempDir()
	manager := NewManager(filepath.Join(root, "repos"), "org.test.hub", nil)

	// 两个用户上传内容完全相同的应用
	aliceSrc := writeTree(t, root, "alice-src")
	bobSrc := writeTree(t, root, "bob-src")

	aliceCommit, err := manager.CommitDir(aliceSrc, "alice", "main", "org.example.app", "1.0.0", "x86_64", "binary")
	if err != nil {
		t.Fatalf("alice 提交失败: %v", err)
	}
	bobCommit, err := manager.CommitDir(bobSrc, "bob", "main", "org.example.app", "1.0.0", "x86_64", "binary")
	if err != nil {
		t.Fatalf("bob 提交失败: %v", err)
	}

	// 提交后必须生成 summary，客户端要能通过 summary 解析到 ref
	if _, err := os.Stat(filepath.Join(manager.UserRepoPath("alice"), "summary")); err != nil {
		t.Fatalf("commit 后应生成 summary: %v", err)
	}

	// commit 元数据里带时间戳，两个 commit id 通常不同，但内容对象应当一致
	if aliceCommit == "" || bobCommit == "" {
		t.Fatal("commit id 不应为空")
	}

	stats, err := manager.DedupObjects()
	if err != nil {
		t.Fatalf("去重失败: %v", err)
	}
	if stats.Linked == 0 {
		t.Fatal("相同内容的对象应当被合并")
	}

	// 两个仓库中同名对象必须共享 inode
	aliceObjects := listObjectFiles(t, manager.UserRepoPath("alice"))
	bobObjects := listObjectFiles(t, manager.UserRepoPath("bob"))
	shared := 0
	for name, alicePath := range aliceObjects {
		bobPath, ok := bobObjects[name]
		if !ok {
			continue
		}
		shared++
		if !sameFile(t, alicePath, bobPath) {
			t.Fatalf("对象 %s 去重后未共享 inode", name)
		}
	}
	if shared == 0 {
		t.Fatal("两个仓库没有可比较的同名对象")
	}

	// 去重后仓库仍然可读，checkout 内容正确
	for _, user := range []string{"alice", "bob"} {
		if err := exec.Command("ostree", "fsck", "--repo="+manager.UserRepoPath(user)).Run(); err != nil {
			t.Fatalf("%s 仓库 fsck 失败: %v", user, err)
		}
		checkout := filepath.Join(root, "checkout-"+user)
		if out, err := exec.Command("ostree", "--repo="+manager.UserRepoPath(user),
			"checkout", "main/org.example.app/1.0.0/x86_64/binary", checkout).CombinedOutput(); err != nil {
			t.Fatalf("%s checkout 失败: %v, 输出: %s", user, err, out)
		}
		data, err := os.ReadFile(filepath.Join(checkout, "usr", "share", "hello.txt"))
		if err != nil {
			t.Fatalf("读取 %s checkout 内容失败: %v", user, err)
		}
		if string(data) != "hello linglong\n" {
			t.Fatalf("%s checkout 内容不正确: %q", user, data)
		}
	}
}

// writeTree 创建一个用于提交的目录树
func writeTree(t *testing.T, root, name string) string {
	t.Helper()

	dir := filepath.Join(root, name, "usr", "share")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("hello linglong\n"), 0644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	return filepath.Join(root, name)
}

// listObjectFiles 返回 objects 目录下所有对象（相对路径 -> 绝对路径）
func listObjectFiles(t *testing.T, repoPath string) map[string]string {
	t.Helper()

	objects := map[string]string{}
	objectsDir := filepath.Join(repoPath, "objects")
	err := filepath.Walk(objectsDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(objectsDir, path)
		if err != nil {
			return err
		}
		objects[rel] = path
		return nil
	})
	if err != nil {
		t.Fatalf("遍历 objects 失败: %v", err)
	}
	return objects
}
