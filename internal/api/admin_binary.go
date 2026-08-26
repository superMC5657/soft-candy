package api

import (
	"errors"
	"io"
	"net/http"
	"path/filepath"

	"github.com/gin-gonic/gin"

	"soft-candy/internal/storage"
)

// maxBinaryBytes 是安装包上传上限（2GB，覆盖当前 Windows 安装包）。
const maxBinaryBytes = 2 << 30

// adminUploadBinary 上传安装包到配置的存储（local / OSS），返回可填入版本发布表单的 downloadUrl。
// 数据库仍只存元信息与 URL，与共识第 4 节保持一致。
func (s *Server) adminUploadBinary(c *gin.Context) {
	if s.Storage == nil {
		s.serverError(c, errors.New("存储上传器未初始化"))
		return
	}
	if n := c.Request.ContentLength; n > maxBinaryBytes+64<<10 {
		s.apiError(c, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "安装包不能超过 2GB")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBinaryBytes+64<<10)
	fileHeader, err := c.FormFile("file")
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			s.apiError(c, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "安装包不能超过 2GB")
			return
		}
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", "缺少 file 字段")
		return
	}
	if fileHeader.Size <= 0 {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_FILE", "安装包不能为空")
		return
	}
	f, err := fileHeader.Open()
	if err != nil {
		s.serverError(c, err)
		return
	}
	defer f.Close()

	contentType := fileHeader.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	name := storage.RandomName(filepath.Ext(filepath.Base(fileHeader.Filename)))
	url, err := s.Storage.Upload(c.Request.Context(), name, contentType, fileHeader.Size, io.Reader(f))
	if err != nil {
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"url": url})
}
