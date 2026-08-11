package auth

import (
	"encoding/base32"
	"testing"
	"time"
)

// RFC 6238 测试向量：密钥 "12345678901234567890"，SHA1/30s。
// t=59 时 8 位码为 94287082，取低 6 位即 287082。
func TestTOTPCode(t *testing.T) {
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).
		EncodeToString([]byte("12345678901234567890"))

	code, err := TOTPCode(secret, time.Unix(59, 0))
	if err != nil {
		t.Fatalf("TOTPCode 出错: %v", err)
	}
	if code != "287082" {
		t.Fatalf("t=59 期望 287082，实际 %s", code)
	}

	code, err = TOTPCode(secret, time.Unix(1111111109, 0))
	if err != nil {
		t.Fatalf("TOTPCode 出错: %v", err)
	}
	if code != "081804" {
		t.Fatalf("t=1111111109 期望 081804，实际 %s", code)
	}
}

func TestVerifyTOTPWindow(t *testing.T) {
	secret := RandomTOTPSecret()
	now := time.Now()

	code, err := TOTPCode(secret, now)
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyTOTP(secret, code) {
		t.Fatal("当前窗口动态码应通过")
	}
	if VerifyTOTP(secret, "000000") && code != "000000" {
		t.Fatal("错误动态码不应通过")
	}
}

func TestJWTRoundTrip(t *testing.T) {
	secret := []byte("test-secret")

	token, err := SignJWT(secret, "admin", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyJWT(secret, token) {
		t.Fatal("合法令牌应通过校验")
	}
	if VerifyJWT([]byte("other-secret"), token) {
		t.Fatal("错误密钥不应通过校验")
	}

	expired, err := SignJWT(secret, "admin", -time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if VerifyJWT(secret, expired) {
		t.Fatal("过期令牌不应通过校验")
	}
	if VerifyJWT(secret, token+"tampered") {
		t.Fatal("篡改令牌不应通过校验")
	}
}
