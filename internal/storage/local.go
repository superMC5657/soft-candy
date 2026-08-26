package storage

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// LocalUploader 把安装包写到 UPLOAD_DIR/binaries，并经 /uploads 静态服务访问。
// 这是无 OSS 凭据时的默认实现；接 OSS 后只需替换 Uploader，数据库仍只存 URL。
type LocalUploader struct {
	Dir       string
	URLPrefix string
	// BaseURL 是站点的对外地址（如 https://example.com）。非空时 Upload 返回
	// 绝对 URL，确保桌面客户端能直接解析 downloadUrl；为空时退回相对路径。
	BaseURL string
}

func (u *LocalUploader) Upload(_ context.Context, name, contentType string, size int64, r io.Reader) (string, error) {
	if u.Dir == "" {
		u.Dir = "uploads"
	}
	if u.URLPrefix == "" {
		u.URLPrefix = "/uploads"
	}
	dir := filepath.Join(u.Dir, "binaries")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	out, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer out.Close()
	if _, err := io.Copy(out, r); err != nil {
		return "", err
	}
	rel := strings.TrimSuffix(u.URLPrefix, "/") + "/binaries/" + name
	if u.BaseURL == "" {
		return rel, nil
	}
	return strings.TrimSuffix(u.BaseURL, "/") + rel, nil
}
