package license

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	Issuer = "soft-candy"
	// TokenTTL 是兜底默认有效期；实际有效期由授权等级的 token_ttl_days 配置。
	TokenTTL  = 30 * 24 * time.Hour
	algorithm = "EdDSA"
)

// Claims 是签发给客户端的 Ed25519 JWT 载荷。
// 客户端只需要自己的应用公钥，就能离线验签并读取可用能力。
type Claims struct {
	Issuer     string   `json:"iss"`
	Audience   string   `json:"aud"`
	Subject    string   `json:"sub"`
	Code       string   `json:"code"`
	AppSlug    string   `json:"app"`
	Level      string   `json:"level"`
	LevelLabel string   `json:"levelLabel"`
	DeviceID   string   `json:"deviceId"`
	Email      string   `json:"email"` // 购买邮箱（规范化小写），激活与续验的双凭证之一
	Features   []string `json:"features"`
	IssuedAt   int64    `json:"iat"`
	ExpiresAt  int64    `json:"exp"`
}

// GenerateKeyPair 生成 PKCS#8 私钥 PEM 与 SPKI 公钥 PEM。
func GenerateKeyPair() (publicPEM, privatePEM string, err error) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}

	publicDER, err := x509.MarshalPKIXPublicKey(publicKey)
	if err != nil {
		return "", "", err
	}
	privateDER, err := x509.MarshalPKCS8PrivateKey(privateKey)
	if err != nil {
		return "", "", err
	}

	publicPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: publicDER}))
	privatePEM = string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateDER}))
	return publicPEM, privatePEM, nil
}

// ValidateKeyPair 校验管理员填写的 PEM 确实是同一个 Ed25519 密钥对。
func ValidateKeyPair(publicPEM, privatePEM string) error {
	publicKey, err := ParsePublicKey(publicPEM)
	if err != nil {
		return fmt.Errorf("公钥解析失败: %w", err)
	}
	privateKey, err := ParsePrivateKey(privatePEM)
	if err != nil {
		return fmt.Errorf("私钥解析失败: %w", err)
	}
	if !privateKey.Public().(ed25519.PublicKey).Equal(publicKey) {
		return errors.New("公钥与私钥不匹配")
	}
	return nil
}

// ParsePublicKey 解析 SPKI PEM 公钥。
func ParsePublicKey(publicPEM string) (ed25519.PublicKey, error) {
	block, _ := pem.Decode([]byte(strings.TrimSpace(publicPEM)))
	if block == nil {
		return nil, errors.New("无效的 PEM 公钥")
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	edKey, ok := key.(ed25519.PublicKey)
	if !ok {
		return nil, errors.New("不是 Ed25519 公钥")
	}
	return edKey, nil
}

// ParsePrivateKey 解析 PKCS#8 PEM 私钥。
func ParsePrivateKey(privatePEM string) (ed25519.PrivateKey, error) {
	block, _ := pem.Decode([]byte(strings.TrimSpace(privatePEM)))
	if block == nil {
		return nil, errors.New("无效的 PEM 私钥")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	edKey, ok := key.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("不是 Ed25519 私钥")
	}
	return edKey, nil
}

// Sign 用指定应用的私钥签发 EdDSA JWT。
func Sign(privatePEM string, claims Claims) (string, error) {
	privateKey, err := ParsePrivateKey(privatePEM)
	if err != nil {
		return "", err
	}

	header, err := json.Marshal(map[string]string{"alg": algorithm, "typ": "JWT"})
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}

	signingInput := base64.RawURLEncoding.EncodeToString(header) + "." +
		base64.RawURLEncoding.EncodeToString(payload)
	signature := ed25519.Sign(privateKey, []byte(signingInput))
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

// Verify 用应用公钥验签并解析 Claims。
func Verify(publicPEM, token string) (Claims, error) {
	publicKey, err := ParsePublicKey(publicPEM)
	if err != nil {
		return Claims{}, err
	}

	parts := splitToken(token)
	if parts == nil {
		return Claims{}, errors.New("JWT 格式不正确")
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Claims{}, errors.New("JWT 签名解码失败")
	}
	if !ed25519.Verify(publicKey, []byte(parts[0]+"."+parts[1]), signature) {
		return Claims{}, errors.New("JWT 签名无效")
	}

	return parsePayload(parts[1])
}

// Parse 只解析 JWT 载荷，不验签。调用方随后应使用应用公钥 Verify。
func Parse(token string) (Claims, error) {
	parts := splitToken(token)
	if parts == nil {
		return Claims{}, errors.New("JWT 格式不正确")
	}
	return parsePayload(parts[1])
}

func splitToken(token string) []string {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 {
		return nil
	}
	return parts
}

func parsePayload(payloadPart string) (Claims, error) {
	payload, err := base64.RawURLEncoding.DecodeString(payloadPart)
	if err != nil {
		return Claims{}, errors.New("JWT 载荷解码失败")
	}
	var claims Claims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return Claims{}, errors.New("JWT 载荷解析失败")
	}
	return claims, nil
}

// IsExpired 判断令牌是否已超过有效期。离线宽限期由客户端自行决定。
func IsExpired(claims Claims, now time.Time) bool {
	return now.Unix() > claims.ExpiresAt
}
