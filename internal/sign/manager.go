package sign

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
)

// Manager 签名管理器
type Manager struct {
	keyPath    string
	privateKey ed25519.PrivateKey
	publicKey  ed25519.PublicKey
}

// NewManager 创建签名管理器
func NewManager(keyPath string) *Manager {
	return &Manager{
		keyPath: keyPath,
	}
}

// InitOrLoad 初始化或加载密钥
// 如果密钥文件不存在，自动生成密钥并保存
func (m *Manager) InitOrLoad() error {
	// 确保目录存在
	if err := os.MkdirAll(filepath.Dir(m.keyPath), 0700); err != nil {
		return fmt.Errorf("创建密钥目录失败: %w", err)
	}

	// 检查密钥文件是否存在
	if _, err := os.Stat(m.keyPath); os.IsNotExist(err) {
		// 密钥不存在，生成新的密钥对
		return m.generateAndSaveKeys()
	}

	// 密钥存在，加载密钥
	return m.loadKeys()
}

// generateAndSaveKeys 生成并保存密钥对
func (m *Manager) generateAndSaveKeys() error {
	// 生成 ed25519 密钥对
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return fmt.Errorf("生成密钥失败: %w", err)
	}

	m.privateKey = privateKey
	m.publicKey = publicKey

	// 保存私钥（base64 编码格式，OSTree 的 KEY-ID 要求）
	privateKeyBase64 := base64.StdEncoding.EncodeToString(privateKey)
	if err := os.WriteFile(m.keyPath, []byte(privateKeyBase64), 0600); err != nil {
		return fmt.Errorf("保存私钥失败: %w", err)
	}

	// 保存公钥（base64 编码格式）
	publicKeyPath := m.keyPath + ".pub"
	publicKeyBase64 := base64.StdEncoding.EncodeToString(publicKey)
	if err := os.WriteFile(publicKeyPath, []byte(publicKeyBase64), 0644); err != nil {
		return fmt.Errorf("保存公钥失败: %w", err)
	}

	return nil
}

// loadKeys 加载密钥对
func (m *Manager) loadKeys() error {
	// 读取私钥文件（base64 编码格式）
	privateKeyData, err := os.ReadFile(m.keyPath)
	if err != nil {
		return fmt.Errorf("读取私钥文件失败: %w", err)
	}

	// 解码 base64
	privateKey, err := base64.StdEncoding.DecodeString(string(privateKeyData))
	if err != nil {
		return fmt.Errorf("解码私钥失败: %w", err)
	}

	// ed25519 私钥是 64 字节
	if len(privateKey) != ed25519.PrivateKeySize {
		return fmt.Errorf("无效的 ed25519 私钥长度: 期望 %d 字节, 实际 %d 字节", ed25519.PrivateKeySize, len(privateKey))
	}

	m.privateKey = privateKey
	m.publicKey = m.privateKey.Public().(ed25519.PublicKey)

	return nil
}

// GetPublicKey 获取公钥
func (m *Manager) GetPublicKey() ed25519.PublicKey {
	return m.publicKey
}

// GetPrivateKey 获取私钥
func (m *Manager) GetPrivateKey() ed25519.PrivateKey {
	return m.privateKey
}

// Sign 使用私钥签名
func (m *Manager) Sign(message []byte) []byte {
	return ed25519.Sign(m.privateKey, message)
}

// Verify 使用公钥验证签名
func (m *Manager) Verify(message, signature []byte) bool {
	return ed25519.Verify(m.publicKey, message, signature)
}

// GetPublicKeyPath 获取公钥文件路径
func (m *Manager) GetPublicKeyPath() string {
	return m.keyPath + ".pub"
}

// GetKeyPath 获取私钥文件路径
func (m *Manager) GetKeyPath() string {
	return m.keyPath
}

// GetKeyContent 获取私钥的 base64 编码内容（用于 OSTree --sign 参数）
func (m *Manager) GetKeyContent() string {
	if m.privateKey == nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(m.privateKey)
}
