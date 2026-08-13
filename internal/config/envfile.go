package config

import (
	"os"
	"strings"
)

// loadEnvFiles 加载项目根目录的 .env 基础文件，再按 APP_ENV 加载对应的 .env.<APP_ENV>。
// 已存在的环境变量优先，便于 systemd 或手动 export 覆盖文件值。
func loadEnvFiles() {
	loadEnvFile(".env")
	if appEnv := os.Getenv("APP_ENV"); appEnv != "" {
		loadEnvFile(".env." + appEnv)
	}
}

// loadEnvFile 仅解析简单的 KEY=VALUE 格式，支持注释、引号和值内等号。
func loadEnvFile(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key == "" {
			continue
		}
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		value = trimQuotes(value)
		_ = os.Setenv(key, value)
	}
}

func trimQuotes(value string) string {
	if len(value) >= 2 {
		if value[0] == '"' && value[len(value)-1] == '"' {
			return value[1 : len(value)-1]
		}
		if value[0] == '\'' && value[len(value)-1] == '\'' {
			return value[1 : len(value)-1]
		}
	}
	return value
}
