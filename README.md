# Linglong Hub

一个类似于 Docker Hub 的玲珑应用分发平台，允许开发者登录后上传玲珑应用的 tar 文件，应用会在首页展示并支持筛选搜索。

## 功能特性

- **用户认证**：支持 GitHub OAuth2 登录
- **应用管理**：支持应用上传、删除、多版本共存
- **应用展示**：首页展示所有应用，支持筛选和搜索
- **Token 管理**：为 CI/CD 流程提供自动化操作支持
- **存储优化**：使用 ostree 仓库实现存储共享和高效管理

## 技术栈

### 后端
- 语言：Go 1.21+
- Web 框架：Gin
- ORM：GORM
- 数据库：PostgreSQL 15+ / SQLite 3
- 认证：GitHub OAuth2
- 存储：OSTree

### 前端
- 纯 HTML + CSS + JavaScript
- Go Template 模板引擎

## 快速开始

### 前置要求

- Go 1.21+
- PostgreSQL 15+ 或 SQLite 3
- OSTree（可选，用于实际应用存储）

### 安装步骤

1. 克隆仓库
```bash
git clone https://github.com/wrj97/linglong-hub.git
cd linglong-hub
```

2. 安装依赖
```bash
go mod download
```

3. 配置环境变量

复制 `.env.example` 到 `.env` 并编辑：

```bash
cp .env.example .env
```

编辑 `.env` 文件，设置以下关键配置：

**使用 SQLite（推荐用于开发和测试）**
```env
# 数据库配置（SQLite）
DATABASE_URL=./data/linglonghub.db

# GitHub OAuth 配置
GITHUB_CLIENT_ID=your_github_client_id
GITHUB_CLIENT_SECRET=your_github_client_secret

# OSTree 配置
OSTREE_GLOBAL_REPO=/var/lib/linglong-hub/global
OSTREE_REPOS_BASE=/var/lib/linglong-hub/repos
```

**使用 PostgreSQL（推荐用于生产环境）**
```env
# 数据库配置（PostgreSQL）
DATABASE_URL=postgres://user:password@localhost:5432/linglonghub?sslmode=disable

# GitHub OAuth 配置
GITHUB_CLIENT_ID=your_github_client_id
GITHUB_CLIENT_SECRET=your_github_client_secret

# OSTree 配置
OSTREE_GLOBAL_REPO=/var/lib/linglong-hub/global
OSTREE_REPOS_BASE=/var/lib/linglong-hub/repos
```

4. 创建数据目录
```bash
mkdir -p data
```

5. 初始化OSTree仓库（可选，用于实际应用存储）

```bash
sudo mkdir -p /var/lib/linglong-hub/global
sudo mkdir -p /var/lib/linglong-hub/repos
sudo chown -R $USER:$USER /var/lib/linglong-hub

ostree init --repo=/var/lib/linglong-hub/global --mode=archive-z2
```

6. 启动服务器

```bash
go run cmd/server/main.go
```

服务器将在 `http://localhost:8080` 启动。

### 使用 Docker Compose

```bash
docker-compose up -d
```

## API 文档

详细的 API 文档请查看 [architecture.md](./architecture.md)。

### 主要接口

| 接口 | 方法 | 描述 |
|------|------|------|
| `/auth/github` | GET | GitHub OAuth2 授权 |
| `/api/apps/upload` | POST | 上传应用 |
| `/api/apps` | GET | 获取应用列表 |
| `/api/apps/:id` | GET | 获取应用详情 |
| `/api/apps/:id/versions/:version_id` | DELETE | 删除应用版本 |
| `/api/tokens` | POST | 创建 Token |
| `/api/tokens` | GET | 获取 Token 列表 |
| `/api/tokens/:id` | DELETE | 删除 Token |

## 项目结构

```
linglong-hub/
├── cmd/
│   └── server/          # 应用入口
├── internal/
│   ├── app/            # 应用管理
│   ├── auth/           # 认证模块
│   ├── config/         # 配置管理
│   ├── database/       # 数据库操作
│   ├── model/          # 数据模型
│   ├── ostree/         # OSTree 操作
│   └── server/         # HTTP 服务器
├── static/             # 静态文件
├── templates/          # HTML 模板
├── docs.md             # 需求文档
├── architecture.md     # 架构设计文档
├── AGENTS.md           # AI Agent 规范
└── README.md           # 本文件
```

## 开发

### 运行测试

```bash
go test ./...
```

### 代码规范

遵循 [Go Code Review Comments](https://github.com/golang/go/wiki/CodeReviewComments) 和 [Effective Go](https://golang.org/doc/effective_go)。

## 贡献

欢迎提交 Issue 和 Pull Request！

## 许可证

MIT License
