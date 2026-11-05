package ostree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeObject 在用户仓库中写入一个对象文件，返回其路径
func writeObject(t *testing.T, reposBase, username, name string, content []byte) string {
	t.Helper()

	dir := filepath.Join(reposBase, username, "objects", name[:2])
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("创建对象目录失败: %v", err)
	}

	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatalf("写入对象失败: %v", err)
	}
	return path
}

func sameFile(t *testing.T, a, b string) bool {
	t.Helper()

	infoA, err := os.Stat(a)
	if err != nil {
		t.Fatalf("stat %s 失败: %v", a, err)
	}
	infoB, err := os.Stat(b)
	if err != nil {
		t.Fatalf("stat %s 失败: %v", b, err)
	}
	return os.SameFile(infoA, infoB)
}

func TestDedupObjectsMergesDuplicateObjects(t *testing.T) {
	reposBase := t.TempDir()
	manager := NewManager(reposBase, "org.test.hub", nil)

	// 两个用户仓库里出现同名（同哈希）对象，模拟内容相同的应用
	name := strings.Repeat("a", 64) + ".filez"
	aliceObj := writeObject(t, reposBase, "alice", name, []byte("same-content"))
	bobObj := writeObject(t, reposBase, "bob", name, []byte("same-content"))

	if sameFile(t, aliceObj, bobObj) {
		t.Fatal("去重前两个对象不应共享 inode")
	}

	stats, err := manager.DedupObjects()
	if err != nil {
		t.Fatalf("去重失败: %v", err)
	}
	if stats.Linked != 1 {
		t.Fatalf("期望合并 1 个对象，实际 %d", stats.Linked)
	}
	if !sameFile(t, aliceObj, bobObj) {
		t.Fatal("去重后两个对象应共享同一个 inode")
	}

	// 内容不能丢
	data, err := os.ReadFile(bobObj)
	if err != nil {
		t.Fatalf("读取对象失败: %v", err)
	}
	if string(data) != "same-content" {
		t.Fatalf("对象内容被破坏: %q", data)
	}

	// 再跑一次应当幂等
	stats, err = manager.DedupObjects()
	if err != nil {
		t.Fatalf("第二次去重失败: %v", err)
	}
	if stats.Linked != 0 {
		t.Fatalf("第二次扫描不应再有合并，实际 %d", stats.Linked)
	}
}

func TestDedupObjectsKeepsDifferentObjects(t *testing.T) {
	reposBase := t.TempDir()
	manager := NewManager(reposBase, "org.test.hub", nil)

	aliceName := strings.Repeat("a", 64) + ".filez"
	bobName := strings.Repeat("b", 64) + ".filez"
	aliceObj := writeObject(t, reposBase, "alice", aliceName, []byte("alice"))
	bobObj := writeObject(t, reposBase, "bob", bobName, []byte("bob"))

	stats, err := manager.DedupObjects()
	if err != nil {
		t.Fatalf("去重失败: %v", err)
	}
	if stats.Linked != 0 {
		t.Fatalf("不同对象不应合并，实际合并 %d", stats.Linked)
	}
	if sameFile(t, aliceObj, bobObj) {
		t.Fatal("不同内容的对象不应共享 inode")
	}
}

func TestDedupObjectsIgnoresCorruptedObjects(t *testing.T) {
	reposBase := t.TempDir()
	manager := NewManager(reposBase, "org.test.hub", nil)

	// 同名但大小不同：说明对象损坏，不能硬链接
	name := strings.Repeat("c", 64) + ".filez"
	aliceObj := writeObject(t, reposBase, "alice", name, []byte("short"))
	bobObj := writeObject(t, reposBase, "bob", name, []byte("much-longer-content"))

	stats, err := manager.DedupObjects()
	if err != nil {
		t.Fatalf("去重失败: %v", err)
	}
	if stats.Linked != 0 {
		t.Fatalf("大小不同的对象不应合并，实际合并 %d", stats.Linked)
	}
	if stats.Errors == 0 {
		t.Fatal("应记录大小不一致的错误")
	}
	if sameFile(t, aliceObj, bobObj) {
		t.Fatal("损坏对象不应共享 inode")
	}
}

func TestDedupObjectsCleansStaleTempFiles(t *testing.T) {
	reposBase := t.TempDir()
	manager := NewManager(reposBase, "org.test.hub", nil)

	name := strings.Repeat("d", 64) + ".filez"
	obj := writeObject(t, reposBase, "alice", name, []byte("data"))

	// 去重扫描至少需要两个用户仓库才会执行
	writeObject(t, reposBase, "bob", strings.Repeat("f", 64)+".filez", []byte("other"))

	// 模拟上次扫描中断后残留的临时链接
	stale := filepath.Join(filepath.Dir(obj), dedupTmpPrefix+"99999")
	if err := os.WriteFile(stale, []byte("stale"), 0644); err != nil {
		t.Fatalf("创建残留文件失败: %v", err)
	}

	if _, err := manager.DedupObjects(); err != nil {
		t.Fatalf("去重失败: %v", err)
	}

	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("残留临时文件应被清理，stat 返回: %v", err)
	}
}

func TestListUserReposSkipsInvalidDirs(t *testing.T) {
	reposBase := t.TempDir()
	manager := NewManager(reposBase, "org.test.hub", nil)

	writeObject(t, reposBase, "alice", strings.Repeat("e", 64)+".filez", []byte("data"))
	if err := os.MkdirAll(filepath.Join(reposBase, "not-a-repo"), 0755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(reposBase, "file.txt"), []byte("x"), 0644); err != nil {
		t.Fatalf("创建文件失败: %v", err)
	}

	users, err := manager.ListUserRepos()
	if err != nil {
		t.Fatalf("列出用户仓库失败: %v", err)
	}
	if len(users) != 1 || users[0] != "alice" {
		t.Fatalf("期望只返回 alice，实际 %v", users)
	}
}
