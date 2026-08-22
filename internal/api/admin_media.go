package api

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/gin-gonic/gin"
)

// 管理端图片上传（产品封面 / 功能点配图）：存本地磁盘，数据库只存返回的 URL；
// 未来迁 OSS 时只需把 URL 指向 OSS，接口不变。
// 文件名随机生成、换图即换名，因此 /uploads 静态服务可按 immutable 永久缓存。

const maxImageBytes = 5 << 20 // 5MB

// UploadAppSubdir 上传图片的本地子目录，同时构成对外 URL 前缀 /uploads/apps/；
// main.go 的静态挂载与这里共用，避免目录与 URL 各写一份后漂移。
const UploadAppSubdir = "apps"

// imageExts 由嗅探出的真实 Content-Type 决定扩展名，不信任上传方声明的类型
var imageExts = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/webp": ".webp",
	"image/gif":  ".gif",
}

// adminUploadMedia POST /api/v1/admin/media（multipart，字段 file）
func (s *Server) adminUploadMedia(c *gin.Context) {
	// 解析 multipart 前先按 Content-Length 拒绝超大请求体，避免整包落盘临时文件；
	// Content-Length 未知（chunked，值为 -1）时预检失效，由 MaxBytesReader 在读取时兜底截断
	if n := c.Request.ContentLength; n > maxImageBytes+64<<10 {
		s.apiError(c, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "图片不能超过 5MB")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxImageBytes+64<<10)
	fileHeader, err := c.FormFile("file")
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			s.apiError(c, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "图片不能超过 5MB")
			return
		}
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", "缺少 file 字段")
		return
	}
	if fileHeader.Size > maxImageBytes {
		s.apiError(c, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "图片不能超过 5MB")
		return
	}
	f, err := fileHeader.Open()
	if err != nil {
		s.serverError(c, err)
		return
	}
	defer f.Close()

	// 读前 512 字节嗅探真实类型
	head, err := io.ReadAll(io.LimitReader(f, 512))
	if err != nil {
		s.serverError(c, err)
		return
	}
	ext, ok := imageExts[http.DetectContentType(head)]
	if !ok {
		s.apiError(c, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "仅支持 PNG / JPEG / WebP / GIF 图片")
		return
	}

	dir := filepath.Join(s.Cfg.UploadDir, UploadAppSubdir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		s.serverError(c, err)
		return
	}
	name := randomHex(16) + ext
	out, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		s.serverError(c, err)
		return
	}
	defer out.Close()
	if _, err := out.Write(head); err != nil {
		s.serverError(c, err)
		return
	}
	if _, err := io.Copy(out, f); err != nil { // 写入剩余内容
		s.serverError(c, err)
		return
	}

	c.JSON(http.StatusCreated, gin.H{"url": "/uploads/" + UploadAppSubdir + "/" + name})
}

func randomHex(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}
