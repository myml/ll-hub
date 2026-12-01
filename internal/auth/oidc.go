package auth

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/wrj97/linglong-hub/internal/config"
	"golang.org/x/oauth2"
)

const (
	// oidcProviderName OIDC 提供方的标识，对应 /auth/oidc
	oidcProviderName = "oidc"
	// oidcRequestTimeout 访问 IdP（discovery / token / userinfo）的超时时间
	oidcRequestTimeout = 20 * time.Second
)

// OIDCProvider 通用 OpenID Connect 登录提供方
//
// 通过 issuer 的 discovery 文档（/.well-known/openid-configuration）自动获得
// 授权、token、userinfo、JWKS 等端点，因此同一份实现可对接 GitLab、Keycloak、
// Dex、Authentik、Google、Azure AD 等所有标准 OIDC IdP。
//
// discovery 采用懒加载：服务启动不依赖 IdP 可用性，首次登录时才拉取并缓存。
type OIDCProvider struct {
	cfg config.OIDCConfig

	mu       sync.Mutex
	remote   *oidc.Provider
	verifier *oidc.IDTokenVerifier
}

// NewOIDCProvider 创建通用 OIDC 登录提供方
func NewOIDCProvider(cfg config.OIDCConfig) (*OIDCProvider, error) {
	if cfg.Issuer == "" {
		return nil, fmt.Errorf("issuer is required")
	}
	if cfg.ClientID == "" {
		return nil, fmt.Errorf("client id is required")
	}
	if cfg.ClientSecret == "" {
		return nil, fmt.Errorf("client secret is required")
	}
	if !containsString(cfg.Scopes, oidc.ScopeOpenID) {
		return nil, fmt.Errorf("scopes must contain %q", oidc.ScopeOpenID)
	}

	if cfg.DisplayName == "" {
		cfg.DisplayName = "OIDC"
	}
	if cfg.GroupsClaim == "" {
		cfg.GroupsClaim = "groups"
	}

	return &OIDCProvider{cfg: cfg}, nil
}

// Name 实现 Provider
func (p *OIDCProvider) Name() string { return oidcProviderName }

// DisplayName 实现 Provider，返回配置里的展示名（如 GitLab）
func (p *OIDCProvider) DisplayName() string { return p.cfg.DisplayName }

// UsesPKCE 实现 Provider
func (p *OIDCProvider) UsesPKCE() bool { return p.cfg.PKCE }

// AuthCodeURL 实现 Provider
func (p *OIDCProvider) AuthCodeURL(state, codeVerifier string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), oidcRequestTimeout)
	defer cancel()

	remote, _, err := p.ensureProvider(ctx)
	if err != nil {
		return "", err
	}

	var opts []oauth2.AuthCodeOption
	if codeVerifier != "" {
		opts = append(opts, oauth2.S256ChallengeOption(codeVerifier))
	}

	// 部分 IdP（GitLab）不在 id_token 中返回 groups，需要 userinfo 端点补全，
	// 这里显式声明不跳过同意页，保证 scope 生效
	return p.oauth2Config(remote).AuthCodeURL(state, opts...), nil
}

// Exchange 实现 Provider：授权码 → id_token 校验 → 可选 userinfo 补全
func (p *OIDCProvider) Exchange(ctx context.Context, code, codeVerifier string) (*Identity, error) {
	ctx, cancel := context.WithTimeout(ctx, oidcRequestTimeout)
	defer cancel()

	remote, verifier, err := p.ensureProvider(ctx)
	if err != nil {
		return nil, err
	}

	var opts []oauth2.AuthCodeOption
	if codeVerifier != "" {
		opts = append(opts, oauth2.VerifierOption(codeVerifier))
	}

	token, err := p.oauth2Config(remote).Exchange(ctx, code, opts...)
	if err != nil {
		return nil, fmt.Errorf("failed to exchange code: %w", err)
	}

	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		return nil, fmt.Errorf("id_token is missing in token response (is %q a valid OIDC issuer?)", p.cfg.Issuer)
	}

	idToken, err := verifier.Verify(ctx, rawIDToken)
	if err != nil {
		return nil, fmt.Errorf("failed to verify id_token: %w", err)
	}

	claims := map[string]interface{}{}
	if err := idToken.Claims(&claims); err != nil {
		return nil, fmt.Errorf("failed to parse id_token claims: %w", err)
	}

	// id_token 中的 groups 往往被裁剪，用 userinfo 端点补全（失败不影响登录）
	if p.cfg.UseUserInfo {
		if extra, err := p.userInfoClaims(ctx, remote, token); err != nil {
			log.Printf("OIDC userinfo 拉取失败（issuer=%s）：%v", p.cfg.Issuer, err)
		} else {
			for key, value := range extra {
				if _, exists := claims[key]; !exists || isMissingValue(claims[key]) {
					claims[key] = value
				}
			}
		}
	}

	subject := strings.TrimSpace(idToken.Subject)
	if subject == "" {
		subject = getString(claims, "sub")
	}
	if subject == "" {
		return nil, fmt.Errorf("id_token has no subject claim")
	}

	return &Identity{
		Provider:  p.Name(),
		Subject:   subject,
		Username:  firstString(claims, "preferred_username", "nickname", "name", "email"),
		Nickname:  firstString(claims, "name", "preferred_username", "nickname"),
		AvatarURL: firstString(claims, "picture"),
		Email:     firstString(claims, "email"),
		Groups:    getStringSlice(claims, p.cfg.GroupsClaim),
	}, nil
}

// userInfoClaims 调用 userinfo 端点获取补充 claim
func (p *OIDCProvider) userInfoClaims(ctx context.Context, remote *oidc.Provider, token *oauth2.Token) (map[string]interface{}, error) {
	userInfo, err := remote.UserInfo(ctx, oauth2.StaticTokenSource(token))
	if err != nil {
		return nil, err
	}
	claims := map[string]interface{}{}
	if err := userInfo.Claims(&claims); err != nil {
		return nil, err
	}
	return claims, nil
}

// ensureProvider 懒加载并缓存 discovery 结果
func (p *OIDCProvider) ensureProvider(ctx context.Context) (*oidc.Provider, *oidc.IDTokenVerifier, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.remote != nil && p.verifier != nil {
		return p.remote, p.verifier, nil
	}

	remote, err := oidc.NewProvider(ctx, p.cfg.Issuer)
	if err != nil {
		return nil, nil, fmt.Errorf("OIDC discovery failed for issuer %s: %w", p.cfg.Issuer, err)
	}

	p.remote = remote
	p.verifier = remote.Verifier(&oidc.Config{ClientID: p.cfg.ClientID})
	return p.remote, p.verifier, nil
}

// oauth2Config 根据 discovery 得到的端点构造 oauth2 配置
func (p *OIDCProvider) oauth2Config(remote *oidc.Provider) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     p.cfg.ClientID,
		ClientSecret: p.cfg.ClientSecret,
		RedirectURL:  p.cfg.RedirectURI,
		Endpoint:     remote.Endpoint(),
		Scopes:       p.cfg.Scopes,
	}
}

// containsString 判断切片是否包含目标字符串（忽略大小写）
func containsString(list []string, target string) bool {
	for _, item := range list {
		if strings.EqualFold(item, target) {
			return true
		}
	}
	return false
}

// getString 读取字符串型 claim
func getString(claims map[string]interface{}, key string) string {
	if value, ok := claims[key].(string); ok {
		return strings.TrimSpace(value)
	}
	return ""
}

// firstString 按顺序返回第一个非空的字符串 claim
func firstString(claims map[string]interface{}, keys ...string) string {
	for _, key := range keys {
		if value := getString(claims, key); value != "" {
			return value
		}
	}
	return ""
}

// getStringSlice 读取字符串数组型 claim（部分 IdP 返回单个字符串）
func getStringSlice(claims map[string]interface{}, key string) []string {
	switch value := claims[key].(type) {
	case []string:
		return value
	case []interface{}:
		result := make([]string, 0, len(value))
		for _, item := range value {
			if str, ok := item.(string); ok && str != "" {
				result = append(result, str)
			}
		}
		return result
	case string:
		if value == "" {
			return nil
		}
		return []string{value}
	default:
		return nil
	}
}

// isMissingValue 判断 claim 值是否为空（用于 userinfo 补全判断）
func isMissingValue(value interface{}) bool {
	switch v := value.(type) {
	case nil:
		return true
	case string:
		return v == ""
	case []interface{}:
		return len(v) == 0
	case []string:
		return len(v) == 0
	default:
		return false
	}
}
