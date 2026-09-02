package store

import (
	"testing"
)

func TestNormalizeOS(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		// Windows
		{"Windows 11 Pro (build 26100)", "Windows"},
		{"Windows 10 Pro (build 19045)", "Windows"},
		{"Windows 10 (19045)", "Windows"},
		{"Windows 10 Home", "Windows"},
		{"Windows", "Windows"},
		{"Win11", "Windows"},
		{"Win 10", "Windows"},
		{"win64", "Windows"},
		{"win32", "Windows"},
		{"win-x64", "Windows"},
		{"win_x64", "Windows"},
		{"Microsoft Windows 11 Home", "Windows"},
		{"中文Windows", "Windows"},

		// Linux
		{"Linux 6.8.0-generic", "Linux"},
		{"Ubuntu 22.04.4 LTS", "Linux"},
		{"Debian GNU/Linux 12", "Linux"},
		{"CentOS 7", "Linux"},
		{"Arch Linux", "Linux"},
		{"Fedora 39", "Linux"},
		{"Alpine Linux v3.19", "Linux"},
		{"Deepin 23", "Linux"},
		{"Kylin V10", "Linux"},
		{"UOS 20", "Linux"},
		{"openEuler 22.03", "Linux"},
		{"Rocky Linux 9", "Linux"},
		{"AlmaLinux 9", "Linux"},
		{"Kali GNU/Linux", "Linux"},
		{"NixOS 23.11", "Linux"},
		{"统信UOS", "Linux"},
		{"麒麟Kylin", "Linux"},
		{"统信UOSer", "Other"},

		// Apple (macOS / Darwin)
		{"macOS 14.5 Sonoma", "Apple"},
		{"macOS", "Apple"},
		{"Mac OS X 10.15", "Apple"},
		{"OS X 10.11", "Apple"},
		{"OSX 10.10", "Apple"},
		{"Darwin 23.5.0", "Apple"},
		{"Apple M2 Mac", "Apple"},

		// Android
		{"Android 14", "Android"},
		{"Android14", "Android"},
		{"Android", "Android"},
		{"android-arm64", "Android"},

		// IOS
		{"iOS 17.5.1", "IOS"},
		{"iOS", "IOS"},
		{"iPadOS 17.5", "IOS"},
		{"iPhone 15 Pro", "IOS"},

		// 空值与未识别（统一归入 Other）
		{"", "Other"},
		{"   ", "Other"},
		{"FreeBSD 14.0", "Other"},
		{"Solaris 11", "Other"},
	}

	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			got := NormalizeOS(tc.input)
			if got != tc.want {
				t.Errorf("NormalizeOS(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}
