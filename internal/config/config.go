package config

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// Config 应用配置
type Config struct {
	// 服务器配置
	Server ServerConfig

	// 数据库配置
	Database DatabaseConfig

	// GitHub OAuth 配置
	GitHub GitHubConfig

	// 通用 OIDC 配置
	OIDC OIDCConfig

	// OSTree 配置
	OSTree OSTreeConfig

	// 上传配置
	Upload UploadConfig
}

// ServerConfig 服务器配置
type ServerConfig struct {
	Port     int
	Host     string
	Mode     string // debug, release
	LogLevel string
}

// DatabaseConfig 数据库配置
type DatabaseConfig struct {
	DSN             string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	ConnMaxIdleTime time.Duration
}

// GitHubConfig GitHub OAuth 配置
//
// GitHub 只提供 OAuth 2.0（没有 OIDC 的 id_token / discovery），因此单独保留一份配置。
type GitHubConfig struct {
	Enabled      bool // 是否启用 GitHub 登录
	ClientID     string
	ClientSecret string
	RedirectURI  string
}

// OIDCConfig 通用 OIDC（OpenID Connect）配置
//
// 一套配置即可接入所有实现了 OIDC 的身份提供方：GitLab、Keycloak、Dex、
// Authentik、Google、Azure AD 等（GitHub 不在此列，它没有 OIDC）。
type OIDCConfig struct {
	Enabled      bool   // 是否启用通用 OIDC 登录
	Issuer       string // IdP issuer，用于 discovery（如 https://gitlab.com）
	ClientID     string
	ClientSecret string
	RedirectURI  string
	DisplayName  string   // 登录按钮文案，如 GitLab
	Scopes       []string // 默认 openid,profile,email
	GroupsClaim  string   // 用户组 claim 名称（GitLab 为 groups），默认 groups
	PKCE         bool     // 是否使用 PKCE（S256）
	UseUserInfo  bool     // 是否调用 userinfo 端点补全 claim（groups 等）
}

// OSTreeConfig OSTree 配置
type OSTreeConfig struct {
	ReposBase     string
	CollectionID  string
	SignKeyPath   string        // ed25519 签名密钥文件路径
	SignEnabled   bool          // 是否对 commit/summary 签名
	DedupInterval time.Duration // objects 去重扫描间隔，<=0 表示关闭
}

// UploadConfig 上传配置
type UploadConfig struct {
	MaxSize      int64
	TempDir      string
	AllowedTypes []string
}

// Load 加载配置
func Load() (*Config, error) {
	// 直接使用环境变量

	cfg := &Config{
		Server: ServerConfig{
			Port:     getEnvInt("SERVER_PORT", 8080),
			Host:     getEnv("SERVER_HOST", "0.0.0.0"),
			Mode:     getEnv("GIN_MODE", "debug"),
			LogLevel: getEnv("LOG_LEVEL", "info"),
		},
		Database: DatabaseConfig{
			DSN:             getEnv("DATABASE_URL", "postgres://linglong:linglong@localhost:5432/linglonghub?sslmode=disable"),
			MaxOpenConns:    getEnvInt("DB_MAX_OPEN_CONNS", 100),
			MaxIdleConns:    getEnvInt("DB_MAX_IDLE_CONNS", 10),
			ConnMaxLifetime: getEnvDuration("DB_CONN_MAX_LIFETIME", time.Hour),
			ConnMaxIdleTime: getEnvDuration("DB_CONN_MAX_IDLE_TIME", 10*time.Minute),
		},
		GitHub: GitHubConfig{
			// 向后兼容：未显式设置 GITHUB_ENABLED 时，配置了 ClientID 就视为启用
			Enabled:      getEnvBool("GITHUB_ENABLED", getEnv("GITHUB_CLIENT_ID", "") != ""),
			ClientID:     getEnv("GITHUB_CLIENT_ID", ""),
			ClientSecret: getEnv("GITHUB_CLIENT_SECRET", ""),
			RedirectURI:  getEnv("GITHUB_REDIRECT_URI", "http://localhost:8080/auth/github/callback"),
		},
		OIDC: OIDCConfig{
			Enabled:      getEnvBool("OIDC_ENABLED", false),
			Issuer:       strings.TrimRight(getEnv("OIDC_ISSUER", ""), "/"),
			ClientID:     getEnv("OIDC_CLIENT_ID", ""),
			ClientSecret: getEnv("OIDC_CLIENT_SECRET", ""),
			RedirectURI:  getEnv("OIDC_REDIRECT_URI", "http://localhost:8080/auth/oidc/callback"),
			DisplayName:  getEnv("OIDC_DISPLAY_NAME", "OIDC"),
			Scopes:       getEnvList("OIDC_SCOPES", "openid,profile,email"),
			GroupsClaim:  getEnv("OIDC_GROUPS_CLAIM", "groups"),
			PKCE:         getEnvBool("OIDC_PKCE", true),
			UseUserInfo:  getEnvBool("OIDC_USE_USERINFO", true),
		},
		OSTree: OSTreeConfig{
			ReposBase:     getEnv("OSTREE_REPOS_BASE", "/var/lib/linglong-hub/repos"),
			CollectionID:  getEnv("OSTREE_COLLECTION_ID", "org.deepin.linglong.hub"),
			SignKeyPath:   getEnv("OSTREE_SIGN_KEY_PATH", "./data/secret/ed25519"),
			SignEnabled:   getEnvBool("OSTREE_SIGN_ENABLED", true),
			DedupInterval: getEnvDuration("DEDUP_SCAN_INTERVAL", 10*time.Minute),
		},
		Upload: UploadConfig{
			MaxSize:      getEnvInt64("MAX_UPLOAD_SIZE", 2*1024*1024*1024), // 2GB
			TempDir:      getEnv("UPLOAD_TEMP_DIR", "/tmp/uploads"),
			AllowedTypes: []string{".tgz", ".uab"},
		},
	}

	// 验证配置
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return cfg, nil
}

// Validate 验证配置
func (c *Config) Validate() error {
	// 至少需要配置一种登录方式，否则用户无法登录
	if !c.GitHub.Enabled && !c.OIDC.Enabled {
		return fmt.Errorf("no login provider configured: set GITHUB_CLIENT_ID/GITHUB_CLIENT_SECRET (or GITHUB_ENABLED=false to disable GitHub) " +
			"and/or OIDC_ENABLED=true with OIDC_ISSUER, OIDC_CLIENT_ID, OIDC_CLIENT_SECRET")
	}

	if c.GitHub.Enabled {
		if c.GitHub.ClientID == "" {
			return fmt.Errorf("GITHUB_CLIENT_ID is required when GitHub login is enabled (set GITHUB_ENABLED=false to disable it)")
		}
		if c.GitHub.ClientSecret == "" {
			return fmt.Errorf("GITHUB_CLIENT_SECRET is required when GitHub login is enabled (set GITHUB_ENABLED=false to disable it)")
		}
		if c.GitHub.RedirectURI == "" {
			return fmt.Errorf("GITHUB_REDIRECT_URI is required when GitHub login is enabled")
		}
	}

	if c.OIDC.Enabled {
		if c.OIDC.Issuer == "" {
			return fmt.Errorf("OIDC_ISSUER is required when OIDC_ENABLED=true (e.g. https://gitlab.com)")
		}
		if !strings.HasPrefix(c.OIDC.Issuer, "https://") && !strings.HasPrefix(c.OIDC.Issuer, "http://") {
			return fmt.Errorf("OIDC_ISSUER must be an absolute http(s) URL, got %q", c.OIDC.Issuer)
		}
		if c.OIDC.ClientID == "" {
			return fmt.Errorf("OIDC_CLIENT_ID is required when OIDC_ENABLED=true")
		}
		if c.OIDC.ClientSecret == "" {
			return fmt.Errorf("OIDC_CLIENT_SECRET is required when OIDC_ENABLED=true")
		}
		if c.OIDC.RedirectURI == "" {
			return fmt.Errorf("OIDC_REDIRECT_URI is required when OIDC_ENABLED=true")
		}
		if !hasString(c.OIDC.Scopes, "openid") {
			return fmt.Errorf("OIDC_SCOPES must contain the openid scope, got %v", c.OIDC.Scopes)
		}
	}

	return nil
}

// hasString 判断切片中是否包含指定字符串
func hasString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

// getEnv 获取环境变量，如果不存在则返回默认值
func getEnv(key, defaultVal string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return defaultVal
}

// getEnvInt 获取整数环境变量
func getEnvBool(key string, defaultValue bool) bool {
	value := os.Getenv(key)
	if value == "" {
		return defaultValue
	}
	return value == "true" || value == "1"
}

func getEnvInt(key string, defaultVal int) int {
	if val := os.Getenv(key); val != "" {
		var intVal int
		if _, err := fmt.Sscanf(val, "%d", &intVal); err == nil {
			return intVal
		}
	}
	return defaultVal
}

// getEnvInt64 获取 int64 环境变量
func getEnvInt64(key string, defaultVal int64) int64 {
	if val := os.Getenv(key); val != "" {
		var intVal int64
		if _, err := fmt.Sscanf(val, "%d", &intVal); err == nil {
			return intVal
		}
	}
	return defaultVal
}

// getEnvDuration 获取 duration 环境变量
func getEnvDuration(key string, defaultVal time.Duration) time.Duration {
	if val := os.Getenv(key); val != "" {
		if duration, err := time.ParseDuration(val); err == nil {
			return duration
		}
	}
	return defaultVal
}

// getEnvList 获取逗号（或空格）分隔的列表环境变量，自动去空项
func getEnvList(key, defaultVal string) []string {
	raw := getEnv(key, defaultVal)
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n'
	})
	list := make([]string, 0, len(fields))
	for _, f := range fields {
		if trimmed := strings.TrimSpace(f); trimmed != "" {
			list = append(list, trimmed)
		}
	}
	return list
}
