package license

import (
	"strings"
	"testing"
	"time"
)

func TestKeyPairAndJWT(t *testing.T) {
	publicPEM, privatePEM, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair: %v", err)
	}
	if err := ValidateKeyPair(publicPEM, privatePEM); err != nil {
		t.Fatalf("ValidateKeyPair: %v", err)
	}

	now := time.Now()
	claims := Claims{
		Issuer:    Issuer,
		Audience:  "sujiya",
		Subject:   "ABCD-EFGH-JKMN-PQRS",
		Code:      "ABCD-EFGH-JKMN-PQRS",
		AppSlug:   "sujiya",
		Level:     "pro",
		DeviceID:  "device-12345678",
		Features:  []string{"pro", "ocr"},
		IssuedAt:  now.Unix(),
		ExpiresAt: now.Add(TokenTTL).Unix(),
	}
	token, err := Sign(privatePEM, claims)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}

	got, err := Verify(publicPEM, token)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if got.AppSlug != "sujiya" || got.Level != "pro" || got.DeviceID != "device-12345678" {
		t.Fatalf("claims mismatch: %+v", got)
	}
	if IsExpired(got, now.Add(time.Hour)) {
		t.Fatal("token should not be expired")
	}

	parts := strings.Split(token, ".")
	payload := []byte(parts[1])
	payload[0] ^= 1
	parts[1] = string(payload)
	if _, err := Verify(publicPEM, strings.Join(parts, ".")); err == nil {
		t.Fatal("tampered token should fail verification")
	}
}
