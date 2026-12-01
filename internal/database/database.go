package database

import (
	"fmt"
	"os"
	"strings"

	"github.com/glebarez/sqlite"
	"github.com/wrj97/linglong-hub/internal/config"
	"github.com/wrj97/linglong-hub/internal/model"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// DB 全局数据库实例
var DB *gorm.DB

// Init 初始化数据库连接
func Init(cfg *config.DatabaseConfig) error {
	var err error

	// 配置 GORM logger（DB_LOG_LEVEL=silent|error|warn|info，默认 info）
	logLevel := logger.Info
	switch strings.ToLower(os.Getenv("DB_LOG_LEVEL")) {
	case "silent":
		logLevel = logger.Silent
	case "error":
		logLevel = logger.Error
	case "warn", "warning":
		logLevel = logger.Warn
	}

	// 根据数据库类型选择驱动
	if strings.HasPrefix(cfg.DSN, "postgres://") || strings.HasPrefix(cfg.DSN, "postgresql://") {
		// PostgreSQL
		DB, err = gorm.Open(postgres.Open(cfg.DSN), &gorm.Config{
			Logger: logger.Default.LogMode(logLevel),
		})
	} else {
		// SQLite（默认）
		DB, err = gorm.Open(sqlite.Open(cfg.DSN), &gorm.Config{
			Logger: logger.Default.LogMode(logLevel),
		})
	}
	if err != nil {
		return fmt.Errorf("failed to connect to database: %w", err)
	}

	// 获取底层 SQL DB 并配置连接池
	sqlDB, err := DB.DB()
	if err != nil {
		return fmt.Errorf("failed to get database instance: %w", err)
	}

	// 设置连接池参数
	sqlDB.SetMaxOpenConns(cfg.MaxOpenConns)
	sqlDB.SetMaxIdleConns(cfg.MaxIdleConns)
	sqlDB.SetConnMaxLifetime(cfg.ConnMaxLifetime)
	sqlDB.SetConnMaxIdleTime(cfg.ConnMaxIdleTime)

	// 自动迁移表结构
	if err := autoMigrate(); err != nil {
		return fmt.Errorf("failed to auto migrate: %w", err)
	}

	return nil
}

// autoMigrate 自动迁移表结构
func autoMigrate() error {
	if err := DB.AutoMigrate(
		&model.User{},
		&model.Application{},
		&model.AppVersion{},
		&model.Token{},
		&model.UploadTask{},
	); err != nil {
		return err
	}

	// OIDC 用户没有 github_id，需要先放开 NOT NULL 约束
	if err := relaxGithubIDNullability(); err != nil {
		return err
	}

	// SQLite 放开约束需要重建表，重建会丢失索引，再跑一次 AutoMigrate 补齐
	if err := DB.AutoMigrate(&model.User{}); err != nil {
		return err
	}

	// users 表的身份字段需要回填历史数据后才能建唯一索引，单独处理
	return migrateUserIdentity()
}

// relaxGithubIDNullability 放开 users.github_id 的 NOT NULL 约束
//
// GORM 的 AutoMigrate 只会处理「数据库可空、模型非空」这一方向，反方向不会处理，
// 所以这里按方言显式放开：PostgreSQL 直接 DROP NOT NULL，SQLite 不支持直接修改
// 列约束，交给驱动重建表实现。
func relaxGithubIDNullability() error {
	if !DB.Migrator().HasColumn(&model.User{}, "github_id") {
		return nil
	}

	switch DB.Dialector.Name() {
	case "postgres":
		return DB.Exec(`ALTER TABLE users ALTER COLUMN github_id DROP NOT NULL`).Error
	case "sqlite":
		notNull, exists, err := sqliteColumnNotNull("users", "github_id")
		if err != nil {
			return err
		}
		if !exists || !notNull {
			return nil
		}
		return DB.Migrator().AlterColumn(&model.User{}, "github_id")
	default:
		return fmt.Errorf("unsupported database dialect: %s", DB.Dialector.Name())
	}
}

// sqliteColumnNotNull 查询 SQLite 表中某列是否带 NOT NULL 约束
func sqliteColumnNotNull(table, column string) (notNull bool, exists bool, err error) {
	var rows []struct {
		Name    string
		NotNull int
	}
	if err := DB.Raw(`SELECT name, "notnull" AS not_null FROM pragma_table_info(?)`, table).Scan(&rows).Error; err != nil {
		return false, false, err
	}
	for _, row := range rows {
		if row.Name == column {
			return row.NotNull == 1, true, nil
		}
	}
	return false, false, nil
}

// migrateUserIdentity 迁移 users 表的 (provider, subject) 身份字段
//
// 历史数据只有 github_id，迁移步骤：
//  1. 空 provider 回填为 github（旧用户必然来自 GitHub OAuth）
//  2. 空 subject 用 github_id 回填
//  3. 仍然为空（例如手工插入的数据）用 legacy-<id> 兜底，保证唯一索引可建
//  4. 建立 (provider, subject) 唯一索引，同一外部身份只能对应一个用户
func migrateUserIdentity() error {
	steps := []struct {
		desc string
		sql  string
	}{
		{
			desc: "backfill users.provider",
			sql:  `UPDATE users SET provider = 'github' WHERE provider IS NULL OR provider = ''`,
		},
		{
			desc: "backfill users.subject from github_id",
			sql:  `UPDATE users SET subject = github_id WHERE (subject IS NULL OR subject = '') AND github_id IS NOT NULL AND github_id <> ''`,
		},
		{
			desc: "backfill users.subject fallback",
			sql:  `UPDATE users SET subject = 'legacy-' || CAST(id AS TEXT) WHERE subject IS NULL OR subject = ''`,
		},
		{
			desc: "create unique index uk_users_provider_subject",
			sql:  `CREATE UNIQUE INDEX IF NOT EXISTS uk_users_provider_subject ON users (provider, subject)`,
		},
	}

	for _, step := range steps {
		if err := DB.Exec(step.sql).Error; err != nil {
			return fmt.Errorf("failed to %s: %w", step.desc, err)
		}
	}

	return nil
}

// Close 关闭数据库连接
func Close() error {
	if DB == nil {
		return nil
	}

	sqlDB, err := DB.DB()
	if err != nil {
		return err
	}

	return sqlDB.Close()
}

// HealthCheck 健康检查
func HealthCheck() error {
	if DB == nil {
		return fmt.Errorf("database not initialized")
	}

	sqlDB, err := DB.DB()
	if err != nil {
		return err
	}

	return sqlDB.Ping()
}
