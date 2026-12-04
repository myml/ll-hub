package server

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wrj97/linglong-hub/internal/auth"
	"github.com/wrj97/linglong-hub/internal/config"
	"github.com/wrj97/linglong-hub/internal/database"
	"github.com/wrj97/linglong-hub/internal/handlers"
	"github.com/wrj97/linglong-hub/internal/ostree"
	"github.com/wrj97/linglong-hub/internal/sign"
)

// Server HTTP 服务器
type Server struct {
	cfg    *config.Config
	r      *gin.Engine
	srv    *http.Server
	h      *handlers.Handlers
	ostree *ostree.Manager
	sign   *sign.Manager
	ctx    context.Context
	cancel context.CancelFunc
}

// New 创建新的服务器实例
func New(cfg *config.Config) *Server {
	// 设置 Gin 模式
	if cfg.Server.Mode == "release" {
		gin.SetMode(gin.ReleaseMode)
	}

	// 创建 Gin 路由
	r := gin.Default()

	// 初始化数据库
	if err := database.Init(&cfg.Database); err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}

	// 初始化签名管理器（ostree 需要编译 ed25519 支持才能签名，可通过环境变量关闭）
	var signManager *sign.Manager
	if cfg.OSTree.SignEnabled {
		signManager = sign.NewManager(cfg.OSTree.SignKeyPath)
		if err := signManager.InitOrLoad(); err != nil {
			log.Fatalf("Failed to initialize sign manager: %v", err)
		}
	} else {
		log.Println("OSTree 签名已禁用（OSTREE_SIGN_ENABLED=false）")
	}

	// 初始化 OSTree 管理器（每个用户一个仓库，不再有全局父仓库）
	ostreeManager := ostree.NewManager(cfg.OSTree.ReposBase, cfg.OSTree.CollectionID, signManager)

	// 初始化登录提供方（GitHub / 通用 OIDC）
	if err := auth.InitProviders(cfg); err != nil {
		log.Fatalf("Failed to initialize login providers: %v", err)
	}

	// 初始化 handlers
	h := handlers.New(ostreeManager, signManager, cfg.Upload.TempDir, cfg.Upload.MaxSize, cfg.Upload.AllowedTypes)

	// 创建服务器实例
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{
		cfg:    cfg,
		r:      r,
		h:      h,
		ostree: ostreeManager,
		sign:   signManager,
		ctx:    ctx,
		cancel: cancel,
	}

	// 设置路由
	s.setupRoutes()

	// 配置 HTTP 服务器
	s.srv = &http.Server{
		Addr:           fmt.Sprintf("%s:%d", cfg.Server.Host, cfg.Server.Port),
		Handler:        r,
		ReadTimeout:    30 * time.Second,
		WriteTimeout:   30 * time.Second,
		MaxHeaderBytes: 1 << 20, // 1 MB
	}

	return s
}

// setupRoutes 设置路由
func (s *Server) setupRoutes() {
	// 首页
	s.r.GET("/", s.h.IndexHandler)

	// 健康检查
	s.r.GET("/health", s.h.HealthCheck)

	// 静态文件
	s.r.Static("/static", "./static")

	// API 路由组
	api := s.r.Group("/api")
	{
		// 认证路由
		authAPI := api.Group("/auth")
		{
			// 已启用的登录方式（公开，前端据此渲染登录按钮）
			authAPI.GET("/providers", s.h.AuthProvidersHandler)
			authAPI.POST("/logout", s.h.Logout)
		}

		// 用户路由（需要认证）
		user := api.Group("/user")
		user.Use(handlers.AuthMiddleware())
		{
			user.GET("/info", s.h.GetUserInfo)
		}

		// 应用路由
		apps := api.Group("/apps")
		{
			// 公开路由，无需认证
			apps.GET("", s.h.ListApps)
			apps.GET("/search", s.h.SearchApps)
			apps.GET("/:id", s.h.GetApp)
			apps.GET("/:id/versions", s.h.ListAppVersions)
			// 需要认证的路由
			appsAuth := apps.Group("")
			appsAuth.Use(handlers.AuthMiddleware())
			{
				appsAuth.POST("/upload", s.h.UploadApp)
				appsAuth.DELETE("/:id", s.h.DeleteApp)
				appsAuth.DELETE("/:id/versions/:version_id", s.h.DeleteAppVersion)
			}
		}

		// Token 路由（都需要认证）
		tokens := api.Group("/tokens")
		tokens.Use(handlers.AuthMiddleware())
		{
			tokens.GET("", s.h.ListTokens)
			tokens.POST("", s.h.CreateToken)
			tokens.DELETE("/:id", s.h.DeleteToken)
		}

		// v0 兼容路由
		v0 := api.Group("/v0")
		{
			v0Apps := v0.Group("/apps")
			{
				v0Apps.POST("/fuzzysearchapp", s.h.FuzzySearchApp)
			}
		}

		// v1 路由
		v1 := api.Group("/v1")
		{
			// 登录接口（兼容旧客户端，无需认证）
			v1.POST("/sign-in", s.h.SignIn)

			// 上传任务路由（需要认证）
			uploadTasks := v1.Group("/upload-tasks")
			uploadTasks.Use(handlers.AuthMiddleware())
			{
				uploadTasks.POST("", s.h.NewUploadTaskID)
				uploadTasks.PUT("/:task_id/layer", s.h.UploadTaskLayerFile)
				uploadTasks.GET("/:task_id/status", s.h.UploadTaskInfo)
				uploadTasks.PUT("/:task_id/tar", s.h.UploadTaskFile)
			}
		}
	}

	// 登录路由：{provider} 由已注册的提供方决定（github / oidc）
	s.r.GET("/auth/:provider", s.h.LoginHandler)
	s.r.GET("/auth/:provider/callback", s.h.LoginCallbackHandler)

	// OSTree 仓库静态文件访问（启用目录列表）
	s.r.StaticFS("/repos", http.Dir(s.cfg.OSTree.ReposBase))
}

// Run 运行服务器
func (s *Server) Run() error {
	log.Printf("Starting server on %s:%d", s.cfg.Server.Host, s.cfg.Server.Port)

	// 启动 objects 目录定时去重扫描（跨用户仓库硬链接合并）
	s.ostree.StartDedupLoop(s.ctx, s.cfg.OSTree.DedupInterval)

	return s.srv.ListenAndServe()
}

// Shutdown 优雅关闭服务器
func (s *Server) Shutdown() error {
	log.Println("Shutting down server...")

	// 停止后台去重扫描
	if s.cancel != nil {
		s.cancel()
	}

	// 关闭数据库连接
	if err := database.Close(); err != nil {
		log.Printf("Failed to close database: %v", err)
	}

	// 关闭 HTTP 服务器
	return s.srv.Shutdown(context.Background())
}
