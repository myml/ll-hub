开发一个类似docker hub系统，开发者可以登录后上传玲珑应用的tar文件，应用会在首页展示并可以筛选搜索。

后端使用go+gin+gorm/gen，接口包含：oauth2/oidc登录相关、应用上传（允许多版本共存）、应用删除（单次删除某个版本），token管理。

前端不使用任何框架，页面包含：应用上传、token管理、我的应用。

## 登录

支持两种登录方式，由部署方通过环境变量配置，至少需要启用一种，否则服务启动失败并提示需要设置哪些变量：

- GitHub OAuth2（可选）：向后兼容，未显式设置 `GITHUB_ENABLED` 时，只要 `GITHUB_CLIENT_ID` 非空就视为启用；
- 通用 OIDC（可选，默认关闭）：一套配置即可接入 GitLab、Keycloak、Dex、Authentik、Google、Azure AD 等，通过 issuer 的 `/.well-known/openid-configuration` 做发现，校验 id_token 签名后再按需调用 userinfo 补齐用户组。

登录路由统一为 `/auth/{provider}` 与 `/auth/{provider}/callback`（provider 为 `github` 或 `oidc`），另有公开接口 `GET /api/auth/providers` 返回已启用的登录方式，供前端渲染登录按钮。GitHub 没有 OIDC 的 id_token，因此走 OAuth2 授权码流程并调用 `https://api.github.com/user` 获取用户信息；OIDC 走发现文档 + id_token 验签 + userinfo 补全。

首次登录时为用户设置用户名和昵称（GitHub 取 GitHub 用户名，OIDC 取 IdP 的 `preferred_username` 等）；用户名作为唯一ID，创建后不再跟随提供方改名，与其他用户重名时自动加数字后缀（如 `alice1`）；昵称、头像、邮箱在每次登录时按 IdP 最新值更新。用户与外部身份通过 `(provider, subject)` 唯一绑定：`subject` 为提供方内稳定的用户 ID（OIDC 的 `sub`、GitHub 的数字 ID），同一身份只能对应一个用户。

## 仓库

系统会为每个注册的用户创建一个 OSTree archive mode 仓库，通过 /repos/username 路由可以访问。上传时直接把内容 commit 到用户自己的仓库，不再维护全局父仓库，也不使用 pull-local 复制对象。

为了节省磁盘，后台任务会定时（默认每 10 分钟）扫描所有用户仓库的 objects 目录。OSTree 对象以内容哈希命名且不可变，因此不同仓库中的同名对象内容必然相同，扫描任务会把它们合并成硬链接，让多个仓库共享同一份磁盘数据。删除版本时只会删掉本仓库的引用和对象目录项，其他仓库共享的数据仍然保留。

## 上传

支持上传最大 2G 的 `.tgz`、`.uab` 两种格式：

- `.tgz`：直接解压，读取根目录的 info.json 并提交解压后的整个目录；
- `.uab`：通过 [linglong-tools](https://github.com/myml/linglong-tools) 的 `Extract` 解压 bundle 和 `linglong.bundle.sign`；服务端检查 `layers/` 下只有一条 `layers/<id>/<module>` 路径，直接提交该目录，多于一个目录会报错。签名由 `Extract` 放到对应层的 `entries/share/deepin-elf-verify/.elfsign`，随应用提交（需要系统提供 `fsck.erofs`，Docker 镜像已安装 erofs-utils）。

tgz 包解压后的 info.json 格式如下

{
  "schema_version": "1.0",
  "id": "org.deepin.base",
  "arch": ["x86_64"],
  "base": "org.deepin.foundation/20.0.2",
  "description": "deepin base environment.\n",
  "kind": "runtime",
  "module": "binary",
  "name": "deepin-foundation",
  "overlayfs": {},
  "permissions": {},
  "runtime": "latest",
  "size": 413747564,
  "version": "23.1.0.3",
  "channel": "main"
}

解压后直接 commit 到开发者自己的仓库，ref 使用 info.json 中的信息生成，格式为channel/id/version/arch[0]/module，获取到 commit id。同版本重复上传会在 commit 之前被拒绝。

info.json的信息会被存放到apps表，并且会自动生成一个id，同时保存commit id。

## 删除

删除会从用户仓库删除对应的ref并刷新summary，然后删除数据库记录，并异步 prune 本仓库中不再被引用的对象。

## token管理

token用于开发者在CICD流程自动化上传应用，删除应用，用户可以登录后管理token，创建token时默认只有上传权限，没有删除权限。