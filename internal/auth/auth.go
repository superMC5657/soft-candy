// Package auth 实现管理后台的认证三件套（共识第 6 节）：
// 密码 + 可选 TOTP 二次验证 + JWT 短令牌。全部基于标准库，无第三方依赖。
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/url"
	"time"
)

// ---------- TOTP (RFC 6238, 30s/6位, HMAC-SHA1) ----------

// TOTPCode 计算给定时刻的 6 位动态码。
func TOTPCode(secretBase32 string, t time.Time) (string, error) {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secretBase32)
	if err != nil {
		return "", fmt.Errorf("invalid totp secret: %w", err)
	}
	counter := uint64(t.Unix()) / 30
	buf := make([]byte, 8)
	binary.BigEndian.PutUint64(buf, counter)

	mac := hmac.New(sha1.New, key)
	mac.Write(buf)
	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & 0x0f
	code := (uint32(sum[offset])&0x7f)<<24 |
		uint32(sum[offset+1])<<16 |
		uint32(sum[offset+2])<<8 |
		uint32(sum[offset+3])
	return fmt.Sprintf("%06d", code%1000000), nil
}

// VerifyTOTP 允许前后各一个时间窗（±30 秒）的时钟偏差。
func VerifyTOTP(secretBase32, code string) bool {
	if len(code) != 6 {
		return false
	}
	now := time.Now()
	for _, offset := range []time.Duration{0, 30 * time.Second, -30 * time.Second} {
		want, err := TOTPCode(secretBase32, now.Add(offset))
		if err != nil {
			return false
		}
		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return true
		}
	}
	return false
}

// RandomTOTPSecret 生成 20 字节随机密钥并以 Base32 返回（供绑定器扫描）。
func RandomTOTPSecret() string {
	buf := make([]byte, 20)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf)
}

// OTPAuthURI 生成可被 Google Authenticator 等识别的 otpauth:// 绑定地址。
func OTPAuthURI(issuer, account, secretBase32 string) string {
	label := url.PathEscape(issuer + ":" + account)
	return "otpauth://totp/" + label + "?secret=" + url.QueryEscape(secretBase32) +
		"&issuer=" + url.QueryEscape(issuer) + "&digits=6&period=30"
}

// ---------- JWT (HS256, 最小实现) ----------

type jwtPayload struct {
	Subject string `json:"sub"`
	Issued  int64  `json:"iat"`
	Expires int64  `json:"exp"`
}

func b64(data []byte) string {
	return base64.RawURLEncoding.EncodeToString(data)
}

// SignJWT 签发一个 HS256 短令牌。
func SignJWT(secret []byte, subject string, ttl time.Duration) (string, error) {
	header := b64([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload, err := json.Marshal(jwtPayload{
		Subject: subject,
		Issued:  time.Now().Unix(),
		Expires: time.Now().Add(ttl).Unix(),
	})
	if err != nil {
		return "", err
	}
	signing := header + "." + b64(payload)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(signing))
	return signing + "." + b64(mac.Sum(nil)), nil
}

// VerifyJWT 校验签名与有效期。
func VerifyJWT(secret []byte, token string) bool {
	head, payloadB64, sigB64, ok := splitToken(token)
	if !ok {
		return false
	}

	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(head + "." + payloadB64))
	sig, err := base64.RawURLEncoding.DecodeString(sigB64)
	if err != nil || hmac.Equal(sig, mac.Sum(nil)) == false {
		return false
	}

	payloadJSON, err := base64.RawURLEncoding.DecodeString(payloadB64)
	if err != nil {
		return false
	}
	var p jwtPayload
	if err := json.Unmarshal(payloadJSON, &p); err != nil {
		return false
	}
	return time.Now().Unix() < p.Expires
}

func splitToken(token string) (head, payload, sig string, ok bool) {
	h := 0
	parts := [3]string{}
	start := 0
	for i := 0; i < len(token); i++ {
		if token[i] == '.' {
			if h >= 3 {
				return "", "", "", false
			}
			parts[h] = token[start:i]
			h++
			start = i + 1
		}
	}
	if h != 2 {
		return "", "", "", false
	}
	parts[2] = token[start:]
	if parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return "", "", "", false
	}
	return parts[0], parts[1], parts[2], true
}

// ---------- Authenticator ----------

// Authenticator 是单管理员认证器（共识：单管理员 + 密码 + 可选 TOTP + JWT 短令牌）。
type Authenticator struct {
	password    string
	totpEnabled bool
	totpSecret  string
	jwtSecret   []byte
	tokenTTL    time.Duration
}

func NewAuthenticator(password, totpSecret string, totpEnabled bool, jwtSecret []byte, tokenTTL time.Duration) *Authenticator {
	return &Authenticator{
		password:    password,
		totpEnabled: totpEnabled,
		totpSecret:  totpSecret,
		jwtSecret:   jwtSecret,
		tokenTTL:    tokenTTL,
	}
}

// Login 校验密码与（启用时的）TOTP 动态码，通过后签发短令牌。
func (a *Authenticator) Login(password, code string) (string, bool) {
	if subtle.ConstantTimeCompare([]byte(a.password), []byte(password)) != 1 {
		return "", false
	}
	if a.totpEnabled && !VerifyTOTP(a.totpSecret, code) {
		return "", false
	}
	token, err := SignJWT(a.jwtSecret, "admin", a.tokenTTL)
	if err != nil {
		return "", false
	}
	return token, true
}

// TOTPEnabled 返回管理后台登录是否要求动态码。
func (a *Authenticator) TOTPEnabled() bool {
	return a.totpEnabled
}

func (a *Authenticator) VerifyToken(token string) bool {
	return VerifyJWT(a.jwtSecret, token)
}

// OTPAuthURI 返回 TOTP 绑定地址（用绑定器 App 扫码或手动录入）。
func (a *Authenticator) OTPAuthURI(issuer string) string {
	if !a.totpEnabled {
		return ""
	}
	return OTPAuthURI(issuer, "admin", a.totpSecret)
}

// RandomBytes 生成 n 字节随机数据（用于 JWT 密钥等）。
func RandomBytes(n int) []byte {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return buf
}

// RandomPassword 生成一个易读的一次性密码（未配置 ADMIN_PASSWORD 时打印到启动日志）。
func RandomPassword() string {
	const charset = "abcdefghjkmnpqrstuvwxyz23456789"
	buf := RandomBytes(12)
	out := make([]byte, 12)
	for i, b := range buf {
		out[i] = charset[int(b)%len(charset)]
	}
	return string(out)
}
