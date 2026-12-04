# Linglong Hub 架构设计文档

## 1. 系统概述

### 1.1 项目简介

Linglong Hub 是一个类似于 Docker Hub 的玲珑应用分发平台，允许开发者登录后上传玲珑应用的 tar 文件，应用会在首页展示并支持筛选搜索。系统支持多版本应用管理，提供可插拔的登录认证（GitHub OAuth2 与通用 OIDC 均可选）和 Token 管理功能。

### 1.2 核心特性

- **用户认证**：支持 GitHub OAuth2 与通用 OIDC 两种登录方式，均按需启用（至少启用一种）
- **身份提供方**：GitHub、GitLab、Keycloak、Dex、Authentik、Google、Azure AD 等 OIDC 兼容 IdP
- **应用管理**：支持应用上传、删除、多版本共存
- **应用展示**：首页展示所有应用，支持筛选和搜索
- **Token 管理**：为 CI/CD 流程提供自动化操作支持
- **存储优化**：使用 ostree 仓库实现存储共享和高效管理

---

## 2. 技术栈

### 2.1 后端技术栈

| 组件 | 技术选型 | 版本 |
|------|----------|------|
| 语言 | Go | 1.21+ |
| Web 框架 | Gin | v1.9+ |
| ORM | GORM | v1.25+ |
| 代码生成 | GORM/gen | v0.4+ |
| 数据库 | PostgreSQL | 15+ |
| 认证 | JWT (JSON Web Token) | - |
| OAuth2 | golang.org/x/oauth2 | v0.36+ |
| OIDC | OpenID Connect Core 1.0（discovery + id_token 验签）| - |
| 存储 | ostree | - |

### 2.2 前端技术栈

| 组件 | 技术选型 |
|------|----------|
| 语言 | JavaScript / TypeScript |
| HTML | HTML5 |
| CSS | CSS3 / SCSS |
| 构建 | Vite (可选) |
| 模板引擎 | Go Template |

### 2.3 基础设施

| 组件 | 技术选型 |
|------|----------|
| Web 服务器 | Nginx (反向代理) |
| 文件存储 | 本地文件系统 / OSTree |
| 缓存 | Redis (可选) |
| CI/CD | GitHub Actions (示例) |

---

## 3. 系统架构

### 3.1 整体架构图

```
┌─────────────────────────────────────────────────────────────────┐
│                           客户端层                                │
│  ┌──────────────┐  ┌──────────────┐  ┌──────────────┐            │
│  │   Web 浏览器  │  │  CLI 工具    │  │  CI/CD 工具   │            │
│  └──────┬───────┘  └──────┬───────┘  └──────┬───────┘            │
└─────────┼──────────────────┼──────────────────┼──────────────────┘
          │                  │                  │
          │ HTTPS            │ HTTPS            │ HTTPS
          │                  │                  │
┌─────────┼──────────────────┼──────────────────┼──────────────────┐
│         │         Nginx 反向代理 / 负载均衡                        │
│         └──────────────────┼──────────────────┘                  │
│                            │                                      │
├────────────────────────────┼─────────────────────────────────────┤
│                         应用服务器层                              │
│  ┌──────────────────────────────────────────────────────────┐   │
│  │                    Go Gin 应用服务器                       │   │
│  │  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐       │   │
│  │  │  认证模块    │  │  应用模块    │  │ Token 模块  │       │   │
│  │  │             │  │             │  │             │       │   │
│  │  │ - OAuth2    │  │ - 上传      │  │ - 生成      │       │   │
│  │  │ - JWT 验证  │  │ - 删除      │  │ - 验证      │       │   │
│  │  │ - 用户管理  │  │ - 列表      │  │ - 撤销      │       │   │
│  │  └─────────────┘  └─────────────┘  └─────────────┘       │   │
│  │  ┌─────────────────────────────────────────────────────┐  │   │
│  │  │               OSTree 操作模块                        │  │   │
│  │  │             - 用户仓库管理                           │  │   │
│  │  │             - 提交管理                               │  │   │
│  │  │             - 对象去重（定时扫描 + 硬链接）           │  │   │
│  │  └─────────────────────────────────────────────────────┘  │   │
│  └────────────────────────────┬───────────────────────────────┘   │
└───────────────────────────────┼───────────────────────────────────┘
                                │
┌───────────────────────────────┼───────────────────────────────────┐
│              数据持久层         │                                   │
│  ┌──────────────┐  ┌───────────────────────────────────────────┐   │
│  │  PostgreSQL  │  │            用户 OSTree 仓库群              │   │
│  │   数据库      │  │   /repos/username1  /repos/username2 ...   │   │
│  │              │  │                                           │   │
│  │ - 用户表      │  │ - 每个用户独立 refs/summary                │   │
│  │ - 应用表      │  │ - objects 按内容哈希，跨仓库用硬链接共享   │   │
│  │ - 版本表      │  │ - 后台任务定时扫描合并重复对象             │   │
│  │ - Token 表    │  │                                           │   │
│  └──────────────┘  └───────────────────────────────────────────┘   │
└───────────────────────────────────────────────────────────────────┘

┌───────────────────────────────────────────────────────────────────┐
│                       外部服务集成                                  │
│  ┌─────────────────┐  ┌─────────────────┐                         │
│  │  GitHub OAuth   │  │   OIDC IdP      │                         │
│  │  + GitHub API   │  │ GitLab/Keycloak │                         │
│  │                 │  │ Dex/Google/AAD  │                         │
│  └─────────────────┘  └─────────────────┘                         │
└───────────────────────────────────────────────────────────────────┘
```

### 3.2 分层架构

#### 3.2.1 表现层 (Presentation Layer)
- 静态页面服务
- API 响应处理
- 跨域处理 (CORS)

#### 3.2.2 应用层 (Application Layer)
- 业务逻辑处理
- 请求路由分发
- 中间件处理

#### 3.2.3 领域层 (Domain Layer)
- 业务模型
- 服务接口
- 业务规则

#### 3.2.4 基础设施层 (Infrastructure Layer)
- 数据库操作 (GORM)
- OSTree 操作
- 文件系统操作
- 外部服务调用

---

## 4. 模块设计

### 4.1 认证模块 (Auth Module)

#### 功能职责
- 可插拔的登录提供方：GitHub OAuth2 与通用 OIDC，按环境变量按需启用
- 统一的登录/回调路由，以及 state、PKCE 校验
- 外部身份 → 本地用户的映射（`(provider, subject)` 唯一）
- JWT Token 生成与验证、用户信息管理与会话管理

#### 登录提供方抽象（Provider 接口）

两种登录方式对外暴露同一套 `Provider` 接口，handler 只依赖接口、不关心具体实现。GitHub 没有 OIDC 的 id_token 与 discovery，因此单独实现；通用 OIDC 一套实现即可覆盖 GitLab、Keycloak、Dex、Authentik、Google、Azure AD 等。

```go
// internal/auth/provider.go
type Identity struct {
    Provider  string   // 提供方标识：github / oidc，同时用于 /auth/{provider} 路由与 users.provider
    Subject   string   // 提供方内稳定用户 ID：OIDC 的 sub、GitHub 的数字 ID
    Username  string   // 建议用户名（入库冲突时自动加后缀）
    Nickname  string
    AvatarURL string
    Email     string
    Groups    []string // 用户组，仅 OIDC 可能有
}

type Provider interface {
    Name() string          // provider 标识，用于路由与 users.provider
    DisplayName() string   // 登录按钮文案
    UsesPKCE() bool
    AuthCodeURL(state, codeVerifier string) (string, error)
    Exchange(ctx context.Context, code, codeVerifier string) (*Identity, error)
}
```

- `InitProviders(cfg)` 在启动时按配置注册已启用的 provider，注册表按名称排序；没有任何可用 provider 时启动失败并提示需要设置哪些变量。
- OIDC 的 discovery 与 JWKS 在首次登录时才拉取并缓存，避免 IdP 短暂不可用导致服务无法启动。
- state 校验、PKCE verifier 存取、用户落库、登录态 Cookie 下发都由 handler 统一处理，Provider 只负责「生成授权地址」和「授权码换身份」。

#### 核心接口

| 接口 | 方法 | 路径 | 描述 |
|------|------|------|------|
| 获取启用的登录方式 | GET | `/api/auth/providers` | 公开接口，返回已启用的 provider 与按钮文案 |
| 登录授权重定向 | GET | `/auth/{provider}` | 重定向到对应 IdP 授权页，`provider` 为 `github` 或 `oidc` |
| 登录回调 | GET | `/auth/{provider}/callback` | 校验 state、用 code 换身份、创建/更新用户并写入登录态 Cookie |
| 用户信息获取 | GET | `/api/user/info` | 获取当前登录用户信息 |
| 登出 | POST | `/api/auth/logout` | 用户登出，清除 Token |

#### 统一登录流程（不区分 provider）

```
用户            浏览器                  后端服务                    IdP
 │ 1.点击登录      │                        │                        │
 ├───────────────>│                        │                        │
 │                │ 2.GET /auth/{provider} │                        │
 │                ├───────────────────────>│                        │
 │                │                        │ 3.生成 state(+PKCE)    │
 │                │                        │ 4.302 重定向到授权页    │
 │                │<───────────────────────┤                        │
 │  5.在 IdP 授权   │                        │                        │
 ├────────────────┼────────────────────────┼───────────────────────>│
 │                │                        │                        │
 │                │ 6.302 /auth/{provider}/callback?code=&state=     │
 │                │<───────────────────────┼────────────────────────┤
 │                │ 7.GET 回调              │                        │
 │                ├───────────────────────>│                        │
 │                │                        │ 8.校验 state 与 PKCE   │
 │                │                        │ 9.code → Identity      │
 │                │                        │ 10.(provider,subject)  │
 │                │                        │   → 创建/更新用户       │
 │                │ 11.写入登录态 Cookie    │                        │
 │                │<───────────────────────┤                        │
```

#### GitHub（OAuth 2.0）流程差异

GitHub 只实现 OAuth 2.0，没有 id_token 与 discovery，因此：

- scope 固定为 `user:email`，授权端点固定为 `https://github.com/login/oauth/authorize`
- 授权码换 access token 后调用 `GET https://api.github.com/user` 获取用户信息，数字 `id` 作为 `subject`
- 邮箱通过 `GET https://api.github.com/user/emails` 取 `primary=true` 的邮箱，拿不到时允许为空
- 不使用 PKCE（`UsesPKCE()` 返回 false）
- 没有用户组信息，`groups` 恒为空

#### 通用 OIDC 流程差异

- 用 `OIDC_ISSUER` 请求 `<issuer>/.well-known/openid-configuration` 做 discovery，动态获得授权、token、userinfo、JWKS 端点
- 授权码换 token 后校验 id_token 签名（JWKS）以及 issuer、audience（client_id）、有效期，`sub` 作为 `subject`
- `OIDC_USE_USERINFO=true`（默认）时调用 userinfo 端点补全 claim（GitLab 的 groups 通常只在 userinfo 返回）；拉取失败只记日志，不影响登录
- 用户组取自 `OIDC_GROUPS_CLAIM`（默认 `groups`）
- `OIDC_PKCE=true`（默认）时使用 S256 PKCE
- 用户名优先取 `preferred_username`，依次回退到 `nickname`、`name`、`email`；昵称依次取 `name`、`preferred_username`、`nickname`；头像取 `picture`

#### 两种 Provider 差异对比

| 对比项 | GitHub | 通用 OIDC |
|--------|--------|-----------|
| 协议 | OAuth 2.0（无 id_token / discovery） | OpenID Connect 1.0 |
| 端点来源 | 代码内置 github.com 端点 | `<issuer>/.well-known/openid-configuration` |
| 身份来源 | `GET /user`，数字 `id` 作 subject | id_token 的 `sub` + claims，userinfo 补全 |
| 令牌校验 | 无 id_token，依靠 API 调用鉴权 | JWKS 验签 + issuer/audience/exp 校验 |
| 用户组 | 不支持 | `OIDC_GROUPS_CLAIM`（默认 groups） |
| PKCE | 不使用 | 默认启用（S256） |
| 按钮文案 | 固定 GitHub | `OIDC_DISPLAY_NAME`，默认 OIDC |
| 邮箱 | `/user/emails` 主邮箱，可为空 | id_token/userinfo 的 `email`，可为空 |

#### 用户名与身份处理规则

- 外部身份用 `(provider, subject)` 唯一绑定本地用户：同一 IdP 账号重复登录始终映射到同一用户，不同 IdP 的同名账号互不影响
- 首次登录创建用户：用户名由 IdP 信息推导（GitHub login、OIDC `preferred_username` 等），只保留字母数字和下划线，长度上限 64；与已有用户名冲突时自动加数字后缀（`alice` → `alice1`），不返回错误
- 用户名创建后固定，用户在 IdP 侧改名不会影响系统用户名；昵称、头像、邮箱在每次登录时按 IdP 最新值更新
- 升级前的历史用户只有 `github_id`，GitHub 登录时会按 `github_id` 自动认领并回填 `provider=github`、`subject=github_id`

---

### 4.2 应用模块 (Application Module)

#### 功能职责
- 应用上传与解析
- 应用删除（指定版本）
- 应用列表查询
- 应用搜索与筛选
- 应用版本管理

#### 核心接口

| 接口 | 方法 | 路径 | 描述 |
|------|------|------|------|
| 上传应用 | POST | `/api/apps/upload` | 上传 .tgz / .uab 应用包 |
| 删除应用版本 | DELETE | `/api/apps/{id}/versions/{version}` | 删除指定版本 |
| 获取应用列表 | GET | `/api/apps` | 获取所有应用列表，支持分页和筛选 |
| 搜索应用 | GET | `/api/apps/search` | 根据关键词搜索应用 |
| 获取应用详情 | GET | `/api/apps/{id}` | 获取应用详细信息 |
| 获取应用版本列表 | GET | `/api/apps/{id}/versions` | 获取应用的所有版本 |

#### 应用上传流程

```
用户                    前端页面                   后端服务              OSTree
 │                       │                          │                      │
 │  1.选择文件并上传     │                          │                      │
 ├─────────────────────>│                          │                      │
 │                       │                          │                      │
 │                       │  2.上传应用包            │                      │
 │                       ├────────────────────────>│                      │
 │                       │                          │                      │
 │                       │                          │  3.解压文件          │
 │                       │                          │                      │
 │                       │                          │  4.提取 info.json    │
 │                       │                          │                      │
 │                       │                          │  5.解析元数据        │
 │                       │                          │                      │
 │                       │                          │  6.检查版本是否重复  │
 │                       │                          │                      │
 │                       │                          │  7.提交到用户仓库    │
 │                       │                          ├─────────────────────>│
 │                       │                          │                      │
 │                       │                          │  8.获取 Commit ID    │
 │                       │                          ├<─────────────────────┤
 │                       │                          │                      │
 │                       │                          │  9.保存应用信息到DB │
 │                       │                          │                      │
 │                       │  10.返回上传成功         │                      │
 │                       ├<────────────────────────┤                      │
 │  11.显示成功消息       │                          │                      │
 ├<─────────────────────┤                          │                      │
```

#### 应用删除流程

```
用户                    前端页面                   后端服务              OSTree
 │                       │                          │                      │
 │  1.点击删除版本       │                          │                      │
 ├─────────────────────>│                          │                      │
 │                       │                          │                      │
 │                       │  2.请求删除              │                      │
 │                       ├────────────────────────>│                      │
 │                       │                          │                      │
 │                       │                          │  3.从用户仓库删除ref │
 │                       │                          ├─────────────────────>│
 │                       │                          │                      │
 │                       │                          │  4.删除数据库记录    │
 │                       │                          │                      │
 │                       │                          │  5.异步 prune 对象   │
 │                       │                          │                      │
 │                       │  6.返回删除成功          │                      │
 │                       ├<────────────────────────┤                      │
 │  7.显示成功消息        │                          │                      │
 ├<─────────────────────┤                          │                      │
```

---

### 4.3 Token 模块 (Token Module)

#### 功能职责
- 生成访问 Token
- 验证 Token 有效性
- 撤销 Token
- Token 列表管理

#### 核心接口

| 接口 | 方法 | 路径 | 描述 |
|------|------|------|------|
| 生成 Token | POST | `/api/tokens` | 创建新的访问 Token |
| 获取 Token 列表 | GET | `/api/tokens` | 获取用户的所有 Token |
| 删除 Token | DELETE | `/api/tokens/{id}` | 撤销指定 Token |

#### Token 使用场景
- CI/CD 流程自动上传应用
- CI/CD 流程自动删除应用
- CLI 工具操作

---

### 4.4 OSTree 操作模块 (OSTree Module)

#### 功能职责
- 管理用户 OSTree 仓库
- 把上传内容直接提交到用户仓库
- 管理引用 (ref) 与 summary
- 定时扫描 objects 目录，跨仓库硬链接去重

#### OSTree 仓库结构

```
/var/lib/linglong-hub/repos/
├── username1/                 # 用户仓库
│   ├── config                 # 仓库配置（archive-z2）
│   ├── objects/               # 对象存储（内容哈希命名）
│   │   └── ab/
│   │       └── <sha256>.filez
│   ├── refs/
│   │   └── heads/
│   │       └── main/org.deepin.base/23.1.0.3/x86_64/binary
│   └── summary                # refs 汇总（客户端拉取入口）
├── username2/
└── ...
```

#### 引用命名规范

```
channel/id/version/arch/module
```

示例：
```
main/org.deepin.base/23.1.0.3/x86_64/binary
```

每个用户一个仓库，引用不再包含用户名前缀，不同用户的应用 ID 天然不冲突。

---

## 5. 数据库设计

### 5.1 ER 图

```
┌────────────────────────┐  ┌──────────────────┐  ┌──────────────────┐
│         users          │  │   applications   │  │   app_versions   │
├────────────────────────┤  ├──────────────────┤  ├──────────────────┤
│ id (PK)                │◄─│ id (PK)          │◄─│ id (PK)          │
│ provider               │  │ user_id (FK)     │  │ app_id (FK)      │
│ subject                │  │ name             │  │ version          │
│ github_id (legacy)     │  │ id_str           │  │ channel          │
│ username               │  │ description      │  │ arch             │
│ nickname               │  │ kind             │  │ module           │
│ avatar_url             │  │ base             │  │ commit_id        │
│ email                  │  │ created_at       │  │ size             │
│ created_at             │  │ updated_at       │  │ created_at       │
│ updated_at             │  │                  │  │ uploaded_at      │
└────────────────────────┘  └──────────────────┘  └──────────────────┘
      UNIQUE (provider, subject)

┌──────────────────┐        ┌──────────────────┐
│      tokens      │        │  user_sessions   │
├──────────────────┤        ├──────────────────┤
│ id (PK)          │        │ id (PK)          │
│ user_id (FK)     │        │ user_id (FK)     │
│ token_hash       │        │ jwt_token        │
│ name             │        │ expires_at       │
│ scopes           │        │ created_at       │
│ expires_at       │        │ last_used_at     │
│ last_used_at     │        │                  │
│ created_at       │        │                  │
└──────────────────┘        └──────────────────┘
```

### 5.2 表结构定义

> 说明：删除版本、删除应用、撤销 Token 均为**物理删除**（直接 `DELETE`），表结构中没有 `deleted_at` 软删除字段。

#### 5.2.1 users 表

| 字段名 | 类型 | 约束 | 描述 |
|--------|------|------|------|
| id | BIGINT | PRIMARY KEY, AUTO_INCREMENT | 用户唯一标识 |
| provider | VARCHAR(32) | NOT NULL, DEFAULT '', INDEX | 身份提供方（`github` / `oidc`）|
| subject | VARCHAR(255) | NOT NULL, DEFAULT '', INDEX | 提供方内稳定用户 ID（OIDC 的 `sub`、GitHub 的数字 ID）|
| github_id | VARCHAR(64) | UNIQUE, NULL | 历史字段，仅 GitHub 用户维护，兼容升级前的旧数据 |
| username | VARCHAR(64) | UNIQUE, NOT NULL, INDEX | 用户名（唯一标识） |
| nickname | VARCHAR(128) | NOT NULL | 昵称 |
| avatar_url | VARCHAR(512) | NULL | 头像 URL |
| email | VARCHAR(255) | NULL | 邮箱（来自 GitHub 主邮箱或 OIDC claim，可为空）|
| groups | TEXT | NOT NULL, DEFAULT '' | OIDC 用户组，JSON 数组字符串（如 `["ll-hub-devs"]`），每次登录按 `OIDC_GROUPS_CLAIM` 刷新；GitHub 用户为空 |
| created_at | TIMESTAMP | NOT NULL, DEFAULT CURRENT_TIMESTAMP | 创建时间 |
| updated_at | TIMESTAMP | NOT NULL, DEFAULT CURRENT_TIMESTAMP ON UPDATE | 更新时间 |

**索引：**
- `uk_users_provider_subject`: UNIQUE `(provider, subject)`，同一外部身份只能绑定一个用户
- `idx_users_username`: UNIQUE `(username)`
- `idx_users_github_id`: UNIQUE `(github_id)`，允许 NULL（OIDC 用户不写该字段）
- `idx_users_provider`、`idx_users_subject`: 单列索引，辅助按身份查询

**迁移（启动时自动执行）：**
1. `provider` 为空的回填为 `github`（升级前的用户必然来自 GitHub OAuth）
2. `subject` 为空的用 `github_id` 回填
3. 仍为空（例如手工插入的数据）用 `legacy-<id>` 兜底，保证唯一索引可建
4. 创建 `(provider, subject)` 唯一索引

旧用户首次用 GitHub 登录时，会按 `github_id` 自动认领并补齐 `provider`/`subject`，不需要手工迁移数据；`github_id` 仅作为历史字段继续为 GitHub 用户维护。

#### 5.2.2 applications 表

| 字段名 | 类型 | 约束 | 描述 |
|--------|------|------|------|
| id | BIGINT | PRIMARY KEY, AUTO_INCREMENT | 应用唯一标识 |
| user_id | BIGINT | NOT NULL, FK → users.id | 所属用户 ID |
| name | VARCHAR(128) | NOT NULL, INDEX | 应用显示名称 |
| id_str | VARCHAR(256) | NOT NULL, INDEX | 应用 ID（如 org.deepin.base） |
| description | TEXT | NULL | 应用描述 |
| kind | VARCHAR(32) | NOT NULL | 类型（runtime, app 等）|
| base | VARCHAR(128) | NULL | 基础应用（如 org.deepin.foundation/20.0.2）|
| created_at | TIMESTAMP | NOT NULL, DEFAULT CURRENT_TIMESTAMP | 创建时间 |
| updated_at | TIMESTAMP | NOT NULL, DEFAULT CURRENT_TIMESTAMP ON UPDATE | 更新时间 |

**索引：**
- `idx_user_id`: `(user_id)`
- `idx_name`: `(name)`
- `idx_id_str`: `(id_str)`

#### 5.2.3 app_versions 表

| 字段名 | 类型 | 约束 | 描述 |
|--------|------|------|------|
| id | BIGINT | PRIMARY KEY, AUTO_INCREMENT | 版本唯一标识 |
| app_id | BIGINT | NOT NULL, FK → applications.id | 所属应用 ID |
| version | VARCHAR(64) | NOT NULL, INDEX | 版本号 |
| channel | VARCHAR(32) | NOT NULL, INDEX | 通道（如 main, stable）|
| arch | VARCHAR(32) | NOT NULL | 架构（如 x86_64）|
| module | VARCHAR(32) | NOT NULL | 模块（如 binary）|
| commit_id | VARCHAR(64) | NOT NULL | 用户仓库中的 OSTree Commit ID |
| size | BIGINT | NOT NULL | 文件大小（字节）|
| created_at | TIMESTAMP | NOT NULL, DEFAULT CURRENT_TIMESTAMP | 创建时间 |
| uploaded_at | TIMESTAMP | NOT NULL, DEFAULT CURRENT_TIMESTAMP | 上传时间 |

**索引：**
- `idx_app_id`: `(app_id)`
- `idx_version`: `(version)`
- `idx_channel`: `(channel)`
- `idx_app_version`: `(app_id, version, channel, arch)`
- `idx_commit_id`: `(commit_id)`

**唯一约束：**
- `uk_app_version`: `(app_id, version, channel, arch, module)`

#### 5.2.4 tokens 表

| 字段名 | 类型 | 约束 | 描述 |
|--------|------|------|------|
| id | BIGINT | PRIMARY KEY, AUTO_INCREMENT | Token 唯一标识 |
| user_id | BIGINT | NOT NULL, FK → users.id | 所属用户 ID |
| token_hash | VARCHAR(128) | UNIQUE, NOT NULL | Token 哈希值（SHA-256）|
| name | VARCHAR(128) | NOT NULL | Token 名称/描述 |
| scopes | VARCHAR(256) | NULL | 权限范围（如 "upload,delete"）|
| expires_at | TIMESTAMP | NULL | 过期时间 |
| last_used_at | TIMESTAMP | NULL | 最后使用时间 |
| created_at | TIMESTAMP | NOT NULL, DEFAULT CURRENT_TIMESTAMP | 创建时间 |

**索引：**
- `idx_user_id`: `(user_id)`
- `idx_token_hash`: `(token_hash)`

#### 5.2.5 user_sessions 表（可选）

| 字段名 | 类型 | 约束 | 描述 |
|--------|------|------|------|
| id | BIGINT | PRIMARY KEY, AUTO_INCREMENT | 会话唯一标识 |
| user_id | BIGINT | NOT NULL, FK → users.id | 所属用户 ID |
| jwt_token | VARCHAR(512) | NOT NULL | JWT Token |
| expires_at | TIMESTAMP | NOT NULL | 过期时间 |
| created_at | TIMESTAMP | NOT NULL, DEFAULT CURRENT_TIMESTAMP | 创建时间 |
| last_used_at | TIMESTAMP | NOT NULL, DEFAULT CURRENT_TIMESTAMP ON UPDATE | 最后使用时间 |

### 5.3 数据库迁移策略

使用 GORM 的 AutoMigrate 或专业的迁移工具（如 golang-migrate）管理数据库版本：

```go
// 初始化时自动迁移
db.AutoMigrate(
    &User{},
    &Application{},
    &AppVersion{},
    &Token{},
    &UserSession{},
)
```

---

## 6. API 设计

### 6.1 通用规范

#### 6.1.1 请求规范
- Content-Type: `application/json`
- 认证方式: Bearer Token (JWT) 或 API Token
- 请求编码: UTF-8

#### 6.1.2 响应规范

**成功响应**
```json
{
  "code": 0,
  "message": "success",
  "data": { ... }
}
```

**错误响应**
```json
{
  "code": 40001,
  "message": "错误描述信息",
  "errors": [ ... ]
}
```

> 实现说明：当前后端统一以 HTTP `200` 返回业务结果，成功时 `code` 为 `200`（下文 6.2 各接口示例即按实现书写），错误信息字段名为 `msg`；早期设计稿中的 `code: 0` / `message` 写法保留在未改写的章节中。

#### 6.1.3 HTTP 状态码

| 状态码 | 描述 |
|--------|------|
| 200 | 请求成功 |
| 201 | 创建成功 |
| 400 | 请求参数错误 |
| 401 | 未授权 |
| 403 | 禁止访问 |
| 404 | 资源不存在 |
| 409 | 资源冲突（如用户名重复）|
| 413 | 请求实体过大（超过2G）|
| 422 | 验证失败 |
| 500 | 服务器内部错误 |

#### 6.1.4 业务错误码

| 错误码 | 描述 |
|--------|------|
| 0 | 成功 |
| 10001 | 参数验证失败 |
| 20001 | 用户不存在 |
| 20002 | 用户名已存在 |
| 20003 | OAuth2 / OIDC 授权失败 |
| 30001 | 应用不存在 |
| 30002 | 应用版本不存在 |
| 30003 | 应用已存在 |
| 30004 | 文件格式错误 |
| 30005 | 文件过大 |
| 40001 | Token 无效 |
| 40002 | Token 已过期 |
| 50001 | OSTree 操作失败 |
| 50002 | 数据库操作失败 |

### 6.2 认证相关接口

#### 6.2.1 获取启用的登录方式

**请求**
```
GET /api/auth/providers
```

公开接口，无需鉴权。前端据此动态渲染登录按钮，新增/关闭提供方时前端无需改动。

**响应**
```json
{
  "code": 200,
  "msg": "success",
  "data": {
    "providers": [
      {
        "name": "github",
        "display_name": "GitHub",
        "login_url": "/auth/github"
      },
      {
        "name": "oidc",
        "display_name": "GitLab",
        "login_url": "/auth/oidc"
      }
    ]
  }
}
```

`providers` 按 `name` 排序；`display_name` 对 GitHub 固定为 `GitHub`，对 OIDC 取 `OIDC_DISPLAY_NAME`（默认 `OIDC`）。

---

#### 6.2.2 登录授权重定向（GitHub / OIDC 通用）

**请求**
```
GET /auth/{provider}
```

`provider` 取 `github` 或 `oidc`；未启用或未知的 provider 返回错误码 `10001`（`unknown login provider`），IdP 发现/授权地址构造失败返回 `50001`。

**响应** - `307 Temporary Redirect` 到对应 IdP 的授权页

处理逻辑：
1. 生成随机 `state`，并加上 `<provider>:` 前缀后写入 HttpOnly Cookie（5 分钟有效），防止一个提供方签发的 state 被另一个提供方复用
2. `provider.UsesPKCE()` 为真（OIDC 默认）时生成 PKCE `code_verifier` 写入 HttpOnly Cookie
3. 拼出授权地址并 307 跳转

---

#### 6.2.3 登录回调（GitHub / OIDC 通用）

**请求**
```
GET /auth/{provider}/callback?code={code}&state={state}
```

**处理逻辑：**
1. IdP 返回 `error`（用户取消授权等）时，返回错误码 `40001` 并携带 `error_description`
2. 校验 `state` 与 Cookie 中保存值一致、且前缀与 provider 匹配，否则 `40001`
3. 用 `code`（OIDC 另带 PKCE verifier）换取外部身份 `Identity`：GitHub 调用 `/user` 与 `/user/emails`，OIDC 校验 id_token 并可选调用 userinfo
4. 按 `(provider, subject)` 创建或更新用户（用户名冲突时自动加后缀）
5. 清除中间态 Cookie，写入登录态 Cookie，`307` 重定向到首页 `/`

**响应** - 成功时 `307` 重定向到 `/` 并写入 `user_id` 登录态 Cookie；失败时返回统一错误 JSON：`40001`（授权失败 / state 不合法 / 换取身份失败）或 `50001`（用户落库失败）。

---

#### 6.2.4 获取当前用户信息

**请求**
```
GET /api/user/info
Cookie: user_id={id}           # 浏览器登录态
Authorization: Bearer {token} # 或 API Token（/api/tokens 创建）
```

**响应**
```json
{
  "code": 200,
  "msg": "success",
  "data": {
    "id": 1,
    "username": "alice",
    "nickname": "Alice Developer",
    "avatar_url": "https://github.com/alice.png",
    "provider": "github",
    "created_at": "2024-01-01T00:00:00Z"
  }
}
```

`provider` 表示该用户绑定的登录方式（`github` / `oidc`）。

---

#### 6.2.5 登出

**请求**
```
POST /api/auth/logout
Authorization: Bearer {jwt_token}
```

**响应**
```json
{
  "code": 0,
  "message": "success"
}
```

---

### 6.3 应用相关接口

#### 6.3.1 上传应用

**请求**
```
POST /api/apps/upload
Authorization: Bearer {jwt_token} 或 Authorization: Token {api_token}
Content-Type: multipart/form-data

file: <tgz / uab 文件>
```

**响应**
```json
{
  "code": 0,
  "message": "success",
  "data": {
    "app_id": 123,
    "version_id": 456,
    "name": "deepin-foundation",
    "id_str": "org.deepin.base",
    "version": "23.1.0.3",
    "channel": "main",
    "arch": "x86_64",
    "size": 413747564,
    "commit_id": "a1b2c3d4e5f6..."
  }
}
```

---

#### 6.3.2 删除应用版本

**请求**
```
DELETE /api/apps/{app_id}/versions/{version_id}
Authorization: Bearer {jwt_token} 或 Authorization: Token {api_token}
```

**响应**
```json
{
  "code": 0,
  "message": "success"
}
```

---

#### 6.3.3 获取应用列表

**请求**
```
GET /api/apps?page=1&page_size=20&kind=runtime&q=deepin&author=alice
```

**查询参数**
| 参数 | 类型 | 必填 | 描述 |
|------|------|------|------|
| page | INT | 否 | 页码，默认 1 |
| page_size | INT | 否 | 每页数量，默认 20，最大 100 |
| channel | STRING | 否 | 筛选通道（main, stable 等），接口保留，首页不再提供入口 |
| kind | STRING | 否 | 筛选类型（base, runtime, app）|
| q | STRING | 否 | 搜索关键词（搜索 name 或 description）|
| author | STRING | 否 | 按作者筛选，匹配用户名或昵称（部分匹配、不区分大小写）|
| user_id | INT | 否 | 按用户 ID 精确筛选 |

**响应**
```json
{
  "code": 0,
  "message": "success",
  "data": {
    "total": 100,
    "page": 1,
    "page_size": 20,
    "items": [
      {
        "id": 123,
        "name": "deepin-foundation",
        "id_str": "org.deepin.base",
        "description": "deepin base environment.",
        "kind": "runtime",
        "base": "org.deepin.foundation/20.0.2",
        "owner": {
          "username": "alice",
          "nickname": "Alice Developer"
        },
        "latest_version": "23.1.0.3",
        "latest_size": 413747564,
        "latest_modules": [
          { "module": "binary", "size": 413700000 },
          { "module": "develop", "size": 47564 }
        ],
        "versions_count": 5,
        "created_at": "2024-01-01T00:00:00Z",
        "updated_at": "2024-01-15T00:00:00Z"
      }
    ]
  }
}
```

---

#### 6.3.4 搜索应用

**请求**
```
GET /api/apps/search?q=deepin&page=1&page_size=20
```

**查询参数**
| 参数 | 类型 | 必填 | 描述 |
|------|------|------|------|
| q | STRING | 是 | 搜索关键词 |
| page | INT | 否 | 页码，默认 1 |
| page_size | INT | 否 | 每页数量，默认 20 |

**响应** - 同获取应用列表

---

#### 6.3.5 获取应用详情

**请求**
```
GET /api/apps/{app_id}
```

**响应**
```json
{
  "code": 0,
  "message": "success",
  "data": {
    "id": 123,
    "name": "deepin-foundation",
    "id_str": "org.deepin.base",
    "description": "deepin base environment.",
    "kind": "runtime",
    "base": "org.deepin.foundation/20.0.2",
    "owner": {
      "username": "alice",
      "nickname": "Alice Developer",
      "avatar_url": "https://github.com/alice.png"
    },
    "latest_version": "23.1.0.3",
    "latest_size": 413747564,
    "latest_modules": [
      { "module": "binary", "size": 413700000 },
      { "module": "develop", "size": 47564 }
    ],
    "created_at": "2024-01-01T00:00:00Z",
    "updated_at": "2024-01-15T00:00:00Z"
  }
}
```

---

#### 6.3.6 获取应用版本列表

**请求**
```
GET /api/apps/{app_id}/versions?page=1&page_size=20
```

**响应**
```json
{
  "code": 0,
  "message": "success",
  "data": {
    "total": 5,
    "page": 1,
    "page_size": 20,
    "items": [
      {
        "id": 456,
        "version": "23.1.0.3",
        "channel": "main",
        "arch": "x86_64",
        "module": "binary",
        "size": 413747564,
        "commit_id": "a1b2c3d4e5f6...",
        "created_at": "2024-01-15T00:00:00Z",
        "uploaded_at": "2024-01-15T00:00:00Z"
      }
    ]
  }
}
```

---

### 6.4 Token 相关接口

#### 6.4.1 生成 Token

**请求**
```
POST /api/tokens
Authorization: Bearer {jwt_token}
Content-Type: application/json

{
  "name": "CI/CD Token",
  "scopes": ["upload", "delete"],
  "expires_at": "2024-12-31T23:59:59Z"
}
```

**响应**
```json
{
  "code": 0,
  "message": "success",
  "data": {
    "id": 789,
    "name": "CI/CD Token",
    "token": "llh_token_abc123def456...",
    "scopes": ["upload", "delete"],
    "expires_at": "2024-12-31T23:59:59Z",
    "created_at": "2024-01-15T00:00:00Z"
  }
}
```

**注意**：Token 只在创建时返回一次，之后需要用户妥善保存。

---

#### 6.4.2 获取 Token 列表

**请求**
```
GET /api/tokens
Authorization: Bearer {jwt_token}
```

**响应**
```json
{
  "code": 0,
  "message": "success",
  "data": {
    "items": [
      {
        "id": 789,
        "name": "CI/CD Token",
        "scopes": ["upload", "delete"],
        "created_at": "2024-01-15T00:00:00Z",
        "last_used_at": "2024-01-20T00:00:00Z",
        "expires_at": "2024-12-31T23:59:59Z"
      }
    ]
  }
}
```

**注意**：不返回完整的 token 值。

---

#### 6.4.3 删除 Token

**请求**
```
DELETE /api/tokens/{token_id}
Authorization: Bearer {jwt_token}
```

**响应**
```json
{
  "code": 0,
  "message": "success"
}
```

---

### 6.5 OSTree 仓库访问

#### 6.5.1 访问用户仓库

**请求**
```
GET /repos/{username}
```

**响应** - 流式传输 OSTree 仓库内容

---

## 7. 存储设计

### 7.1 OSTree 仓库架构

每个用户一个独立的 OSTree 仓库（archive-z2 模式）。上传时直接把内容提交到
用户自己的仓库，不再维护全局父仓库，也不再使用 pull-local 复制对象。

#### 7.1.1 用户仓库

**用途**
- 存储该用户上传的应用数据与引用
- 通过 `/repos/{username}` 路由对外提供 OSTree 仓库内容

**位置**
```
/var/lib/linglong-hub/repos/{username}/
```

**引用命名**
```
channel/id/version/arch/module
```

**隔离性**
- 不同用户的应用 ID 互不冲突
- 每个仓库的 refs/summary 只包含自己的应用

### 7.2 应用上传存储流程

```
1. 接收上传的 .tgz / .uab 文件（最大 2G）
   └── 保存到临时目录

2. 解析并验证元数据
   ├── tgz 包：解压后读取根目录的 info.json
   └── uab：用 linglong-tools 读取元信息并解压 bundle，
       检查 layers/ 下只有一条 layers/<id>/<module> 路径，
       直接提交该目录；多于一个目录报错。
       linglong.bundle.sign 解压到该层的
       entries/share/deepin-elf-verify/.elfsign

3. 检查同版本是否已存在
   └── 已存在则直接拒绝，此时还没有任何写入

4. 提交到用户仓库
   └── ostree commit --branch=<channel/id/version/arch/module> --tree=dir=<解压目录>

5. 记录 commit id 到数据库
   └── 失败时补偿删除刚创建的 ref

6. 清理临时文件
```

### 7.3 去重与引用管理

#### 7.3.1 引用冲突处理

每个用户一个仓库，ref 不包含用户名前缀，不同用户之间不会冲突。

#### 7.3.2 定时扫描去重

OSTree 对象以内容哈希命名且内容不可变，因此不同用户仓库中的同名对象内容
必然相同。后台任务定期扫描所有用户仓库的 `objects/` 目录，把同名对象合并成
硬链接，让它们共享同一个 inode：

```
objects/<哈希前2位>/<哈希>.filez

/repos/alice/objects/ab/abcd....filez ──┐
/repos/bob/objects/ab/abcd....filez   ──┴──> 同一个 inode，只占一份磁盘
```

实现要点：

- 按哈希前两位分 256 个桶逐桶扫描，内存中只保留当前桶的对象路径
- 先 link 到临时文件再 rename 覆盖，任意时刻对象都完整可用
- 同名但大小不同的对象视为损坏，跳过并记录日志
- 扫描间隔由 `DEDUP_SCAN_INTERVAL` 控制（默认 10m，<=0 关闭）

#### 7.3.3 存储收益

- 相同内容只占一份磁盘（跨用户、跨版本、跨文件）
- 上传时只写自己的仓库，不需要向其他仓库复制数据
- 删除某个版本时只删除本仓库的目录项，其他仓库共享的数据不会被误删

### 7.4 删除策略

```
1. 从用户仓库删除引用
   └── ostree refs --delete <ref>

2. 刷新 summary
   └── ostree summary -u

3. 删除数据库记录

4. 异步 prune
   └── ostree prune --refs-only --depth=0
   └── 只删本仓库不再被引用的对象目录项，其他仓库的硬链接仍然保留数据
```

### 7.5 部署要求

- 所有用户仓库必须位于同一文件系统，硬链接才能生效
- 去重是最终一致的：扫描执行前，重复内容会各占一份空间

---

## 8. 安全设计

### 8.1 认证与授权

#### 8.1.1 登录态 Cookie 与 Token 鉴权

**用途**
- 用户登录后的会话认证
- API 请求的身份验证

**当前实现**（`handlers.AuthMiddleware`）：

| 凭据 | 来源 | 说明 |
|------|------|------|
| `user_id` Cookie | 登录回调成功后写入 | HttpOnly、`SameSite` 默认、有效期 7 天、每次请求回查用户是否存在（不存在则清除 Cookie） |
| `Authorization: Bearer <token>` | `/api/tokens` 创建 | API Token，用于 ll-builder / ll-cli 等非浏览器客户端 |
| `X-Token: <token>` | 同上 | Token 的 header 别名 |

三种方式按上述顺序依次尝试，任一命中即通过认证。

**注意**
- 早期设计稿里的 JWT 会话（HS256 + 24 小时过期）目前未实现，`JWT_SECRET` 也未使用；登录态就是上面这张表。
- 若要改成 JWT / 服务端 Session，只需替换 `AuthMiddleware` 的凭据解析与登录回调里的 Cookie 写入，不影响 `/auth/{provider}` 与 provider 抽象。

#### 8.1.2 API Token

**用途**
- CI/CD 流程自动化
- CLI 工具操作

**结构**
```
llh_token_{random_64_chars}
```

**安全措施**
- 支持设置过期时间
- 支持权限范围限制
- 每次使用更新 last_used_at

> 待改进：当前 `token_hash` 字段实际存储的是 Token 明文（`internal/auth/oauth2.go` 中已标注 TODO），
> 设计目标是用 SHA-256 哈希存储；改造需要同时迁移已有 Token，暂未在本次登录改造中处理。

#### 8.1.3 权限模型

```
公共资源
├── 浏览应用列表
└── 查看应用详情

登录用户
├── 上传应用
├── 删除自己的应用
├── 创建 Token
├── 管理 Token
└── 访问自己的仓库

Token 权限（可配置）
├── upload: 上传应用
├── delete: 删除应用
└── read: 读取应用信息
```

### 8.2 文件上传安全

#### 8.2.1 文件大小限制
- 最大文件大小：2GB
- Nginx 配置：`client_max_body_size 2G`

#### 8.2.2 文件类型验证
- 仅允许 .tgz、.uab 文件
- 验证文件魔数
- 验证文件扩展名

#### 8.2.3 info.json 验证
- 验证 JSON 格式
- 验证必填字段
- 验证字段类型和格式
- 限制字段长度

#### 8.2.4 路径遍历防护
- 解压时验证文件路径
- 禁止路径中包含 `..`
- 限制解压到指定目录

### 8.3 OSTree 安全

#### 8.3.1 仓库访问控制
- 每个用户一个仓库，通过用户名路径隔离
- 每个用户仓库的 refs/summary 只包含自己的应用
- 去重只共享 objects 目录项，不会把其他用户的对象暴露到本仓库路径下

#### 8.3.2 Commit 验证
- 记录每个 Commit 的创建者
- 验证 Commit 引用的有效性

### 8.4 数据安全

#### 8.4.1 SQL 注入防护
- 使用 GORM 参数化查询
- 使用 GORM/gen 生成的安全代码

#### 8.4.2 XSS 防护
- 输入验证和过滤
- 输出编码

#### 8.4.3 CSRF 防护
- 实现 CSRF Token 机制
- 同源策略验证

### 8.5 敏感信息处理

| 数据类型 | 存储方式 |
|----------|----------|
| 密码 | 不存储（使用 OAuth2 / OIDC 外部认证）|
| GitHub Access Token | 只在登录流程内使用，不落库 |
| OIDC id_token / access token | 只在登录流程内使用，不落库 |
| GitHub / OIDC Client Secret | 环境变量存储，禁止写入仓库 |
| API Token | SHA-256 哈希存储 |
| JWT Secret | 环境变量存储 |

---

## 9. 前端设计

### 9.1 技术选型

```
纯 HTML + CSS + JavaScript
├── 模板系统：Go Template
├── CSS 预处理器：SCSS（可选）
└── 构建：Vite（可选，用于开发和优化）
```

### 9.2 页面结构

#### 9.2.1 首页 (/)

**功能**
- 展示所有应用
- 应用搜索
- 按作者筛选（用户名或昵称）
- 筛选类型（base, runtime, app）
- 分页显示

**布局**
```
┌─────────────────────────────────────────────────────┐
│                    导航栏                            │
├─────────────────────────────────────────────────────┤
│  ┌───────────────────────────────────────────────┐  │
│  │  搜索框        类型下拉框  作者输入框  搜索按钮  │  │
│  └───────────────────────────────────────────────┘  │
├─────────────────────────────────────────────────────┤
│  应用卡片列表（网格布局）                            │
│  ┌──────────────┐  ┌──────────────┐               │
│  │  应用 A       │  │  应用 B       │   ...        │
│  │  图标、名称   │  │  图标、名称   │               │
│  │  描述         │  │  描述         │               │
│  └──────────────┘  └──────────────┘               │
├─────────────────────────────────────────────────────┤
│  分页控件                                            │
└─────────────────────────────────────────────────────┘
```

---

#### 9.2.2 上传页面 (/upload)

**功能**
- 文件选择（拖拽支持）
- 上传进度显示
- 上传成功/失败提示

**布局**
```
┌─────────────────────────────────────────────────────┐
│                    导航栏                            │
├─────────────────────────────────────────────────────┤
│                                                      │
│       ┌─────────────────────────────────────┐       │
│       │                                     │       │
│       │      拖拽文件到此处或点击上传        │       │
│       │                                     │       │
│       │   支持 .tgz / .uab 文件     │       │
│       │                                     │       │
│       └─────────────────────────────────────┘       │
│                                                      │
│              [浏览文件]                               │
│                                                      │
│                   上传说明                           │
├─────────────────────────────────────────────────────┤
│  上传状态                                            │
│  ┌──────────────────────────────────────────────┐  │
│  │  进度条：███████████░░░ 75%                  │  │
│  └──────────────────────────────────────────────┘  │
└─────────────────────────────────────────────────────┘
```

---

#### 9.2.3 Token 管理页面 (/tokens)

**功能**
- 显示现有 Token 列表
- 创建新 Token
- 删除 Token
- 显示 Token 的使用信息

**布局**
```
┌─────────────────────────────────────────────────────┐
│                    导航栏                            │
├─────────────────────────────────────────────────────┤
│  [创建新 Token]                                      │
│                                                      │
│  Token 列表                                          │
│  ┌──────────────────────────────────────────────┐  │
│  │  Token 名称: CI/CD Token                    │  │
│  │  权限: upload, delete                       │  │
│  │  创建时间: 2024-01-15 00:00:00              │  │
│  │  最后使用: 2024-01-20 12:30:00              │  │
│  │  过期时间: 2024-12-31 23:59:59              │  │
│  │  [删除]                                      │  │
│  └──────────────────────────────────────────────┘  │
│  ┌──────────────────────────────────────────────┐  │
│  │  Token 名称: Backup Token                   │  │
│  │  ...                                        │  │
│  └──────────────────────────────────────────────┘  │
└─────────────────────────────────────────────────────┘
```

---

#### 9.2.4 我的应用页面 (/my-apps)

**功能**
- 显示当前用户的所有应用
- 查看应用详情
- 删除应用版本

**布局**
```
┌─────────────────────────────────────────────────────┐
│                    导航栏                            │
├─────────────────────────────────────────────────────┤
│  我的应用数量: 10                                   │
│                                                      │
│  应用列表                                            │
│  ┌──────────────────────────────────────────────┐  │
│  │  应用名称: deepin-foundation                 │  │
│  │  应用 ID: org.deepin.base                   │  │
│  │  描述: deepin base environment.             │  │
│  │  版本数: 5                                   │  │
│  │  [查看详情] [删除版本]                       │  │
│  └──────────────────────────────────────────────┘  │
│  ...                                                │
└─────────────────────────────────────────────────────┘
```

---

### 9.3 组件设计

#### 9.3.1 导航栏组件

```html
<nav class="navbar">
  <div class="nav-brand">Linglong Hub</div>
  <div class="nav-menu">
    <a href="/">首页</a>
    <a href="/upload">上传应用</a>
    <a href="/my-apps">我的应用</a>
    <a href="/tokens">Token 管理</a>
  </div>
  <div class="nav-user">
    <span id="username">Alice</span>
    <a href="/api/auth/logout" id="logout">退出</a>
  </div>
</nav>
```

---

#### 9.3.2 应用卡片组件

```html
<div class="app-card">
  <div class="app-icon">
    <img src="/icons/org.deepin.base.svg" alt="App Icon">
  </div>
  <div class="app-info">
    <h3 class="app-name">deepin-foundation</h3>
    <p class="app-id">org.deepin.base</p>
    <p class="app-description">deepin base environment.</p>
    <div class="app-meta">
      <span class="app-kind">runtime</span>
      <span class="app-owner">by @alice</span>
    </div>
  </div>
</div>
```

---

### 9.4 状态管理

使用简单的全局状态管理：

```javascript
// 状态对象
const state = {
  user: null,
  token: localStorage.getItem('jwt_token'),
  isLoading: false,
  error: null
};

// 更新状态
function setState(newState) {
  Object.assign(state, newState);
  render();
}

// API 请求封装
async function apiRequest(url, options = {}) {
  setState({ isLoading: true, error: null });

  try {
    const response = await fetch(url, {
      ...options,
      headers: {
        'Content-Type': 'application/json',
        'Authorization': `Bearer ${state.token}`,
        ...options.headers
      }
    });

    const data = await response.json();

    if (data.code !== 0) {
      throw new Error(data.message);
    }

    setState({ isLoading: false });
    return data.data;
  } catch (error) {
    setState({ isLoading: false, error: error.message });
    throw error;
  }
}
```

---

### 9.5 交互流程示例

#### 9.5.1 应用上传交互

```javascript
// 文件选择
const fileInput = document.getElementById('file-input');
fileInput.addEventListener('change', async (e) => {
  const file = e.target.files[0];

  if (!file) return;

  // 验证文件大小
  if (file.size > 2 * 1024 * 1024 * 1024) {
    alert('文件大小超过 2GB 限制');
    return;
  }

  // 验证文件类型
  const lowerName = file.name.toLowerCase();
  const supported = ['.tgz', '.uab'];
  if (!supported.some((ext) => lowerName.endsWith(ext))) {
    alert('仅支持 .tgz、.uab 文件');
    return;
  }

  // 创建 FormData
  const formData = new FormData();
  formData.append('file', file);

  // 上传文件
  try {
    const result = await apiRequest('/api/apps/upload', {
      method: 'POST',
      body: formData
    });

    alert('上传成功！');
    updateProgress(100);
  } catch (error) {
    alert(`上传失败: ${error.message}`);
  }
});
```

---

## 10. 部署架构

### 10.1 生产环境部署

```
┌─────────────────────────────────────────────────────────────┐
│                       CDN / 负载均衡                         │
│                      (Cloudflare / ALB)                      │
└────────────────────────┬────────────────────────────────────┘
                         │
                         │ HTTPS (443)
                         │
         ┌───────────────┼───────────────┐
         │               │               │
┌────────┼──────┐ ┌──────┼──────┐ ┌──────┼──────┐
│  Web Server 1 │ │  Web Server 2 │ │  Web Server N │
│  ┌──────────┐ │ │  ┌──────────┐ │ │  ┌──────────┐  │
│  │ Nginx    │ │ │  │ Nginx    │ │ │  │ Nginx    │  │
│  │  (反向代理)│ │ │  │  (反向代理)│ │ │  │  (反向代理)│ │
│  └────┬─────┘ │ │  └────┬─────┘ │ │  └────┬─────┘  │
│       │       │ │       │       │ │       │        │
│       │       │ │       │       │ │       │        │
│  ┌────▼─────┐ │ │  ┌────▼─────┐ │ │  ┌────▼─────┐  │
│  │ Gin App  │ │ │  │ Gin App  │ │ │  │ Gin App  │  │
│  └────┬─────┘ │ │  └────┬─────┘ │ │  └────┬─────┘  │
└───────┼───────┘ └───────┼───────┘ └───────┼───────┘
        │                  │                  │
        └──────────────────┼──────────────────┘
                           │
        ┌──────────────────┼──────────────────┐
        │                  │                  │
┌───────▼────────┐  ┌─────▼────────┐  ┌──────▼────────┐
│  PostgreSQL    │  │  Redis Cache │  │  Shared Volume│
│  (主从复制)     │  │  (可选)      │  │  (OSTree 数据) │
└────────────────┘  └──────────────┘  └───────────────┘
```

### 10.2 组件清单

| 组件 | 数量 | 配置建议 |
|------|------|----------|
| Web Server | 2+ | 2 CPU, 4GB RAM |
| PostgreSQL | 2 (主从) | 4 CPU, 8GB RAM, SSD 100GB |
| Redis | 1 (可选) | 1 CPU, 2GB RAM |
| 共享存储 | 1 | 取决于应用数量，建议 1TB+ |

### 10.3 配置文件示例

#### 10.3.1 Nginx 配置

```nginx
upstream linglong_hub {
    least_conn;
    server 10.0.1.10:8080 weight=5;
    server 10.0.1.11:8080 weight=5;
}

server {
    listen 443 ssl http2;
    server_name hub.linglong.dev;

    ssl_certificate /etc/nginx/ssl/cert.pem;
    ssl_certificate_key /etc/nginx/ssl/key.pem;

    # 静态文件
    location /static/ {
        alias /var/www/linglong-hub/static/;
        expires 30d;
    }

    # API 代理
    location /api/ {
        proxy_pass http://linglong_hub;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        # 上传大文件
        client_max_body_size 2048M;
        client_body_timeout 300s;
        proxy_read_timeout 300s;
    }

    # OAuth / OIDC 回调
    location /auth/ {
        proxy_pass http://linglong_hub;
        proxy_set_header Host $host;
    }

    # OSTree 仓库访问
    location /repos/ {
        proxy_pass http://linglong_hub;
        proxy_set_header Host $host;
    }

    # 前端页面
    location / {
        proxy_pass http://linglong_hub;
        proxy_set_header Host $host;
    }
}
```

---

#### 10.3.2 Docker Compose 配置

```yaml
version: '3.8'

services:
  app:
    build: .
    ports:
      - "8080:8080"
    environment:
      - DATABASE_URL=postgres://user:password@postgres:5432/linglonghub
      - JWT_SECRET=your-secret-key
      # GitHub 登录（可选）：未设置 GITHUB_ENABLED 时，GITHUB_CLIENT_ID 非空即启用
      - GITHUB_ENABLED=${GITHUB_ENABLED:-}
      - GITHUB_CLIENT_ID=${GITHUB_CLIENT_ID:-}
      - GITHUB_CLIENT_SECRET=${GITHUB_CLIENT_SECRET:-}
      - GITHUB_REDIRECT_URI=${GITHUB_REDIRECT_URI:-http://localhost:8080/auth/github/callback}
      # 通用 OIDC 登录（可选）
      - OIDC_ENABLED=${OIDC_ENABLED:-false}
      - OIDC_ISSUER=${OIDC_ISSUER:-}
      - OIDC_CLIENT_ID=${OIDC_CLIENT_ID:-}
      - OIDC_CLIENT_SECRET=${OIDC_CLIENT_SECRET:-}
      - OIDC_REDIRECT_URI=${OIDC_REDIRECT_URI:-http://localhost:8080/auth/oidc/callback}
      - OIDC_DISPLAY_NAME=${OIDC_DISPLAY_NAME:-OIDC}
      - OIDC_SCOPES=${OIDC_SCOPES:-openid,profile,email}
      - OIDC_GROUPS_CLAIM=${OIDC_GROUPS_CLAIM:-groups}
      - OIDC_PKCE=${OIDC_PKCE:-true}
      - OIDC_USE_USERINFO=${OIDC_USE_USERINFO:-true}
      - OSTREE_REPOS_BASE=/data/repos
    volumes:
      - ./data:/data
    depends_on:
      - postgres
    restart: unless-stopped

  postgres:
    image: postgres:15
    environment:
      - POSTGRES_DB=linglonghub
      - POSTGRES_USER=user
      - POSTGRES_PASSWORD=password
    volumes:
      - postgres_data:/var/lib/postgresql/data
    restart: unless-stopped

  nginx:
    image: nginx:alpine
    ports:
      - "80:80"
      - "443:443"
    volumes:
      - ./nginx.conf:/etc/nginx/nginx.conf:ro
      - ./static:/var/www/linglong-hub/static:ro
      - ./ssl:/etc/nginx/ssl:ro
    depends_on:
      - app
    restart: unless-stopped

volumes:
  postgres_data:
```

---

### 10.4 环境变量配置

#### 10.4.1 基础配置

| 环境变量 | 描述 | 必填 |
|----------|------|------|
| `DATABASE_URL` | PostgreSQL 连接字符串 | 是 |
| `DB_LOG_LEVEL` | GORM/SQL 日志级别：`silent`、`error`、`warn`、`info` | 否，默认 `info` |
| `JWT_SECRET` | JWT 签名密钥 | 是 |
| `OSTREE_REPOS_BASE` | 用户 OSTree 仓库基础路径 | 是 |
| `DEDUP_SCAN_INTERVAL` | objects 去重扫描间隔（Go duration，<=0 关闭）| 否，默认 10m |
| `MAX_UPLOAD_SIZE` | 最大上传大小（字节）| 否，默认 2GB |

#### 10.4.2 登录认证配置

GitHub 与通用 OIDC 均可选，但**至少要启用一种**，否则服务启动失败并提示需要设置哪些变量；GitHub 凭据不再强制要求。

| 环境变量 | 描述 | 默认值 / 必填 |
|----------|------|---------------|
| `GITHUB_ENABLED` | 是否启用 GitHub 登录 | 未显式设置时：`GITHUB_CLIENT_ID` 非空即视为启用 |
| `GITHUB_CLIENT_ID` | GitHub OAuth App Client ID | 启用 GitHub 时必填 |
| `GITHUB_CLIENT_SECRET` | GitHub OAuth App Client Secret | 启用 GitHub 时必填 |
| `GITHUB_REDIRECT_URI` | GitHub 回调 URL，必须与 OAuth App 登记的一致 | 默认 `http://localhost:8080/auth/github/callback` |
| `OIDC_ENABLED` | 是否启用通用 OIDC 登录 | 默认 `false` |
| `OIDC_ISSUER` | IdP issuer，用于 discovery（如 `https://gitlab.com`、`https://keycloak.example.com/realms/<realm>`）| 启用 OIDC 时必填；必须为 http(s) 绝对地址，且与 id_token 的 `iss` 一致 |
| `OIDC_CLIENT_ID` | OIDC 应用 Client ID | 启用 OIDC 时必填 |
| `OIDC_CLIENT_SECRET` | OIDC 应用 Client Secret | 启用 OIDC 时必填 |
| `OIDC_REDIRECT_URI` | OIDC 回调 URL，必须与 IdP 应用登记的 Redirect URI 一致 | 默认 `http://localhost:8080/auth/oidc/callback` |
| `OIDC_DISPLAY_NAME` | 登录按钮文案（如 GitLab、Keycloak）| 默认 `OIDC` |
| `OIDC_SCOPES` | 逗号分隔的 scope，必须包含 `openid` | 默认 `openid,profile,email` |
| `OIDC_GROUPS_CLAIM` | 用户组 claim 名称（GitLab 为 groups）| 默认 `groups` |
| `OIDC_PKCE` | 是否使用 PKCE（S256）| 默认 `true` |
| `OIDC_USE_USERINFO` | 是否调用 userinfo 端点补全 claim（groups 等）| 默认 `true` |

> 校验要点：`OIDC_ISSUER` 末尾的 `/` 会自动去掉；`OIDC_SCOPES` 缺少 `openid` 时启动失败；启用 GitHub 却缺少 Client ID/Secret 时启动失败，并提示可设置 `GITHUB_ENABLED=false` 关闭 GitHub。

---

## 11. 性能优化

### 11.1 数据库优化

#### 11.1.1 索引优化
- 为常用查询字段添加索引
- 使用复合索引优化多条件查询
- 定期分析索引使用情况

#### 11.1.2 查询优化
- 使用 GORM 的预加载 (Preload) 避免N+1查询
- 分页查询限制数据量
- 对大结果集使用游标

#### 11.1.3 连接池配置
```go
sqlDB, err := db.DB()
sqlDB.SetMaxIdleConns(10)
sqlDB.SetMaxOpenConns(100)
sqlDB.SetConnMaxLifetime(time.Hour)
```

---

### 11.2 缓存策略

#### 11.2.1 Redis 缓存（可选）

```go
// 缓存应用列表
func GetAppList(page, pageSize int) ([]Application, error) {
    cacheKey := fmt.Sprintf("app_list:%d:%d", page, pageSize)

    // 尝试从缓存获取
    if cached, err := redis.Get(cacheKey); err == nil {
        return parseApplications(cached)
    }

    // 从数据库查询
    apps, err := db.AppList(page, pageSize)
    if err != nil {
        return nil, err
    }

    // 写入缓存（5分钟过期）
    redis.Set(cacheKey, apps, 5*time.Minute)

    return apps, nil
}
```

#### 11.2.2 缓存失效策略
- 上传/删除应用时清除相关缓存
- 设置合理的缓存过期时间
- 使用缓存标签批量清理

---

### 11.3 OSTree 优化

#### 11.3.1 存储优化
- 定时扫描 objects 目录，跨仓库用硬链接共享相同文件
- 使用 archive mode 优化传输效率
- 删除版本后异步 prune 清理孤立对象

#### 11.3.2 上传优化
- 上传时只做一次 commit，不再向其他仓库复制对象
- 版本查重提前到 commit 之前，避免无效写入

---

### 11.4 前端优化

#### 11.4.1 资源优化
- 图片压缩和懒加载
- CSS/JS 压缩和合并
- 启用 HTTP/2

#### 11.4.2 加载优化
- 骨架屏提升用户体验
- 按需加载页面
- 浏览器缓存控制

---

## 12. 监控与运维

### 12.1 日志管理

#### 12.1.1 日志级别
- DEBUG: 开发调试信息
- INFO: 一般运行信息
- WARN: 警告信息
- ERROR: 错误信息

#### 12.1.2 结构化日志 (使用zap)

```go
logger, _ := zap.NewProduction()
logger.Info("User uploaded app",
    zap.String("user", "alice"),
    zap.String("app_id", "org.deepin.base"),
    zap.Int64("size", 413747564),
)
```

#### 12.1.3 日志收集
- 使用 ELK Stack (Elasticsearch, Logstash, Kibana)
- 或使用 Loki + Grafana

---

### 12.2 指标监控

#### 12.2.1 应用指标

| 指标 | 描述 |
|------|------|
| 请求总数 (request_total) | API 请求总数 |
| 响应时间 (response_time) | 请求响应时间 |
| 错误率 (error_rate) | 错误请求比例 |
| 上传成功率 (upload_success_rate) | 应用上传成功率 |
| 存储使用量 (storage_used) | OSTree 存储使用量 |

#### 12.2.2 系统指标

| 指标 | 描述 |
|------|------|
| CPU 使用率 | CPU 占用情况 |
| 内存使用率 | 内存占用情况 |
| 磁盘使用率 | 磁盘空间使用情况 |
| 数据库连接数 | 数据库活跃连接 |

#### 12.2.3 Prometheus + Grafana

```go
// 添加 Prometheus 指标
var (
    requestDuration = prometheus.NewHistogramVec(
        prometheus.HistogramOpts{
            Name: "http_request_duration_seconds",
            Help: "HTTP request duration in seconds",
        },
        []string{"method", "path", "status"},
    )
)

// 中间件记录指标
func MetricsMiddleware(c *gin.Context) {
    start := time.Now()
    c.Next()
    duration := time.Since(start).Seconds()

    requestDuration.WithLabelValues(
        c.Request.Method,
        c.FullPath(),
        strconv.Itoa(c.Writer.Status()),
    ).Observe(duration)
}
```

---

### 12.3 告警配置

#### 12.3.1 告警规则

| 告警 | 条件 | 级别 |
|------|------|------|
| 高错误率 | error_rate > 5% (5分钟) | 严重 |
| 响应时间慢 | response_time_p99 > 5s (5分钟) | 警告 |
| 磁盘空间不足 | disk_usage > 80% | 警告 |
| 数据库连接池满 | db_connections / pool_size > 0.9 | 严重 |

#### 12.3.2 告警通知
- 邮件通知
- 钉钉/企业微信
- PagerDuty（可选）

---

### 12.4 健康检查

#### 12.4.1 健康检查接口

```go
func HealthCheckHandler(c *gin.Context) {
    checks := map[string]interface{}{
        "database": checkDatabase(),
        "ostree_global": checkOSTree("/var/lib/linglong-hub/global"),
        "disk_space": checkDiskSpace(),
    }

    allHealthy := true
    for _, status := range checks {
        if !status.(bool) {
            allHealthy = false
            break
        }
    }

    if allHealthy {
        c.JSON(200, gin.H{"status": "healthy", "checks": checks})
    } else {
        c.JSON(503, gin.H{"status": "unhealthy", "checks": checks})
    }
}
```

#### 12.4.2 探针配置

```yaml
livenessProbe:
  httpGet:
    path: /health
    port: 8080
  initialDelaySeconds: 10
  periodSeconds: 5

readinessProbe:
  httpGet:
    path: /health
    port: 8080
  initialDelaySeconds: 5
  periodSeconds: 5
```

---

## 13. 测试策略

### 13.1 单元测试

#### 13.1.1 后端单元测试

```go
func TestAppUpload(t *testing.T) {
    // 准备测试数据
    testFile := createTestTarFile()

    // 调用上传函数
    result, err := UploadApplication(testFile)

    // 验证结果
    assert.NoError(t, err)
    assert.Equal(t, "org.deepin.base", result.ID)
    assert.Equal(t, "23.1.0.3", result.Version)
}
```

#### 13.1.2 前端单元测试（Jest）

```javascript
describe('AppUpload', () => {
  it('should validate file size', () => {
    const smallFile = new File([''], 'small.tgz', { size: 1024 });
    const largeFile = new File(['x'.repeat(3*1024*1024*1024)], 'large.tgz');

    expect(validateFileSize(smallFile)).toBe(true);
    expect(validateFileSize(largeFile)).toBe(false);
  });
});
```

---

### 13.2 集成测试

#### 13.2.1 API 集成测试

```go
func TestUploadIntegration(t *testing.T) {
    // 启动测试服务器
    router := setupRouter()
    ts := httptest.NewServer(router)
    defer ts.Close()

    // 准备 JWT Token
    token := generateTestToken()

    // 构造请求
    file := createTestTarFile()
    req := newUploadRequest(ts.URL+"/api/apps/upload", token, file)

    // 发送请求
    client := &http.Client{}
    resp, err := client.Do(req)

    // 验证响应
    assert.NoError(t, err)
    assert.Equal(t, 200, resp.StatusCode)
}
```

---

### 13.3 端到端测试（可选）

使用 Playwright 或 Cypress 进行 E2E 测试：

```javascript
test('upload application flow', async ({ page }) => {
  // 登录：登录按钮由 /api/auth/providers 动态渲染，按 provider 选择
  await page.goto('/login');
  await page.click('a[href="/auth/github"]');

  // 导航到上传页面
  await page.goto('/upload');

  // 上传文件
  await page.setInputFiles('input[type="file"]', './fixtures/test-app.tgz');

  // 验证成功消息
  await expect(page.locator('.success-message')).toBeVisible();
});
```

---

## 14. 未来扩展

### 14.1 功能扩展

- [ ] 多架构支持（ARM, RISC-V）
- [ ] 私有仓库
- [ ] 应用评分和评论
- [ ] Webhook 支持
- [ ] CLI 工具
- [ ] 应用模板
- [ ] 依赖分析
- [ ] 安全扫描集成

### 14.2 技术优化

- [ ] 引入消息队列（RabbitMQ/Kafka）
- [ ] 文件分片上传支持
- [ ] CDN 加速
- [ ] 容器化部署增强
- [ ] 引入 GraphQL API

---

## 15. 附录

### 15.1 术语表

| 术语 | 描述 |
|------|------|
| OSTree | Git 风格的对象存储系统，用于存储和分发操作系统文件系统 |
| Ref | OSTree 中的引用，指向某个提交 |
| Commit | OSTree 中的提交，包含文件系统的完整状态 |
| Archive Mode | OSTree 仓库的一种模式，优化了传输效率 |
| Pull-local | OSTree 命令，用于在本地仓库间复制提交 |
| Tar.xz | 使用 LZMA 压缩的 tar 归档文件 |
| OAuth2 | 开放授权协议，用于第三方应用认证 |
| OIDC | OpenID Connect，构建在 OAuth2 之上的身份认证层，提供 id_token 与发现机制 |
| IdP | Identity Provider，身份提供方（GitHub、GitLab、Keycloak、Dex 等） |
| Discovery | 通过 `<issuer>/.well-known/openid-configuration` 自动获取 IdP 的端点与 issuer 信息 |
| id_token | OIDC 返回的 JWT，包含用户身份 claim，需要用 JWKS 验签 |
| PKCE | Proof Key for Code Exchange，防止授权码被拦截的扩展（S256） |
| Subject | 提供方内稳定且不可变的用户 ID（OIDC 的 `sub`、GitHub 的数字 ID） |
| JWT | JSON Web Token，安全的身份认证令牌 |

---

### 15.2 参考资料

- [Gin Framework](https://gin-gonic.com/)
- [GORM](https://gorm.io/)
- [OSTree Documentation](https://ostree.readthedocs.io/)
- [GitHub OAuth Apps](https://docs.github.com/en/developers/apps/building-oauth-apps)
- [OpenID Connect Core 1.0](https://openid.net/specs/openid-connect-core-1_0.html)
- [GitLab as OpenID Connect identity provider](https://docs.gitlab.com/ee/integration/openid_connect_provider.html)
- [Keycloak Documentation](https://www.keycloak.org/documentation)
- [Dex Documentation](https://dexidp.io/docs/)
- [Linglong Project](https://github.com/deepin-linglong/)

---

### 15.3 版本历史

| 版本 | 日期 | 描述 |
|------|------|------|
| 1.0 | 2024-01-15 | 初始架构设计文档 |
| 1.1 | 2026-11-30 | 认证升级为可插拔登录提供方：GitHub OAuth2（可选）+ 通用 OIDC（可选）；路由改为 `/auth/{provider}`，新增 `GET /api/auth/providers`；users 表新增 provider/subject/email 与 `(provider, subject)` 唯一索引；环境变量新增 `GITHUB_ENABLED` 与完整 `OIDC_*` |

---

**文档结束**
