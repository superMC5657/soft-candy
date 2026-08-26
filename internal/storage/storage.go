package storage

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"strings"

	"soft-candy/internal/config"
)

// Uploader 是安装包上传存储抽象：当前有本地磁盘和阿里云 OSS 两种实现。
// Upload 返回可直接填入 app_versions.download_url 的公开 URL。
type Uploader interface {
	Upload(ctx context.Context, name string, contentType string, size int64, r io.Reader) (string, error)
}

// NewUploader 按配置构建上传器；缺省 local 方便本地联调与测试。
func NewUploader(cfg *config.Config) Uploader {
	if cfg.StorageDriver == "oss" {
		return &OssUploader{
			Bucket:       cfg.StorageOSSBucket,
			Endpoint:     cfg.StorageOSSEndpoint,
			AccessKeyID:  cfg.StorageOSSAccessKeyID,
			AccessSecret: cfg.StorageOSSAccessSecret,
			CDNBaseURL:   cfg.StorageOSSCDNBaseURL,
		}
	}
	return &LocalUploader{Dir: cfg.UploadDir, URLPrefix: "/uploads", BaseURL: cfg.SiteBaseURL}
}

// RandomName 生成随机文件名并保留原扩展名；换文件即换名，静态资源可安全长缓存。
func RandomName(ext string) string {
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	if ext == "" {
		ext = ".bin"
	}
	if !strings.HasPrefix(ext, ".") || strings.ContainsAny(ext, `/\`) || len(ext) > 10 {
		ext = ".bin"
	}
	return hex.EncodeToString(buf) + ext
}
