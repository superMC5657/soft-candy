package config

import "testing"

func TestLoadTOTPEnabledDefault(t *testing.T) {
	t.Setenv("ADMIN_TOTP_ENABLED", "")
	if !Load().AdminTOTPEnabled {
		t.Fatal("默认应开启 TOTP 动态码")
	}
}

func TestLoadTOTPEnabledFalse(t *testing.T) {
	t.Setenv("ADMIN_TOTP_ENABLED", "false")
	if Load().AdminTOTPEnabled {
		t.Fatal("ADMIN_TOTP_ENABLED=false 时应关闭 TOTP 动态码")
	}
}
