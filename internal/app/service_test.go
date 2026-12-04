package app

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/wrj97/linglong-hub/internal/config"
	"github.com/wrj97/linglong-hub/internal/database"
	"github.com/wrj97/linglong-hub/internal/model"
	"github.com/wrj97/linglong-hub/internal/ostree"
)

// newTestManager 初始化测试用的数据库和应用管理器
func newTestManager(t *testing.T) *Manager {
	t.Helper()

	if _, err := os.Stat("/usr/bin/tar"); err != nil {
		t.Skip("未找到 tar 命令，跳过测试")
	}

	root := t.TempDir()
	if err := database.Init(&config.DatabaseConfig{DSN: filepath.Join(root, "test.db")}); err != nil {
		t.Fatalf("初始化数据库失败: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	// 删除版本时会查询用户，先把测试用户写进数据库
	for i, username := range []string{"alice", "alice2"} {
		githubID := "gh-" + username
		user := model.User{
			ID:       int64(i + 1),
			Provider: "github",
			Subject:  githubID,
			GithubID: &githubID,
			Username: username,
			Nickname: username,
		}
		if err := database.DB.Create(&user).Error; err != nil {
			t.Fatalf("创建测试用户失败: %v", err)
		}
	}

	ostreeManager := ostree.NewManager(filepath.Join(root, "repos"), "org.test.hub", nil)
	return NewManager(ostreeManager, nil, filepath.Join(root, "tmp"), 64<<20, []string{".tgz", ".uab"})
}

// buildAppTar 构造一个包含 info.json 的未压缩 tar 包
func buildAppTar(t *testing.T, id, version string) []byte {
	t.Helper()
	return buildAppTarWithPayload(t, id, version, nil)
}

func buildAppTarWithPayload(t *testing.T, id, version string, payload []byte) []byte {
	t.Helper()

	info := map[string]interface{}{
		"schema_version": "1.0",
		"id":             id,
		"name":           id,
		"version":        version,
		"channel":        "main",
		"arch":           []string{"x86_64"},
		"module":         "binary",
		"kind":           "app",
	}
	infoData, err := json.Marshal(info)
	if err != nil {
		t.Fatalf("序列化 info.json 失败: %v", err)
	}

	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)

	entries := map[string][]byte{
		"info.json":         infoData,
		"usr/share/app.txt": []byte("shared application content\n"),
		"usr/share/readme":  []byte("readme\n"),
	}
	if len(payload) > 0 {
		entries["usr/share/payload.bin"] = payload
	}
	for name, content := range entries {
		hdr := &tar.Header{Name: name, Mode: 0644, Size: int64(len(content))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("写入 tar header 失败: %v", err)
		}
		if _, err := tw.Write(content); err != nil {
			t.Fatalf("写入 tar 内容失败: %v", err)
		}
	}

	if err := tw.Close(); err != nil {
		t.Fatalf("关闭 tar 失败: %v", err)
	}
	return buf.Bytes()
}

// buildAppPackage 构造一个包含 info.json 的 tgz 包
func buildAppPackage(t *testing.T, id, version string) []byte {
	t.Helper()

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write(buildAppTar(t, id, version)); err != nil {
		t.Fatalf("写入 gzip 失败: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("关闭 gzip 失败: %v", err)
	}
	return buf.Bytes()
}

// uploadApp 以 multipart 形式调用 Upload
func uploadApp(t *testing.T, m *Manager, userID int64, username string, pkg []byte) (*model.Application, *model.AppVersion, error) {
	t.Helper()
	return uploadFile(t, m, userID, username, "app.tgz", pkg)
}

// uploadFile 以指定文件名构造 multipart 请求并调用 Upload
func uploadFile(t *testing.T, m *Manager, userID int64, username, filename string, pkg []byte) (*model.Application, *model.AppVersion, error) {
	t.Helper()
	return m.Upload(userID, username, makeFileHeaderNamed(t, filename, pkg))
}

func TestUploadCommitsToUserRepoAndDedups(t *testing.T) {
	m := newTestManager(t)
	pkg := buildAppPackage(t, "org.example.app", "1.0.0")

	// 两个用户上传相同内容
	aliceApp, aliceVersion, err := uploadApp(t, m, 1, "alice", pkg)
	if err != nil {
		t.Fatalf("alice 上传失败: %v", err)
	}
	if aliceVersion.CommitID == "" {
		t.Fatal("commit id 不应为空")
	}

	bobApp, bobVersion, err := uploadApp(t, m, 2, "alice2", pkg)
	if err != nil {
		t.Fatalf("bob 上传失败: %v", err)
	}
	if bobVersion.CommitID == "" {
		t.Fatal("commit id 不应为空")
	}
	if aliceApp.ID == bobApp.ID {
		t.Fatal("不同用户的应用记录不应复用")
	}

	// 两个用户仓库中应当存在同名对象
	aliceObjects := objectFiles(t, m.ostreeManager.UserRepoPath("alice"))
	bobObjects := objectFiles(t, m.ostreeManager.UserRepoPath("alice2"))
	sharedBefore := 0
	for name, alicePath := range aliceObjects {
		bobPath, ok := bobObjects[name]
		if !ok {
			continue
		}
		sharedBefore++
		if sameInode(t, alicePath, bobPath) {
			t.Fatalf("去重前对象 %s 不应共享 inode", name)
		}
	}
	if sharedBefore == 0 {
		t.Fatal("相同内容应当产生同名对象")
	}

	// 执行去重
	stats, err := m.ostreeManager.DedupObjects()
	if err != nil {
		t.Fatalf("去重失败: %v", err)
	}
	if stats.Linked == 0 {
		t.Fatal("应当合并重复对象")
	}

	sharedAfter := 0
	for name, alicePath := range aliceObjects {
		bobPath, ok := bobObjects[name]
		if !ok {
			continue
		}
		sharedAfter++
		if !sameInode(t, alicePath, bobPath) {
			t.Fatalf("去重后对象 %s 应当共享 inode", name)
		}
	}
	if sharedAfter != sharedBefore {
		t.Fatalf("去重不应删除对象，期望 %d 个共享对象，实际 %d", sharedBefore, sharedAfter)
	}

	// 同版本重复上传应在 commit 之前被拒绝
	refsBefore, err := m.ostreeManager.ListRefs("alice")
	if err != nil {
		t.Fatalf("列出引用失败: %v", err)
	}
	_, _, err = uploadApp(t, m, 1, "alice", pkg)
	if err == nil {
		t.Fatal("重复上传同版本应当失败")
	}
	if !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("错误信息不符: %v", err)
	}
	refsAfter, err := m.ostreeManager.ListRefs("alice")
	if err != nil {
		t.Fatalf("列出引用失败: %v", err)
	}
	if strings.Join(refsBefore, ",") != strings.Join(refsAfter, ",") {
		t.Fatal("重复上传不应改动仓库引用")
	}

	// 删除版本：ref 消失，数据库记录删除
	if err := m.DeleteVersion(1, aliceApp.ID, aliceVersion.ID); err != nil {
		t.Fatalf("删除版本失败: %v", err)
	}
	refs, err := m.ostreeManager.ListRefs("alice")
	if err != nil {
		t.Fatalf("列出引用失败: %v", err)
	}
	for _, ref := range refs {
		// summary -u 会生成 ostree-metadata 引用，这里只关心应用 ref
		if strings.Contains(ref, "org.example.app") {
			t.Fatalf("删除后不应还有应用引用，实际 %v", refs)
		}
	}
	var count int64
	if err := database.DB.Model(&model.AppVersion{}).Where("id = ?", aliceVersion.ID).Count(&count).Error; err != nil {
		t.Fatalf("查询版本失败: %v", err)
	}
	if count != 0 {
		t.Fatal("版本记录应当被删除")
	}

	// 删除后可以重新上传同一版本（数据库记录是硬删除，唯一索引不会阻塞）
	if _, _, err := uploadApp(t, m, 1, "alice", pkg); err != nil {
		t.Fatalf("删除后重新上传失败: %v", err)
	}
}

func TestMatchUploadType(t *testing.T) {
	m := &Manager{allowedTypes: defaultAllowedTypes}
	cases := map[string]string{
		"app.tgz":    ".tgz",
		"APP.TGZ":    ".tgz",
		"app.uab":    ".uab",
		"APP.UAB":    ".uab",
		"app.tar.xz": "",
		"app.tar.gz": "",
		"app.zip":    "",
		"app":        "",
	}
	for name, want := range cases {
		if got := m.matchUploadType(name); got != want {
			t.Fatalf("matchUploadType(%q) = %q, 期望 %q", name, got, want)
		}
	}
}

func TestAppVersionUniqueIndex(t *testing.T) {
	m := newTestManager(t)

	app := model.Application{UserID: 1, Name: "app", IDStr: "org.example.app", Kind: "app"}
	if err := database.DB.Create(&app).Error; err != nil {
		t.Fatalf("创建应用失败: %v", err)
	}

	version := model.AppVersion{
		AppID:    app.ID,
		Version:  "1.0.0",
		Channel:  "main",
		Arch:     "x86_64",
		Module:   "binary",
		CommitID: "deadbeef",
		Size:     1,
	}
	if err := database.DB.Create(&version).Error; err != nil {
		t.Fatalf("创建版本失败: %v", err)
	}

	// 绕过业务层校验直接插入重复版本，数据库唯一索引应当拦截
	duplicate := version
	duplicate.ID = 0
	if err := database.DB.Create(&duplicate).Error; err == nil {
		t.Fatal("重复版本应当被唯一索引拦截")
	}
	_ = m
}

func TestUploadRejectsDuplicateVersionWithinUser(t *testing.T) {
	m := newTestManager(t)
	pkg := buildAppPackage(t, "org.example.app", "2.0.0")

	if _, _, err := uploadApp(t, m, 1, "alice", pkg); err != nil {
		t.Fatalf("首次上传失败: %v", err)
	}

	_, _, err := uploadApp(t, m, 1, "alice", pkg)
	if err == nil {
		t.Fatal("重复上传同版本应当失败")
	}
	if !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("错误信息不符: %v", err)
	}
}

// makeFileHeader 把包内容包装成 multipart.FileHeader（在测试主 goroutine 中调用）
func makeFileHeader(t *testing.T, pkg []byte) *multipart.FileHeader {
	t.Helper()
	return makeFileHeaderNamed(t, "app.tgz", pkg)
}

// makeFileHeaderNamed 以指定文件名包装成 multipart.FileHeader
func makeFileHeaderNamed(t *testing.T, filename string, pkg []byte) *multipart.FileHeader {
	t.Helper()

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("创建 multipart 失败: %v", err)
	}
	if _, err := part.Write(pkg); err != nil {
		t.Fatalf("写入 multipart 失败: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("关闭 multipart 失败: %v", err)
	}

	reader := multipart.NewReader(bytes.NewReader(buf.Bytes()), writer.Boundary())
	form, err := reader.ReadForm(32 << 20)
	if err != nil {
		t.Fatalf("解析 multipart 失败: %v", err)
	}
	t.Cleanup(func() { _ = form.RemoveAll() })

	files := form.File["file"]
	if len(files) != 1 {
		t.Fatalf("期望 1 个文件，实际 %d", len(files))
	}
	return files[0]
}

// TestConcurrentUploadSameVersion 验证并发上传同一版本时只有一次成功，
// 不产生重复记录，也不会把 ref 改写成失败请求的 commit。
func TestConcurrentUploadSameVersion(t *testing.T) {
	m := newTestManager(t)
	pkg := buildAppPackage(t, "org.example.app", "3.0.0")

	// 在测试主 goroutine 中准备好两个独立的 form，避免在子 goroutine 里调用 t.Fatalf
	headers := []*multipart.FileHeader{
		makeFileHeader(t, pkg),
		makeFileHeader(t, pkg),
	}

	var wg sync.WaitGroup
	errs := make(chan error, len(headers))
	for _, header := range headers {
		wg.Add(1)
		go func(fh *multipart.FileHeader) {
			defer wg.Done()
			_, _, err := m.Upload(1, "alice", fh)
			errs <- err
		}(header)
	}
	wg.Wait()
	close(errs)

	success, duplicate := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			success++
		case strings.Contains(err.Error(), "already exists"):
			duplicate++
		default:
			t.Fatalf("非预期错误: %v", err)
		}
	}
	if success != 1 || duplicate != 1 {
		t.Fatalf("期望 1 成功 1 重复，实际 success=%d duplicate=%d", success, duplicate)
	}

	// 数据库只有一条版本记录
	var count int64
	if err := database.DB.Model(&model.AppVersion{}).Where("version = ?", "3.0.0").Count(&count).Error; err != nil {
		t.Fatalf("查询版本失败: %v", err)
	}
	if count != 1 {
		t.Fatalf("期望 1 条版本记录，实际 %d", count)
	}

	// ref 仍然存在，且与数据库中的 commit 一致
	var version model.AppVersion
	if err := database.DB.Where("version = ?", "3.0.0").First(&version).Error; err != nil {
		t.Fatalf("查询版本失败: %v", err)
	}
	current, err := m.ostreeManager.ResolveRef("alice", "main/org.example.app/3.0.0/x86_64/binary")
	if err != nil {
		t.Fatalf("ref 丢失: %v", err)
	}
	if current != version.CommitID {
		t.Fatalf("ref 指向 %s，数据库记录 %s", current, version.CommitID)
	}
}

// objectFiles 返回仓库 objects 目录下所有对象（相对路径 -> 绝对路径）
func objectFiles(t *testing.T, repoPath string) map[string]string {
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

func sameInode(t *testing.T, a, b string) bool {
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
