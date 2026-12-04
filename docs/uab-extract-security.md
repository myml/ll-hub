# UAB 解压路径安全加固建议

本文分析 `linglong-tools` 解压 UAB 时可能出现的路径穿越、符号链接跟随和资源耗尽问题，并给出 upstream 可采用的修复方案与测试用例。

> 背景：这些检查来自 linglong-hub 上传接口的加固实践。hub 目前按“用 linglong-tools 解压 bundle，检查 `layers/` 下只有一条 `<id>/<module>` 路径，再把签名解压到该层”的方式简化；本文档把之前做过的防护单独整理出来，供 `linglong-tools` 参考。

## 1. 威胁模型

UAB 是外部输入，攻击者可以完全控制：

- ELF 段：`linglong.meta`、`linglong.bundle`、`linglong.bundle.sign`；
- `linglong.meta` 中的 `id`、`module`、`kind`、`layers` 等字段；
- erofs bundle 中的目录、普通文件、符号链接；
- 签名 tar 中的 entry 名、类型、大小和内容。

解压通常发生在两种场景：

1. **本地 CLI**：用户执行 `linglong-tools push` 或 `ll-builder` 相关命令，解压自己下载/收到的 UAB；
2. **服务端**：上传接口解压不可信 UAB，服务进程可能以 root 或普通用户运行。

如果解压路径没有限制，攻击者可以让文件写到临时目录之外，覆盖配置文件、SSH 公钥、服务端脚本等。服务端场景风险最高；CLI 场景也可能在用户打开恶意 UAB 时造成本地文件覆盖。

## 2. 相关代码（v2.3.2）

### 2.1 `UAB.Extract`

```go
func (u *UAB) Extract(outputDir string) error {
    // 1. 解压 erofs bundle 到 outputDir
    fsck.Extract(u.path, outputDir, int64(bundle.Offset), int64(bundle.Size))

    // 2. 如果存在签名，解压到应用层
    if u.HasSign() {
        appLayerPath, _ := u.AppLayerPath()
        appLayerPath = filepath.Join(outputDir, appLayerPath)
        signPath := filepath.Join(appLayerPath, "entries/share/deepin-elf-verify/.elfsign")
        os.MkdirAll(signPath, 0755)
        u.ExtractSign(signPath)
    }
}
```

### 2.2 `UAB.ExtractSign`

```go
func (u *UAB) ExtractSign(outputDir string) error {
    tarReader := tar.NewReader(bundleSign.Open())
    for {
        header, _ := tarReader.Next()
        out := filepath.Join(outputDir, header.Name)
        switch header.Typeflag {
        case tar.TypeReg:
            os.MkdirAll(filepath.Dir(out), 0755)
            outFile, _ := os.Create(out)
            defer outFile.Close()
            io.Copy(outFile, tarReader)
        }
    }
}
```

### 2.3 `UAB.AppLayerPath`

```go
func (u *UAB) AppLayerPath() (string, error) {
    info, err := u.AppInfo()
    if err != nil {
        return "", err
    }
    return filepath.Join("layers", info.ID, info.Module), nil
}
```

## 3. 风险点

### 3.1 签名 tar 的 `..` 路径穿越（CWE-22）

`filepath.Join(outputDir, header.Name)` 会做 `Clean`：

```go
filepath.Join("/tmp/out", "../../home/user/.ssh/authorized_keys")
// => "/home/user/.ssh/authorized_keys"
```

攻击者在 `linglong.bundle.sign` 里放一个 entry：

```text
../../../../home/user/.ssh/authorized_keys
```

`ExtractSign` 会直接 `os.Create` 这个路径。如果服务以 root 运行，可以覆盖任意文件；普通用户也可以覆盖自己有写权限的文件。

绝对路径也建议拒绝。虽然 Go 的 `filepath.Join` 对多数 Unix 绝对路径会保留 base（例如 `Join("/tmp/out", "/etc/passwd")` 得到 `/tmp/out/etc/passwd`），但 Windows 盘符、UNC 路径和跨平台行为不同，统一用 `filepath.IsLocal` 拒绝更安全。

### 3.2 符号链接跟随（CWE-59）

真实 layer 中存在合法链接：

```text
entries/share/deepin-elf-verify -> ../../files/share/deepin-elf-verify
```

`Extract` 先解压 erofs，erofs 中可以包含任意符号链接。随后：

```go
signPath := filepath.Join(appLayerPath, "entries/share/deepin-elf-verify/.elfsign")
os.MkdirAll(signPath, 0755)
```

`MkdirAll` 会跟随中间组件上的符号链接。如果恶意 bundle 把 `entries/share/deepin-elf-verify` 指向 `/tmp/evil`，就会创建 `/tmp/evil/.elfsign`，后续签名文件也写到那里。

类似地，如果 bundle 中已经有：

```text
entries/share/deepin-elf-verify/.elfsign -> /etc
```

`os.Create(filepath.Join(signPath, "00/xxx"))` 会写到 `/etc/00/xxx`。

注意：不能简单“拒绝所有符号链接”，因为 `entries -> files` 是合法结构；正确做法是解析链接后确认最终路径仍在应用层根目录内。

### 3.3 元信息路径穿越

`AppLayerPath` 直接用元信息拼接路径：

```go
filepath.Join("layers", info.ID, info.Module)
```

攻击者可以构造：

```json
{
  "id": "../../../../tmp/evil",
  "module": "binary"
}
```

得到 `../tmp/evil/binary`，再和 `outputDir` 拼接后就跑到临时目录外。`module` 也可以使用 `..`。

另外：

- `id` 为空时，`AppLayerPath` 得到 `layers/<module>`，签名会放到错误位置，可能最终没有被提交，造成“签名丢失”；
- `module` 为空时，路径缺少一层，可能落到 `layers/<id>`；
- `id`/`module` 中包含 `/`、`\` 时也可能改变层级。

### 3.4 `linglong.meta` 大小导致内存耗尽

`uab.Open` 里有：

```go
buf := make([]byte, metaInfo.Size)
```

`metaInfo.Size` 来自 ELF section header，攻击者可以在很小的文件里声明一个巨大的 section size。`make` 可能直接 panic 或触发 OOM。

建议在 `uab.Open` 内限制 `linglong.meta` 的最大大小（例如 16 MiB），并检查 section 是否落在文件范围内。

### 3.5 签名/ bundle 的大小与 entry 数量

- `ExtractSign` 对签名 tar 的 entry 数量、单文件大小、总解压大小都没有限制；
- `Extract` 对 erofs bundle 的解压大小没有限制；
- 攻击者可以构造解压炸弹，耗尽磁盘或 inode。

服务端应额外设置总大小/entry 数量/超时限制；upstream 也可以在 API 层提供可选限制。

### 3.6 文件描述符泄漏

`ExtractSign` 在循环里 `defer outFile.Close()`：

```go
for {
    outFile, _ := os.Create(out)
    defer outFile.Close()
}
```

`defer` 要等函数返回才执行。签名 tar 里如果有大量文件，会累积大量 fd，可能触发 `EMFILE`。应在每次循环内显式 `Close`。

### 3.7 多 app layer 的选择不明确

`AppInfo` 返回第一个 `kind == "app"` 的层。如果 bundle 同时包含 `binary` 和 `develop` 两个 app 层：

- 签名只会解压到第一个 app 层；
- `push` 只推送第一个 app 层；
- 另一个层被静默丢弃。

PR #14 增加了“没有 app 时回退到单 runtime 层”的逻辑，但没有改变“多个 app 时取第一个”的行为。建议 upstream 明确策略：要么拒绝多个 app，要么提供显式选择参数并在文档中说明。

## 4. 攻击场景示例

### 4.1 签名 tar 路径穿越

```go
tw := tar.NewWriter(signFile)
tw.WriteHeader(&tar.Header{
    Name: "../../../../tmp/linglong-poc",
    Mode: 0644,
    Size: int64(len("pwned")),
})
tw.Write([]byte("pwned"))
```

`u.Extract(tmpDir)` 后，`/tmp/linglong-poc` 被创建/覆盖。

### 4.2 符号链接逃逸

构造 bundle：

```bash
mkdir -p layer/entries/share
ln -s /tmp/linglong-evil layer/entries/share/deepin-elf-verify
```

再放入合法签名 tar。`Extract` 会创建 `/tmp/linglong-evil/.elfsign/...`。

### 4.3 元信息路径穿越

```json
{
  "layers": [{
    "info": {
      "id": "../../../../tmp/linglong-meta",
      "module": "binary",
      "kind": "app"
    }
  }]
}
```

签名目标会变成 `outputDir/../../../../tmp/linglong-meta/binary/...`。

## 5. 修复建议

### 5.1 统一使用“安全 join”

推荐优先级：

1. **`os.Root`（Go 1.24+）**：把应用层目录打开为 `*os.Root`，后续 `root.OpenFile`/`root.Mkdir` 不允许逃出 root；语义最清晰。
2. **`github.com/cyphar/filepath-securejoin`**：兼容 Go 1.22，能在解析符号链接的同时保证结果在 root 内。
3. **Linux `openat2` + `RESOLVE_BENEATH` / `RESOLVE_NO_MAGICLINKS`**：最强，但平台相关。

无论用哪种，都不要只依赖 `filepath.Join` 或 `filepath.Clean`。

### 5.2 校验 tar entry

```go
func validateSignEntry(h *tar.Header) error {
    if h.Name == "" {
        return fmt.Errorf("empty sign entry name")
    }
    if !filepath.IsLocal(h.Name) {
        return fmt.Errorf("invalid sign entry path %q", h.Name)
    }
    switch h.Typeflag {
    case tar.TypeDir, tar.TypeReg, tar.TypeRegA:
        return nil
    default:
        return fmt.Errorf("unsupported sign entry type %d for %q", h.Typeflag, h.Name)
    }
}
```

说明：

- `filepath.IsLocal` 会拒绝绝对路径、`..`、空路径和 Windows 保留名；
- 只接受普通文件和目录，拒绝 symlink/hardlink/device/fifo；
- 对 `TypeDir` 也要检查路径，不能因为“目录”就跳过；
- 可选：限制 entry 数量和单文件/总大小。

写入时使用：

```go
f, err := os.OpenFile(target,
    os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW,
    0644)
```

`O_EXCL` 防止覆盖已有文件，`O_NOFOLLOW` 防止最后一段是符号链接；中间目录仍需安全 join 保护。

### 5.3 安全解析 `.elfsign` 目标

不能直接 `MkdirAll(signPath)`。应逐级解析：

```text
root = realpath(appLayerPath)
for each component of "entries/share/deepin-elf-verify/.elfsign":
    next = root/component
    if next 不存在: mkdir(next)
    else if next 是符号链接:
        resolved = realpath(next)
        if resolved 不在 root 内: error
        next = resolved
    else if next 是目录: 继续
    else: error
```

这样：

- `entries -> ../../files/...` 这种应用层内链接可以正常工作；
- 指向 `/tmp`、`../../..` 的链接会被拒绝；
- `.elfsign` 本身是链接时也会被检查。

### 5.4 校验 `id`/`module`

```go
func validateLayerComponent(name string) error {
    if name == "" || name == "." || name == ".." {
        return fmt.Errorf("invalid layer component %q", name)
    }
    if strings.ContainsAny(name, `/\`) {
        return fmt.Errorf("invalid layer component %q", name)
    }
    if !filepath.IsLocal(name) {
        return fmt.Errorf("invalid layer component %q", name)
    }
    return nil
}
```

`AppLayerPath` 在拼接前调用；`module` 为空也应报错，而不是生成 `layers/<id>`。

### 5.5 限制资源

建议在 `uab.Open` / `Extract` 中增加：

- `linglong.meta` 最大 16 MiB，且不超过文件剩余大小；
- `linglong.bundle.sign` 最大大小；
- 签名 entry 数量上限（例如 10000）；
- 单文件/总解压大小上限；
- 可选 context 超时。

服务端还应在更高层设置上传大小、临时目录配额和清理策略。

### 5.6 修正 fd 泄漏

```go
for {
    ...
    if _, err := io.Copy(outFile, tarReader); err != nil {
        outFile.Close()
        return err
    }
    if err := outFile.Close(); err != nil {
        return err
    }
}
```

不要在大循环里依赖 `defer` 关闭文件。

## 6. 建议的 upstream API

如果不想改变现有行为，可以新增安全选项：

```go
type ExtractOptions struct {
    ExtractSign bool
    Root        *os.Root // Go 1.24+
}

func (u *UAB) ExtractTo(root *os.Root, opts ExtractOptions) error
```

或者保持 `Extract` 签名不变，在内部默认使用安全 join；对现有合法 UAB 的行为应保持兼容（尤其是 `entries -> files` 链接）。

## 7. 建议的测试用例

| 用例 | 预期 |
| --- | --- |
| 正常签名 tar，entry 为 `00/<hash>` | 解压到 `.elfsign/00/<hash>`，内容正确 |
| 签名 entry 为 `../../pwned` | 返回错误，不产生外部文件 |
| 签名 entry 为绝对路径 | 返回错误 |
| 签名 entry 为 symlink/hardlink | 返回错误 |
| bundle 中 `entries/share/deepin-elf-verify -> /tmp/evil` | 返回错误，`/tmp/evil` 无写入 |
| bundle 中 `.elfsign -> /etc` | 返回错误 |
| 合法 `entries -> ../../files/...` | 成功，签名落到 `files/.../.elfsign` |
| 元信息 `id=../../tmp` | 返回错误 |
| 元信息 `id=""`、`module="binary"` | 返回错误（不能生成 `layers/binary`） |
| 元信息 `module=""` | 返回错误 |
| `linglong.meta` 声明超大 size | 返回错误，不 OOM |
| 大量签名文件 | 不泄漏 fd |
| 多个 app layer | 明确报错或按文档策略处理 |
| runtime-only（PR #14） | 无签名时正常；有签名时按 PR #14 回退 runtime |

## 8. 影响与优先级

- **服务端上传接口**：高。任意文件写可能进一步导致 RCE（覆盖服务配置、authorized_keys、cron 等），尤其是以 root 运行时。
- **本地 CLI**：中。用户解压恶意 UAB 时可能覆盖自己的文件；如果用户用 sudo 运行，风险更高。
- **供应链**：中。恶意 UAB 可能被推送到仓库，影响下游安装者。

建议优先修复：

1. `ExtractSign` 的路径校验和安全 join；
2. `AppLayerPath` 的 `id`/`module` 校验；
3. `linglong.meta` 大小限制；
4. 符号链接 containment（这是最容易被忽略、也最容易被利用的一点）。

## 9. 参考

- CWE-22: Improper Limitation of a Pathname to a Restricted Directory（Path Traversal）
- CWE-59: Improper Link Resolution Before File Access（Link Following）
- Go `filepath.IsLocal`：https://pkg.go.dev/path/filepath#IsLocal
- Go `os.Root`：https://pkg.go.dev/os#Root
- `filepath-securejoin`：https://github.com/cyphar/filepath-securejoin
- `openat2(2)`：https://man7.org/linux/man-pages/man2/openat2.2.html
- linglong-tools PR #14：https://github.com/myml/linglong-tools/pull/14
