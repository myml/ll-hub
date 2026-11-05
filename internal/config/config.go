package config

import (
	"fmt"
	"os"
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
type GitHubConfig struct {
	ClientID     string
	ClientSecret string
	RedirectURI  string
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
			ClientID:     getEnv("GITHUB_CLIENT_ID", ""),
			ClientSecret: getEnv("GITHUB_CLIENT_SECRET", ""),
			RedirectURI:  getEnv("GITHUB_REDIRECT_URI", "http://localhost:8080/auth/github/callback"),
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
			AllowedTypes: []string{".tar.xz"},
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
	if c.GitHub.ClientID == "" {
		return fmt.Errorf("GITHUB_CLIENT_ID is required")
	}
	if c.GitHub.ClientSecret == "" {
		return fmt.Errorf("GITHUB_CLIENT_SECRET is required")
	}
	return nil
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
