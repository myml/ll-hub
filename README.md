# Linglong Hub

# ll-hub使用教程

每个用户都有单独的仓库，无需担心appid冲突。

上传时内容直接写入用户自己的 OSTree 仓库；后台任务定时扫描各仓库的 objects 目录，把内容相同（文件名为内容哈希）的对象合并成硬链接，从而在多个用户之间共享同一份磁盘数据。所有用户仓库需位于同一文件系统，硬链接才生效。

打开 https://hub-test.linyaps.org.cn 登录：支持 GitHub 登录，也支持通用 OIDC 登录（GitLab、Keycloak、Dex、Authentik、Google、Azure AD 等任何提供 OIDC 的身份提供方）。具体启用哪种由部署方通过环境变量决定，登录入口统一为 `/auth/{provider}`，例如 `/auth/github`、`/auth/oidc`。

## 登录方式配置

GitHub 与通用 OIDC 都是可选的，但**至少要启用一种**，否则服务启动失败并提示需要设置哪些变量。

| 登录方式 | provider | 关键环境变量 | 默认状态 |
|----------|----------|--------------|----------|
| GitHub OAuth2 | `github` | `GITHUB_CLIENT_ID`、`GITHUB_CLIENT_SECRET`、`GITHUB_REDIRECT_URI` | 未显式设置 `GITHUB_ENABLED` 时，`GITHUB_CLIENT_ID` 非空即视为启用 |
| 通用 OIDC | `oidc` | `OIDC_ISSUER`、`OIDC_CLIENT_ID`、`OIDC_CLIENT_SECRET`、`OIDC_REDIRECT_URI` | 默认关闭（`OIDC_ENABLED=false`），需显式设为 `true` |

登录与回调路由：

- `/auth/{provider}`：跳转到对应提供方的授权页（`github` / `oidc`）
- `/auth/{provider}/callback`：处理授权回调并完成登录
- `GET /api/auth/providers`：公开接口，返回当前启用的登录方式（provider 标识与按钮文案），前端据此渲染登录按钮

### 只启用 OIDC（以 GitLab 为例）

```bash
# 关闭 GitHub 登录
GITHUB_ENABLED=false

# 启用通用 OIDC
OIDC_ENABLED=true
OIDC_ISSUER=https://gitlab.com
OIDC_CLIENT_ID=<GitLab 应用的 Application ID>
OIDC_CLIENT_SECRET=<GitLab 应用的 Secret>
OIDC_REDIRECT_URI=https://hub.example.com/auth/oidc/callback
OIDC_DISPLAY_NAME=GitLab
```

### 两者都启用

```bash
# GitHub 登录
GITHUB_ENABLED=true
GITHUB_CLIENT_ID=<GitHub OAuth App 的 Client ID>
GITHUB_CLIENT_SECRET=<GitHub OAuth App 的 Client Secret>
GITHUB_REDIRECT_URI=https://hub.example.com/auth/github/callback

# 通用 OIDC 登录
OIDC_ENABLED=true
OIDC_ISSUER=https://gitlab.com
OIDC_CLIENT_ID=<GitLab 应用的 Application ID>
OIDC_CLIENT_SECRET=<GitLab 应用的 Secret>
OIDC_REDIRECT_URI=https://hub.example.com/auth/oidc/callback
OIDC_DISPLAY_NAME=GitLab
```

两种方式同时启用时，登录页会展示两个登录按钮（按钮顺序按 provider 名称排列，即先 github 后 oidc），用户任选一种登录，两种方式登录的账号相互独立。

### GitLab 应用创建步骤

1. 在 GitLab 中进入 `Admin Area > Applications`（或用户 `Preferences > Applications`）新建应用。
2. 勾选 scope：`openid`、`profile`、`email`。GitLab 的 OIDC 必须包含 `openid`，否则拿不到 id_token。
3. Redirect URI 填 `https://<你的域名>/auth/oidc/callback`，必须与 `OIDC_REDIRECT_URI` 完全一致（协议、域名、端口、路径、末尾斜杠都要一致），否则授权时会报 redirect_uri 不匹配。
4. 保存后得到 Application ID 与 Secret，分别填入 `OIDC_CLIENT_ID`、`OIDC_CLIENT_SECRET`。
5. `OIDC_ISSUER` 填 `https://gitlab.com`；自建 GitLab 填实例根地址，如 `https://gitlab.example.com`。

GitHub 侧同理：在 GitHub OAuth App 的 Authorization callback URL 中填入 `https://<你的域名>/auth/github/callback`，并与 `GITHUB_REDIRECT_URI` 保持一致。

### 自建 IdP 与通用参数

- 自建实例先确认 OIDC 发现文档可访问：`curl https://<host>/.well-known/openid-configuration`，返回 JSON 中含 `issuer`、`authorization_endpoint`、`token_endpoint`、`jwks_uri` 即可接入。
- `OIDC_ISSUER` 末尾的 `/` 会被自动去掉，但其值必须与 id_token 里的 `iss` 一致；Keycloak 的 issuer 形如 `https://keycloak.example.com/realms/<realm>`。
- `OIDC_SCOPES` 逗号分隔，默认 `openid,profile,email`，必须包含 `openid`。
- `OIDC_GROUPS_CLAIM` 默认 `groups`，用于从 id_token 或 userinfo 读取用户组并落库到 `users.groups`（JSON 数组），每次登录按 IdP 最新值刷新；`OIDC_USE_USERINFO=true`（默认）会在 id_token 缺少 claim 时调用 userinfo 补全。
- `OIDC_PKCE` 默认 `true`（S256），仅当 IdP 不支持 PKCE 时才改为 `false`。
- `OIDC_DISPLAY_NAME` 只影响登录按钮文案，修改后无需改动路由。
- 用户名在首次登录时确定并作为唯一标识，之后 IdP 侧改名不会同步到本系统。
- 若 IdP 使用自签证书（本地测试常见），服务端校验 id_token 时会因为证书不受信任而失败，可用 `SSL_CERT_FILE=/path/to/ca.crt`（或把证书装进系统信任库）让 ll-hub 信任它；浏览器侧同样需要接受该证书。

## 网页上传

登录后在「上传应用」页面上传应用包，支持 `.tgz`、`.uab`（最大 2GB）：

- `.tgz` 解压后读取根目录的 `info.json`；
- `.uab` 由 [linglong-tools](https://github.com/myml/linglong-tools) 的 `Extract` 解压 bundle 和签名：服务端检查 `layers/` 下只有一条 `layers/<id>/<module>` 路径，直接提交该目录；目录多于一个（或没有）会报错。`linglong.bundle.sign` 由 `Extract` 解压到对应层的 `entries/share/deepin-elf-verify/.elfsign`，随应用一起提交。服务端需要能执行 `fsck.erofs`（Debian/Ubuntu 安装 `erofs-utils`，Docker 镜像已内置）。

下文示例中的 `$github_username` 指登录后的系统用户名（使用 GitHub 登录时即 GitHub 用户名）。

## 开发者使用ll-builder推送应用

开发者先登录平台创建一个token

```shell=bash
ll-builder repo add $github_username https://hub-test.linyaps.org.cn

export LINGLONG_USERNAME=$github_username
export LINGLONG_PASSWORD=$token
# ll-builder 1.14+ 使用 --repo-name/--repo-url
ll-builder push --repo-name $github_username --repo-url https://hub-test.linyaps.org.cn
```

## 用户使用ll-cli安装应用

用户只添加信任的开发者

```shell=bash
ll-cli repo add $github_username https://hub-test.linyaps.org.cn

ll-cli install xxx
```
