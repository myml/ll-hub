# Linglong Hub 架构设计文档

## 1. 系统概述

### 1.1 项目简介

Linglong Hub 是一个类似于 Docker Hub 的玲珑应用分发平台，允许开发者登录后上传玲珑应用的 tar 文件，应用会在首页展示并支持筛选搜索。系统支持多版本应用管理，提供 OAuth2 登录认证和 Token 管理功能。

### 1.2 核心特性

- **用户认证**：支持 GitHub OAuth2 登录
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
| OAuth2 | go-oauth2/oauth2 | v4.13+ |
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
│  │  │             - 仓库管理                               │  │   │
│  │  │             - 提交管理                               │  │   │
│  │  │             - 硬链接复制                             │  │   │
│  │  └─────────────────────────────────────────────────────┘  │   │
│  └────────────────────────────┬───────────────────────────────┘   │
└───────────────────────────────┼───────────────────────────────────┘
                                │
┌───────────────────────────────┼───────────────────────────────────┐
│              数据持久层         │                                   │
│  ┌──────────────┐  ┌──────────────┐  ┌───────────────────────┐   │
│  │  PostgreSQL  │  │ Global OSTree│  │  Dev OSTree 仓库群    │   │
│  │   数据库      │  │   仓库       │  │                       │   │
│  │              │  │              │  │  /repos/username1     │   │
│  │ - 用户表      │  │ - 共享存储   │  │  /repos/username2     │   │
│  │ - 应用表      │  │ - 全局引用   │  │  /repos/username3     │   │
│  │ - 版本表      │  │              │  │  ...                  │   │
│  │ - Token 表    │  │              │  │                       │   │
│  └──────────────┘  └──────────────┘  └───────────────────────┘   │
└───────────────────────────────────────────────────────────────────┘

┌───────────────────────────────────────────────────────────────────┐
│                       外部服务集成                                  │
│  ┌─────────────────┐  ┌─────────────────┐                         │
│  │  GitHub OAuth   │  │  GitHub API     │                         │
│  │                 │  │                 │                         │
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
- GitHub OAuth2 登录流程
- JWT Token 生成与验证
- 用户信息管理
- 会话管理

#### 核心接口

| 接口 | 方法 | 路径 | 描述 |
|------|------|------|------|
| OAuth 授权重定向 | GET | `/auth/github` | 重定向到 GitHub OAuth 授权页 |
| OAuth 回调处理 | GET | `/auth/github/callback` | 处理 GitHub 回调，完成登录 |
| 用户信息获取 | GET | `/api/user/info` | 获取当前登录用户信息 |
| 登出 | POST | `/api/auth/logout` | 用户登出，清除 Token |

#### GitHub OAuth2 登录流程

```
用户                    前端页面                 后端服务                GitHub
 │                       │                        │                      │
 │  1.点击登录           │                        │                      │
 ├─────────────────────>│                        │                      │
 │                       │                        │                      │
 │                       │  2.请求OAuth URL       │                      │
 │                       ├──────────────────────>│                      │
 │                       │                        │                      │
 │                       │                        │  3.重定向到授权页    │
 │                       │                        ├────────────────────>│
 │                       │                        │                      │
 │  4.授权成功           │                        │                      │
 ├<─────────────────────┼<───────────────────────┼<─────────────────────┤
 │                       │                        │                      │
 │  5.携带 code 回调     │                        │                      │
 ├─────────────────────>│                        │                      │
 │                       │                        │                      │
 │                       │  6.发送 code           │                      │
 │                       ├──────────────────────>│                      │
 │                       │                        │                      │
 │                       │                        │  7.用 code 换token   │
 │                       │                        ├────────────────────>│
 │                       │                        │                      │
 │                       │                        │  8.获取用户信息      │
 │                       │                        ├────────────────────>│
 │                       │                        │                      │
 │                       │  9.返回 JWT Token      │                      │
 │                       ├<──────────────────────┤                      │
 │                       │                        │                      │
 │  10.存储 Token         │                        │                      │
 ├<─────────────────────┤                        │                      │
```

#### 用户名处理规则
- 首次登录时，使用 GitHub 用户名作为系统用户名
- 用户名作为唯一标识符
- GitHub 用户名变更不影响系统用户名
- 不同 GitHub 账户的用户名重复时，返回错误提示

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
| 上传应用 | POST | `/api/apps/upload` | 上传 tar.xz 应用文件 |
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
 │                       │  2.上传 tar.xz 文件      │                      │
 │                       ├────────────────────────>│                      │
 │                       │                          │                      │
 │                       │                          │  3.解压文件          │
 │                       │                          │                      │
 │                       │                          │  4.提取 info.json    │
 │                       │                          │                      │
 │                       │                          │  5.解析元数据        │
 │                       │                          │                      │
 │                       │                          │  6.推送到全局仓库    │
 │                       │                          ├─────────────────────>│
 │                       │                          │                      │
 │                       │                          │  7.获取 Commit ID    │
 │                       │                          ├<─────────────────────┤
 │                       │                          │                      │
 │                       │                          │  8.pull-local 复制   │
 │                       │                          ├─────────────────────>│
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
 │                       │                          │  3.从 dev 仓库删除   │
 │                       │                          ├─────────────────────>│
 │                       │                          │                      │
 │                       │                          │  4.从 global 仓库删除│
 │                       │                          ├─────────────────────>│
 │                       │                          │                      │
 │                       │                          │  5.软删除数据库记录  │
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
- 管理 Global OSTree 仓库
- 管理用户 Dev OSTree 仓库
- 执行 pull-local 操作（硬链接）
- 管理引用 (ref)

#### OSTree 仓库结构

```
/var/lib/linglong-hub/
├── global/                    # Global OSTree 仓库
│   └── .ostree/               # OSTree 仓库目录
│       ├── repo/              # 仓库元数据
│       ├── objects/           # 对象存储
│       └── refs/              # 引用存储
│           └── heads/
│               └── username1/
│               └── username2/
│               └── ...
└── repos/                     # 用户 Dev OSTree 仓库目录
    ├── username1/
    │   └── .ostree/
    │       ├── repo/
    │       ├── objects/
    │       └── refs/
    │           └── heads/
    ├── username2/
    └── ...
```

#### 引用命名规范

##### Global OSTree 引用格式
```
username/channel/id/version/arch/module
```

示例：
```
alice/main/org.deepin.base/23.1.0.3/x86_64/binary
```

##### Dev OSTree 引用格式
```
channel/id/version/arch/module
```

示例：
```
main/org.deepin.base/23.1.0.3/x86_64/binary
```

---

## 5. 数据库设计

### 5.1 ER 图

```
┌─────────────────┐       ┌─────────────────┐       ┌─────────────────┐
│     users       │       │  applications   │       │   app_versions  │
├─────────────────┤       ├─────────────────┤       ├─────────────────┤
│ id (PK)         │◄──────│ id (PK)         │◄──────│ id (PK)         │
│ github_id       │       │ user_id (FK)    │       │ app_id (FK)     │
│ username        │       │ name            │       │ version         │
│ nickname        │       │ id              │       │ channel         │
│ avatar_url      │       │ description     │       │ arch            │
│ created_at      │       │ kind            │       │ module          │
│ updated_at      │       │ base            │       │ commit_id       │
│ deleted_at      │       │ created_at      │       │ size            │
└─────────────────┘       │ updated_at      │       │ ref_global      │
                          │ deleted_at      │       │ ref_dev         │
                          └─────────────────┘       │ created_at      │
                                                    │ uploaded_at     │
                                                    │ deleted_at      │
                                                    └─────────────────┘
┌─────────────────┐
│   tokens        │
├─────────────────┤       ┌─────────────────┐
│ id (PK)         │       │ user_sessions   │
│ user_id (FK)    │───┐   ├─────────────────┤
│ token_hash      │   │   │ id (PK)         │
│ name            │   │   │ user_id (FK)    │
│ scopes          │   │   │ jwt_token       │
│ expires_at      │   │   │ expires_at      │
│ last_used_at    │   │   │ created_at      │
│ created_at      │   │   │ last_used_at    │
│ deleted_at      │   └───│ deleted_at      │
└─────────────────┘       └─────────────────┘
```

### 5.2 表结构定义

#### 5.2.1 users 表

| 字段名 | 类型 | 约束 | 描述 |
|--------|------|------|------|
| id | BIGINT | PRIMARY KEY, AUTO_INCREMENT | 用户唯一标识 |
| github_id | VARCHAR(64) | UNIQUE, NOT NULL | GitHub 用户 ID |
| username | VARCHAR(64) | UNIQUE, NOT NULL, INDEX | 用户名（唯一标识） |
| nickname | VARCHAR(128) | NOT NULL | 昵称 |
| avatar_url | VARCHAR(512) | NULL | 头像 URL |
| created_at | TIMESTAMP | NOT NULL, DEFAULT CURRENT_TIMESTAMP | 创建时间 |
| updated_at | TIMESTAMP | NOT NULL, DEFAULT CURRENT_TIMESTAMP ON UPDATE | 更新时间 |
| deleted_at | TIMESTAMP | NULL, INDEX | 软删除时间 |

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
| deleted_at | TIMESTAMP | NULL, INDEX | 软删除时间 |

**索引：**
- `idx_user_id`: `(user_id)`
- `idx_name`: `(name)`
- `idx_id_str`: `(id_str)`
- `idx_user_deleted`: `(user_id, deleted_at)`

#### 5.2.3 app_versions 表

| 字段名 | 类型 | 约束 | 描述 |
|--------|------|------|------|
| id | BIGINT | PRIMARY KEY, AUTO_INCREMENT | 版本唯一标识 |
| app_id | BIGINT | NOT NULL, FK → applications.id | 所属应用 ID |
| version | VARCHAR(64) | NOT NULL, INDEX | 版本号 |
| channel | VARCHAR(32) | NOT NULL, INDEX | 通道（如 main, stable）|
| arch | VARCHAR(32) | NOT NULL | 架构（如 x86_64）|
| module | VARCHAR(32) | NOT NULL | 模块（如 binary）|
| commit_id | VARCHAR(64) | NOT NULL | OSTree Commit ID |
| size | BIGINT | NOT NULL | 文件大小（字节）|
| ref_global | VARCHAR(512) | NOT NULL | Global 仓库引用路径 |
| ref_dev | VARCHAR(512) | NOT NULL | Dev 仓库引用路径 |
| created_at | TIMESTAMP | NOT NULL, DEFAULT CURRENT_TIMESTAMP | 创建时间 |
| uploaded_at | TIMESTAMP | NOT NULL, DEFAULT CURRENT_TIMESTAMP | 上传时间 |
| deleted_at | TIMESTAMP | NULL, INDEX | 软删除时间 |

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
| deleted_at | TIMESTAMP | NULL, INDEX | 软删除时间 |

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
| deleted_at | TIMESTAMP | NULL, INDEX | 软删除时间 |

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
| 20003 | OAuth 授权失败 |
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

#### 6.2.1 GitHub OAuth2 授权

**请求**
```
GET /auth/github
```

**响应** - 重定向到 GitHub OAuth 授权页

---

#### 6.2.2 GitHub OAuth2 回调

**请求**
```
GET /auth/github/callback?code={code}&state={state}
```

**响应** - 重定向到前端页面并携带 Token

```
Status: 302 Found
Location: https://frontend.example.com/auth/callback?token={jwt_token}
```

---

#### 6.2.3 获取当前用户信息

**请求**
```
GET /api/user/info
Authorization: Bearer {jwt_token}
```

**响应**
```json
{
  "code": 0,
  "message": "success",
  "data": {
    "id": 1,
    "username": "alice",
    "nickname": "Alice Developer",
    "avatar_url": "https://github.com/alice.png",
    "created_at": "2024-01-01T00:00:00Z"
  }
}
```

---

#### 6.2.4 登出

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

file: <tar.xz 文件>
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
GET /api/apps?page=1&page_size=20&channel=main&kind=runtime&q=deepin
```

**查询参数**
| 参数 | 类型 | 必填 | 描述 |
|------|------|------|------|
| page | INT | 否 | 页码，默认 1 |
| page_size | INT | 否 | 每页数量，默认 20，最大 100 |
| channel | STRING | 否 | 筛选通道（main, stable 等）|
| kind | STRING | 否 | 筛选类型（runtime, app 等）|
| q | STRING | 否 | 搜索关键词（搜索 name 或 description）|
| user | STRING | 否 | 筛选用户名 |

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
        "latest_version": {
          "version": "23.1.0.3",
          "channel": "main",
          "arch": "x86_64",
          "size": 413747564
        },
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

#### 6.5.1 访问用户 Dev 仓库

**请求**
```
GET /repos/{username}
```

**响应** - 流式传输 OSTree 仓库内容

---

## 7. 存储设计

### 7.1 OSTree 仓库架构

OSTree 使用 archive mode 仓库模式，支持存储共享和高效传输。

#### 7.1.1 Global OSTree 仓库

**用途**
- 存储所有应用的实际文件数据
- 所有用户的 app 都存储在同一位置
- 通过硬链接技术实现存储共享

**位置**
```
/var/lib/linglong-hub/global/.ostree/
```

**引用命名**
```
username/channel/id/version/arch/module
```

**优势**
- 存储空间优化：相同文件只需存储一次
- 快速传输：pull-local 使用硬链接，几乎零复制

#### 7.1.2 Dev OSTree 仓库

**用途**
- 为每个用户创建独立的个人仓库
- 用户通过 `/repos/username` 路由访问
- 存储用户自己的应用引用

**位置**
```
/var/lib/linglong-hub/repos/{username}/.ostree/
```

**引用命名**
```
channel/id/version/arch/module
```

### 7.2 应用上传存储流程

```
1. 接收上传的 tar.xz 文件（最大 2G）
   └── 保存到临时目录：/tmp/uploads/{timestamp}.tar.xz

2. 解压 tar.xz 文件
   └── 解压到临时目录：/tmp/uploads/{timestamp}/

3. 提取并验证 info.json
   └── 读取元数据，验证格式和必填字段

4. 生成引用路径
   └── Global Ref: username/channel/id/version/arch/module
   └── Dev Ref: channel/id/version/arch/module

5. 推送到 Global OSTree 仓库
   └── ostree --repo=/var/lib/linglong-hub/global commit

6. 获取 Commit ID
   └── 记录用于后续引用

7. Pull-local 到 Dev OSTree 仓库
   └── ostree --repo=/dev/repo pull-local /global/repo <commit>

8. 清理临时文件
   └── 删除上传的 tar.xz 和解压后的内容
```

### 7.3 引用管理策略

#### 7.3.1 引用冲突处理

在 Global OSTree 中，引用包含用户名前缀，避免不同用户上传相同应用时的冲突：

```
用户 alice 上传：main/org.deepin.base/23.1.0.3/x86_64/binary
→ Global Ref: alice/main/org.deepin.base/23.1.0.3/x86_64/binary

用户 bob 上传：main/org.deepin.base/23.1.0.3/x86_64/binary
→ Global Ref: bob/main/org.deepin.base/23.1.0.3/x86_64/binary
```

#### 7.3.2 存储去重

如果两个应用中的文件内容相同，OSTree 会自动使用相同的对象存储，实现存储去重：

```
Global OSTree
├── objects/
│   ├── 00/ (文件A的哈希对象)
│   │   └── a1b2c3d4e5...
│   ├── 01/
│   └── ...
```

#### 7.3.3 硬链接复制

使用 `pull-local` 操作时，OSTree 创建硬链接而非复制文件：

```bash
ostree --repo=/repos/alice pull-local /var/lib/linglong-hub/global <commit>
```

这样能实现：
- 零复制开销
- 瞬间完成复制
- 磁盘空间共享

### 7.4 删除策略

删除应用版本时：

```
1. 从 Dev OSTree 删除引用
   └── ostree --repo=/repos/alice refs --delete <dev_ref>

2. 从 Global OSTree 删除引用
   └── ostree --repo=/var/lib/linglong-hub/global refs --delete <global_ref>

3. 更新数据库（软删除）
   └── SET deleted_at = NOW() WHERE id = ?

4. 孤立对象清理（异步任务）
   └── ostree prune --refs-only --depth=0
```

---

## 8. 安全设计

### 8.1 认证与授权

#### 8.1.1 JWT Token

**用途**
- 用户登录后的会话认证
- API 请求的身份验证

**结构**
```json
{
  "iss": "linglong-hub",
  "sub": "user_id",
  "username": "alice",
  "exp": 1704067200,
  "iat": 1703980800,
  "jti": "unique_token_id"
}
```

**配置**
- 签名算法：HS256
- 过期时间：24 小时（可配置）
- 存储方式：HttpOnly Cookie

#### 8.1.2 API Token

**用途**
- CI/CD 流程自动化
- CLI 工具操作

**结构**
```
llh_token_{random_64_chars}
```

**安全措施**
- 存储时使用 SHA-256 哈希
- 支持设置过期时间
- 支持权限范围限制
- 每次使用更新 last_used_at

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
└── 访问自己的 Dev 仓库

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
- 仅允许 tar.xz 文件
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
- Dev 仓库通过用户名路径隔离
- 每个用户只能访问自己的仓库
- Global 仓库不对外暴露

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
| 密码 | 不存储（使用 OAuth2）|
| GitHub Access Token | 加密存储（可选）|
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
- 筛选通道（main, stable 等）
- 筛选类型（runtime, app 等）
- 分页显示

**布局**
```
┌─────────────────────────────────────────────────────┐
│                    导航栏                            │
├─────────────────────────────────────────────────────┤
│  ┌───────────────────────────────────────────────┐  │
│  │  搜索框                            筛选下拉框   │  │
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
│       │         支持 .tar.xz 文件            │       │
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
  if (!file.name.endsWith('.tar.xz')) {
    alert('仅支持 .tar.xz 文件');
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

    # OAuth 回调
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
      - GITHUB_CLIENT_ID=your-client-id
      - GITHUB_CLIENT_SECRET=your-client-secret
      - OSTREE_GLOBAL_REPO=/data/global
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

| 环境变量 | 描述 | 必填 |
|----------|------|------|
| `DATABASE_URL` | PostgreSQL 连接字符串 | 是 |
| `JWT_SECRET` | JWT 签名密钥 | 是 |
| `GITHUB_CLIENT_ID` | GitHub OAuth Client ID | 是 |
| `GITHUB_CLIENT_SECRET` | GitHub OAuth Client Secret | 是 |
| `GITHUB_REDIRECT_URI` | OAuth 回调 URL | 是 |
| `OSTREE_GLOBAL_REPO` | Global OSTree 仓库路径 | 是 |
| `OSTREE_REPOS_BASE` | Dev OSTree 仓库基础路径 | 是 |
| `MAX_UPLOAD_SIZE` | 最大上传大小（字节）| 否，默认 2GB |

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
- OSTree 自动去重相同文件
- 使用 archive mode 优化传输效率
- 定期清理孤立对象

#### 11.3.2 传输优化
- 使用 pull-local 实现硬链接复制
- 批量操作减少系统调用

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
    const smallFile = new File([''], 'small.tar.xz', { size: 1024 });
    const largeFile = new File(['x'.repeat(3*1024*1024*1024)], 'large.tar.xz');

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
  // 登录
  await page.goto('/login');
  await page.click('button[github-login]');

  // 导航到上传页面
  await page.goto('/upload');

  // 上传文件
  await page.setInputFiles('input[type="file"]', './fixtures/test-app.tar.xz');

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
| JWT | JSON Web Token，安全的身份认证令牌 |
| Soft Delete | 软删除，通过标记删除而非物理删除 |

---

### 15.2 参考资料

- [Gin Framework](https://gin-gonic.com/)
- [GORM](https://gorm.io/)
- [OSTree Documentation](https://ostree.readthedocs.io/)
- [GitHub OAuth Apps](https://docs.github.com/en/developers/apps/building-oauth-apps)
- [Linglong Project](https://github.com/deepin-linglong/)

---

### 15.3 版本历史

| 版本 | 日期 | 描述 |
|------|------|------|
| 1.0 | 2024-01-15 | 初始架构设计文档 |

---

**文档结束**
