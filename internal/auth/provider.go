package auth

import (
	"context"
	"fmt"
	"sort"
	"sync"

	"github.com/wrj97/linglong-hub/internal/config"
)

// Identity 外部身份提供方返回的规范化身份信息
//
// 不同提供方的用户模型差异很大（GitHub 用数字 ID + login，OIDC 用 sub +
// preferred_username），统一收敛到 Identity 之后，上层只需要关心
// (Provider, Subject) 这个稳定唯一键。
type Identity struct {
	// Provider 提供方标识，同时用于路由 /auth/{provider} 和 users.provider
	Provider string
	// Subject 提供方内稳定且不可变的用户 ID（OIDC 的 sub、GitHub 的数字 ID）
	Subject string
	// Username 建议的全局用户名，入库时若冲突会自动加数字后缀
	Username string
	// Nickname 显示名
	Nickname string
	// AvatarURL 头像地址
	AvatarURL string
	// Email 邮箱（可选）
	Email string
	// Groups 用户组（仅 OIDC 提供方可能有，GitHub 没有）
	Groups []string
}

// Provider 登录提供方
//
// 实现方只需要把「跳转授权页」和「授权码换身份」两件事做好，
// 状态校验、用户落库、Cookie 下发都由 handler 统一处理。
type Provider interface {
	// Name 提供方标识，用于 /auth/{name} 路由与 users.provider 字段
	Name() string
	// DisplayName 登录按钮上展示的文案
	DisplayName() string
	// UsesPKCE 是否使用 PKCE（S256）
	UsesPKCE() bool
	// AuthCodeURL 生成授权跳转地址；codeVerifier 在不使用 PKCE 时为空
	AuthCodeURL(state, codeVerifier string) (string, error)
	// Exchange 用授权码换回身份信息；codeVerifier 在不使用 PKCE 时为空
	Exchange(ctx context.Context, code, codeVerifier string) (*Identity, error)
}

var (
	registryMu sync.RWMutex
	registry   = map[string]Provider{}
)

// RegisterProvider 注册登录提供方（同名覆盖）
func RegisterProvider(p Provider) {
	if p == nil {
		return
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	registry[p.Name()] = p
}

// GetProvider 按名称查找登录提供方
func GetProvider(name string) (Provider, bool) {
	registryMu.RLock()
	defer registryMu.RUnlock()
	p, ok := registry[name]
	return p, ok
}

// Providers 返回已注册的登录提供方，按名称排序保证输出稳定
func Providers() []Provider {
	registryMu.RLock()
	defer registryMu.RUnlock()

	names := make([]string, 0, len(registry))
	for name := range registry {
		names = append(names, name)
	}
	sort.Strings(names)

	list := make([]Provider, 0, len(names))
	for _, name := range names {
		list = append(list, registry[name])
	}
	return list
}

// ResetProviders 清空注册表（主要供测试使用）
func ResetProviders() {
	registryMu.Lock()
	defer registryMu.Unlock()
	registry = map[string]Provider{}
}

// InitProviders 根据配置构建并注册所有启用的登录提供方
//
// 返回错误表示配置层面无法构造任何可用提供方；OIDC 的 discovery 在首次
// 登录时才执行，避免 IdP 临时不可用导致服务无法启动。
func InitProviders(cfg *config.Config) error {
	ResetProviders()

	if cfg.GitHub.Enabled {
		RegisterProvider(NewGitHubProvider(
			cfg.GitHub.ClientID,
			cfg.GitHub.ClientSecret,
			cfg.GitHub.RedirectURI,
		))
	}

	if cfg.OIDC.Enabled {
		p, err := NewOIDCProvider(cfg.OIDC)
		if err != nil {
			return fmt.Errorf("failed to init oidc provider: %w", err)
		}
		RegisterProvider(p)
	}

	if len(Providers()) == 0 {
		return fmt.Errorf("no login provider configured")
	}
	return nil
}
