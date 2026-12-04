package app

import (
	"archive/tar"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/myml/linglong-tools/v2/pkg/uab"
	"github.com/wrj97/linglong-hub/internal/database"
	"github.com/wrj97/linglong-hub/internal/model"
)

type uabTestLayer struct {
	id       string
	module   string
	kind     string
	fileName string
	content  string
	prepare  func(layerDir string) error
}

// buildUABPackage 构造一个只包含单个应用层的最小 .uab 文件。
func buildUABPackage(t *testing.T, id, version string) []byte {
	t.Helper()
	return buildUABPackageWithLayers(t, version, []uabTestLayer{
		{id: id, module: "binary", kind: "app", fileName: "uab.txt", content: "uab application content\n"},
	})
}

// buildUABPackageWithLayers 构造包含 layers/<id>/<module> 的 erofs bundle，
// 每个 layer 对应元信息里的一条记录，用来覆盖 runtime/app、多应用层等情况。
func buildUABPackageWithLayers(t *testing.T, version string, layers []uabTestLayer, sign ...[]byte) []byte {
	t.Helper()

	for _, tool := range []string{"mkfs.erofs", "fsck.erofs"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("未找到 %s，跳过 UAB 测试", tool)
		}
	}

	root := t.TempDir()
	bundleRoot := filepath.Join(root, "bundle")
	metaLayers := make([]map[string]interface{}, 0, len(layers))
	for _, layer := range layers {
		fileName := layer.fileName
		if fileName == "" {
			fileName = "uab.txt"
		}
		layerDir := filepath.Join(bundleRoot, "layers", layer.id, layer.module)
		if err := os.MkdirAll(filepath.Join(layerDir, "usr", "share"), 0755); err != nil {
			t.Fatalf("创建应用层目录失败: %v", err)
		}
		if err := os.WriteFile(filepath.Join(layerDir, "usr", "share", fileName), []byte(layer.content), 0644); err != nil {
			t.Fatalf("写入应用层文件失败: %v", err)
		}
		if layer.prepare != nil {
			if err := layer.prepare(layerDir); err != nil {
				t.Fatalf("准备应用层失败: %v", err)
			}
		}
		info := map[string]interface{}{
			"id":          layer.id,
			"name":        "UAB Test App",
			"version":     version,
			"channel":     "main",
			"arch":        []string{"x86_64"},
			"module":      layer.module,
			"kind":        layer.kind,
			"description": "uab test",
		}
		infoData, err := json.Marshal(info)
		if err != nil {
			t.Fatalf("序列化层 info.json 失败: %v", err)
		}
		if err := os.WriteFile(filepath.Join(layerDir, "info.json"), infoData, 0644); err != nil {
			t.Fatalf("写入层 info.json 失败: %v", err)
		}
		metaLayers = append(metaLayers, map[string]interface{}{
			"info":     info,
			"minified": false,
		})
	}

	bundlePath := filepath.Join(root, "bundle.ef")
	if output, err := exec.Command("mkfs.erofs", "-zlz4hc,9", "-b4096", bundlePath, bundleRoot).CombinedOutput(); err != nil {
		t.Fatalf("制作 erofs 镜像失败: %v, 输出: %s", err, output)
	}
	bundleData, err := os.ReadFile(bundlePath)
	if err != nil {
		t.Fatalf("读取 erofs 镜像失败: %v", err)
	}

	meta := map[string]interface{}{
		"layers":   metaLayers,
		"sections": map[string]string{"bundle": "linglong.bundle"},
		"version":  "1",
	}
	metaData, err := json.Marshal(meta)
	if err != nil {
		t.Fatalf("序列化 uab 元信息失败: %v", err)
	}

	return buildUABELF(t, metaData, bundleData, sign...)
}

// buildUABELF 生成包含 linglong.meta / linglong.bundle / .shstrtab 段的 ELF 文件，
// 传入 sign 时额外加入 linglong.bundle.sign 段
func buildUABELF(t *testing.T, meta, bundle []byte, sign ...[]byte) []byte {
	t.Helper()

	const (
		ehdrSize  = 64
		shdrSize  = 64
		bundleOff = 4096 // bundle 段按页对齐，fsck.erofs --offset 才能定位镜像
	)

	type section struct {
		name string
		data []byte
		typ  uint32
	}
	sections := []section{
		{name: "linglong.bundle", data: bundle, typ: 1},
		{name: "linglong.meta", data: meta, typ: 1},
	}
	if len(sign) > 0 && len(sign[0]) > 0 {
		sections = append(sections, section{name: "linglong.bundle.sign", data: sign[0], typ: 1})
	}
	sections = append(sections, section{name: ".shstrtab", typ: 3})

	// 字符串表开头保留 NUL，保证 sh_name=0 是空串（与真实 ELF 一致）
	shstrtab := []byte{0}
	nameOffsets := make(map[string]uint32, len(sections))
	for _, sec := range sections {
		nameOffsets[sec.name] = uint32(len(shstrtab))
		shstrtab = append(shstrtab, []byte(sec.name+"\x00")...)
	}
	sections[len(sections)-1].data = shstrtab

	offsets := make([]int64, len(sections))
	off := int64(bundleOff)
	for i := range sections {
		offsets[i] = off
		off += int64(len(sections[i].data))
	}
	shOff := off
	if rem := shOff % 8; rem != 0 {
		shOff += 8 - rem
	}
	shnum := len(sections) + 1 // 加上 SHT_NULL
	shstrtabIdx := len(sections)

	var buf bytes.Buffer
	buf.Grow(int(shOff) + shnum*shdrSize)

	header := make([]byte, ehdrSize)
	copy(header[0:4], "\x7fELF")
	header[4] = 2                                  // ELFCLASS64
	header[5] = 1                                  // ELFDATA2LSB
	header[6] = 1                                  // EV_CURRENT
	binary.LittleEndian.PutUint16(header[16:], 1)  // ET_REL
	binary.LittleEndian.PutUint16(header[18:], 62) // EM_X86_64
	binary.LittleEndian.PutUint32(header[20:], 1)  // EV_CURRENT
	binary.LittleEndian.PutUint64(header[40:], uint64(shOff))
	binary.LittleEndian.PutUint16(header[52:], ehdrSize)
	binary.LittleEndian.PutUint16(header[58:], shdrSize)
	binary.LittleEndian.PutUint16(header[60:], uint16(shnum))
	binary.LittleEndian.PutUint16(header[62:], uint16(shstrtabIdx))
	buf.Write(header)
	for i := range sections {
		for buf.Len() < int(offsets[i]) {
			buf.WriteByte(0)
		}
		buf.Write(sections[i].data)
	}
	for buf.Len() < int(shOff) {
		buf.WriteByte(0)
	}

	shdr := func(nameOff, typ uint32, off int64, size int) []byte {
		entry := make([]byte, shdrSize)
		binary.LittleEndian.PutUint32(entry[0:], nameOff)
		binary.LittleEndian.PutUint32(entry[4:], typ)
		binary.LittleEndian.PutUint64(entry[24:], uint64(off))
		binary.LittleEndian.PutUint64(entry[32:], uint64(size))
		binary.LittleEndian.PutUint64(entry[48:], 1)
		return entry
	}

	buf.Write(make([]byte, shdrSize)) // SHT_NULL
	for i, sec := range sections {
		buf.Write(shdr(nameOffsets[sec.name], sec.typ, offsets[i], len(sec.data)))
	}

	return buf.Bytes()
}

func TestExtractUABErofs19PathWorkaround(t *testing.T) {
	pkg := buildUABPackage(t, "org.example.uab", "1.0.0")
	root := t.TempDir()
	archivePath := filepath.Join(root, "input.uab")
	if err := os.WriteFile(archivePath, pkg, 0644); err != nil {
		t.Fatalf("写入 UAB 失败: %v", err)
	}

	// 模拟 erofs-utils 1.9：没有 --path=/ 时会把 packed inode 当成根文件，
	// 先创建 bundle 文件后报 "path is not a directory"；有 --path=/ 时正常解压。
	binDir := filepath.Join(root, "bin")
	if err := os.MkdirAll(binDir, 0755); err != nil {
		t.Fatalf("创建 fake bin 失败: %v", err)
	}
	script := `#!/bin/sh
case "$1" in
  --help) echo "--path=X --offset=# --extract[=X]"; exit 0 ;;
esac
out=""
path=""
for arg in "$@"; do
  case "$arg" in
    --path=/*) path=1 ;;
    --extract=*) out="${arg#--extract=}" ;;
  esac
done
if [ -z "$path" ]; then
  echo "path is not a directory: $out" >&2
  exit 1
fi
mkdir -p "$out/layers/org.example.uab/binary"
`
	if err := os.WriteFile(filepath.Join(binDir, "fsck.erofs"), []byte(script), 0755); err != nil {
		t.Fatalf("写入 fake fsck.erofs 失败: %v", err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	file, err := uab.Open(archivePath)
	if err != nil {
		t.Fatalf("打开 UAB 失败: %v", err)
	}
	defer file.Close()

	bundleDir := filepath.Join(root, "bundle")
	if err := os.MkdirAll(bundleDir, 0755); err != nil {
		t.Fatalf("创建 bundle 目录失败: %v", err)
	}
	if err := extractUABBundle(file, archivePath, bundleDir); err != nil {
		t.Fatalf("兼容解压失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(bundleDir, "layers", "org.example.uab", "binary")); err != nil {
		t.Fatalf("未通过 --path=/ 解压: %v", err)
	}
}

func TestUploadUAB(t *testing.T) {
	m := newTestManager(t)
	pkg := buildUABPackage(t, "org.example.uab", "1.0.0")

	app, version, err := uploadFile(t, m, 1, "alice", "app.uab", pkg)
	if err != nil {
		t.Fatalf("上传 UAB 失败: %v", err)
	}
	if app.IDStr != "org.example.uab" {
		t.Fatalf("应用 ID 不符: %s", app.IDStr)
	}
	if version.CommitID == "" {
		t.Fatal("commit id 不应为空")
	}
	if version.Module != "binary" || version.Arch != "x86_64" || version.Channel != "main" {
		t.Fatalf("版本信息不符: %+v", version)
	}
	if version.Size <= 0 {
		t.Fatalf("版本大小应当大于 0，实际 %d", version.Size)
	}

	ref := "main/org.example.uab/1.0.0/x86_64/binary"
	current, err := m.ostreeManager.ResolveRef("alice", ref)
	if err != nil {
		t.Fatalf("解析 ref 失败: %v", err)
	}
	if current != version.CommitID {
		t.Fatalf("ref 指向 %s，数据库记录 %s", current, version.CommitID)
	}

	// 提交的应当是应用层内容本身，而不是 UAB 里的 layers/ 目录
	cmd := exec.Command("ostree", "ls", "-R", ref)
	cmd.Dir = m.ostreeManager.UserRepoPath("alice")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("列出提交内容失败: %v, 输出: %s", err, output)
	}
	tree := string(output)
	if !strings.Contains(tree, "uab.txt") {
		t.Fatalf("提交内容缺少应用文件: %s", tree)
	}
	if strings.Contains(tree, "/layers") {
		t.Fatalf("提交内容不应包含 layers 目录: %s", tree)
	}

	// 同版本重复上传应当被拒绝
	if _, _, err := uploadFile(t, m, 1, "alice", "app.uab", pkg); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("重复上传同版本应当失败，实际: %v", err)
	}
}

func TestUploadUABCommitsSignData(t *testing.T) {
	m := newTestManager(t)
	const signContent = "elf signature bytes"
	pkg := buildUABPackageWithLayers(t, "1.0.0", []uabTestLayer{
		{
			id: "org.example.signed", module: "binary", kind: "app",
			fileName: "app.txt", content: "app layer",
			prepare: func(layerDir string) error {
				// 模拟真实 layer：entries/share/deepin-elf-verify 指向 files 下的真实目录
				if err := os.MkdirAll(filepath.Join(layerDir, "entries", "share"), 0755); err != nil {
					return err
				}
				filesDir := filepath.Join(layerDir, "files", "share", "deepin-elf-verify")
				if err := os.MkdirAll(filesDir, 0755); err != nil {
					return err
				}
				if err := os.WriteFile(filepath.Join(filesDir, ".keep"), []byte("keep"), 0644); err != nil {
					return err
				}
				return os.Symlink("../../files/share/deepin-elf-verify", filepath.Join(layerDir, "entries", "share", "deepin-elf-verify"))
			},
		},
	}, buildSignTar(t, map[string]string{"00/deadbeef": signContent}))

	app, version, err := uploadFile(t, m, 1, "alice", "signed.uab", pkg)
	if err != nil {
		t.Fatalf("上传带签名的 UAB 失败: %v", err)
	}
	if app.IDStr != "org.example.signed" {
		t.Fatalf("应用 ID 不符: %s", app.IDStr)
	}

	ref := "main/org.example.signed/1.0.0/x86_64/binary"
	if current, err := m.ostreeManager.ResolveRef("alice", ref); err != nil || current != version.CommitID {
		t.Fatalf("ref 不符: current=%s err=%v", current, err)
	}

	tree := listRefTree(t, m, "alice", ref)
	signPath := "/files/share/deepin-elf-verify/.elfsign/00/deadbeef"
	if !strings.Contains(tree, strings.TrimPrefix(signPath, "/")) {
		t.Fatalf("提交内容缺少签名文件: %s", tree)
	}
	if got := catRefFile(t, m, "alice", ref, signPath); string(got) != signContent {
		t.Fatalf("签名内容不符: %q", string(got))
	}
}

func buildSignTar(t *testing.T, files map[string]string) []byte {
	t.Helper()

	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	// GNU tar 等工具会带一个 "./" 根目录 entry
	if err := tw.WriteHeader(&tar.Header{Name: "./", Typeflag: tar.TypeDir, Mode: 0755}); err != nil {
		t.Fatalf("写入签名 tar 根目录失败: %v", err)
	}
	for name, content := range files {
		hdr := &tar.Header{
			Name:     "./" + name,
			Mode:     0644,
			Size:     int64(len(content)),
			Typeflag: tar.TypeReg,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("写入签名 tar header 失败: %v", err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatalf("写入签名 tar 内容失败: %v", err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("关闭签名 tar 失败: %v", err)
	}
	return buf.Bytes()
}

func catRefFile(t *testing.T, m *Manager, username, ref, path string) []byte {
	t.Helper()
	cmd := exec.Command("ostree", "cat", ref, path)
	cmd.Dir = m.ostreeManager.UserRepoPath(username)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("读取 %s 失败: %v, 输出: %s", path, err, output)
	}
	return output
}

func TestUploadUABRuntimeOnlyWithSign(t *testing.T) {
	m := newTestManager(t)
	const signContent = "runtime signature"
	pkg := buildUABPackageWithLayers(t, "1.0.0", []uabTestLayer{
		{id: "org.deepin.runtime", module: "binary", kind: "runtime", fileName: "runtime.txt", content: "runtime layer"},
	}, buildSignTar(t, map[string]string{"00/deadbeef": signContent}))

	app, version, err := uploadFile(t, m, 1, "alice", "runtime-signed.uab", pkg)
	if err != nil {
		t.Fatalf("上传带签名的 runtime UAB 失败: %v", err)
	}
	if app.IDStr != "org.deepin.runtime" {
		t.Fatalf("应用 ID 不符: %s", app.IDStr)
	}

	ref := "main/org.deepin.runtime/1.0.0/x86_64/binary"
	if current, err := m.ostreeManager.ResolveRef("alice", ref); err != nil || current != version.CommitID {
		t.Fatalf("ref 不符: current=%s err=%v", current, err)
	}
	if got := catRefFile(t, m, "alice", ref, "/entries/share/deepin-elf-verify/.elfsign/00/deadbeef"); string(got) != signContent {
		t.Fatalf("签名内容不符: %q", string(got))
	}
}

func TestUploadUABRejectsMultipleLayerDirs(t *testing.T) {
	m := newTestManager(t)
	pkg := buildUABPackageWithLayers(t, "1.0.0", []uabTestLayer{
		{id: "org.deepin.runtime", module: "binary", kind: "runtime", fileName: "runtime.txt", content: "runtime layer"},
		{id: "org.example.multi", module: "binary", kind: "app", fileName: "app.txt", content: "app layer"},
	})

	_, _, err := uploadFile(t, m, 1, "alice", "multi.uab", pkg)
	if err == nil || !strings.Contains(err.Error(), "layers must contain exactly one directory") {
		t.Fatalf("layers 下多个目录时应当失败，实际: %v", err)
	}
	if count := applicationCount(t, 1); count != 0 {
		t.Fatalf("被拒绝的上传不应写入数据库，实际 %d 条", count)
	}
}

func TestUploadUABRuntimeOnlyLayer(t *testing.T) {
	m := newTestManager(t)
	pkg := buildUABPackageWithLayers(t, "1.0.0", []uabTestLayer{
		{id: "org.deepin.runtime", module: "binary", kind: "runtime", fileName: "runtime.txt", content: "runtime layer"},
	})

	app, version, err := uploadFile(t, m, 1, "alice", "runtime-only.uab", pkg)
	if err != nil {
		t.Fatalf("上传 runtime-only UAB 失败: %v", err)
	}
	if app.IDStr != "org.deepin.runtime" || app.Kind != "runtime" {
		t.Fatalf("应提交 runtime 层，实际 id=%s kind=%s", app.IDStr, app.Kind)
	}

	ref := "main/org.deepin.runtime/1.0.0/x86_64/binary"
	if current, err := m.ostreeManager.ResolveRef("alice", ref); err != nil || current != version.CommitID {
		t.Fatalf("ref 不符: current=%s err=%v", current, err)
	}
	if tree := listRefTree(t, m, "alice", ref); !strings.Contains(tree, "runtime.txt") {
		t.Fatalf("提交内容缺少 runtime 层文件: %s", tree)
	}
}

func TestUploadUABRejectsMultipleAppLayers(t *testing.T) {
	m := newTestManager(t)
	pkg := buildUABPackageWithLayers(t, "1.0.0", []uabTestLayer{
		{id: "org.example.multi", module: "binary", kind: "app", fileName: "app.txt", content: "app layer"},
		{id: "org.example.multi", module: "develop", kind: "app", fileName: "dev.txt", content: "develop layer"},
	})

	_, _, err := uploadFile(t, m, 1, "alice", "multi-app.uab", pkg)
	if err == nil || !strings.Contains(err.Error(), "must contain exactly one directory") {
		t.Fatalf("同一层下多个 module 时应当失败，实际: %v", err)
	}
	if count := applicationCount(t, 1); count != 0 {
		t.Fatalf("被拒绝的上传不应写入数据库，实际 %d 条", count)
	}
}

func applicationCount(t *testing.T, userID int64) int64 {
	t.Helper()
	var count int64
	if err := database.DB.Model(&model.Application{}).Where("user_id = ?", userID).Count(&count).Error; err != nil {
		t.Fatalf("查询应用数量失败: %v", err)
	}
	return count
}

func listRefTree(t *testing.T, m *Manager, username, ref string) string {
	t.Helper()
	cmd := exec.Command("ostree", "ls", "-R", ref)
	cmd.Dir = m.ostreeManager.UserRepoPath(username)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("列出提交内容失败: %v, 输出: %s", err, output)
	}
	return string(output)
}

func TestUploadRejectsUnsupportedType(t *testing.T) {
	m := newTestManager(t)

	for _, name := range []string{"app.zip", "app.tar.xz", "app.tar.gz"} {
		t.Run(name, func(t *testing.T) {
			_, _, err := uploadFile(t, m, 1, "alice", name, []byte("not an app"))
			if err == nil {
				t.Fatal("不支持的文件类型应当被拒绝")
			}
			if !strings.Contains(err.Error(), "invalid file type") {
				t.Fatalf("错误信息不符: %v", err)
			}
		})
	}
}

func TestAppInfoNormalizeFromOldAppid(t *testing.T) {
	info := &AppInfo{
		Appid:   "org.example.old",
		Arch:    []string{"x86_64"},
		Name:    "old app",
		Version: "1.0.0",
	}
	info.normalize()

	if info.ID != "org.example.old" {
		t.Fatalf("应当回退到 appid，实际 %q", info.ID)
	}
	if info.Channel != "stable" {
		t.Fatalf("默认通道应为 stable，实际 %q", info.Channel)
	}
	if err := info.validate(); err != nil {
		t.Fatalf("校验失败: %v", err)
	}
}
