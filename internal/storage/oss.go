package storage

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// OssUploader 使用阿里云 OSS REST API（PUT Object）上传安装包，返回 CDN 或 OSS 公开 URL。
// 凭据只读环境变量，不落库；SDK 不引入额外依赖，签名规则见阿里云 OSS 文档。
type OssUploader struct {
	Bucket       string
	Endpoint     string // 例如 https://oss-cn-hangzhou.aliyuncs.com（不含 bucket）
	AccessKeyID  string
	AccessSecret string
	CDNBaseURL   string
}

func (u *OssUploader) Upload(ctx context.Context, name, contentType string, size int64, r io.Reader) (string, error) {
	if u.Bucket == "" || u.AccessKeyID == "" || u.AccessSecret == "" {
		return "", fmt.Errorf("OSS 未配置完整（需要 bucket / access key）")
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	key := "binaries/" + name
	endpoint := strings.TrimSuffix(u.Endpoint, "/")
	if !strings.Contains(endpoint, "://") {
		endpoint = "https://" + endpoint
	}
	date := time.Now().UTC().Format(http.TimeFormat)
	resource := "/" + u.Bucket + "/" + key
	canonical := "PUT\n\n" + contentType + "\n" + date + "\n" + resource
	mac := hmac.New(sha1.New, []byte(u.AccessSecret))
	_, _ = mac.Write([]byte(canonical))
	signature := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	url := endpoint + "/" + u.Bucket + "/" + key
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, r)
	if err != nil {
		return "", err
	}
	req.Header.Set("Date", date)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "OSS "+u.AccessKeyID+":"+signature)
	req.ContentLength = size

	client := &http.Client{Timeout: 15 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("OSS 上传失败: %s %s", resp.Status, strings.TrimSpace(string(body)))
	}

	base := strings.TrimSuffix(u.CDNBaseURL, "/")
	if base == "" {
		base = endpoint + "/" + u.Bucket
	}
	return base + "/" + key, nil
}
