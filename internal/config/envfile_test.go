package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadEnvFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env.dev")
	content := `# 注释
ENVFILE_TEST_PORT=1234
ENVFILE_TEST_TITLE="hello world"
ENVFILE_TEST_URL=https://example.test/a?b=c
ENVFILE_TEST_PRESET=from-file
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	presetKey := "ENVFILE_TEST_PRESET"
	t.Setenv(presetKey, "existing")

	keys := []string{"ENVFILE_TEST_PORT", "ENVFILE_TEST_TITLE", "ENVFILE_TEST_URL"}
	for _, key := range keys {
		os.Unsetenv(key)
		t.Cleanup(func() {
			os.Unsetenv(key)
		})
	}

	loadEnvFile(path)

	if got := os.Getenv("ENVFILE_TEST_PORT"); got != "1234" {
		t.Fatalf("PORT 期望 1234，实际 %q", got)
	}
	if got := os.Getenv("ENVFILE_TEST_TITLE"); got != "hello world" {
		t.Fatalf("TITLE 期望 hello world，实际 %q", got)
	}
	if got := os.Getenv("ENVFILE_TEST_URL"); got != "https://example.test/a?b=c" {
		t.Fatalf("URL 期望保留等号，实际 %q", got)
	}
	if got := os.Getenv(presetKey); got != "existing" {
		t.Fatalf("已存在的环境变量不应被覆盖，实际 %q", got)
	}
}
