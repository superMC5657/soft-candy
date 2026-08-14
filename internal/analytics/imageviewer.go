package analytics

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
)

// ImageViewerPayload 对应 image-viewer 当前会话统计埋点。
// 协议字段见 image-viewer docs/埋点协议-analytics.md。
type ImageViewerPayload struct {
	DeviceID      string           `json:"deviceId"`
	LicenseStatus string           `json:"licenseStatus"`
	Version       string           `json:"version"`
	OS            string           `json:"os"`
	Arch          string           `json:"arch"`
	SessionStart  int64            `json:"sessionStart"`
	SessionEnd    int64            `json:"sessionEnd"`
	ImagesViewed  int64            `json:"imagesViewed"`
	UniqueImages  int64            `json:"uniqueImages"`
	Formats       map[string]int64 `json:"formats"`
	FoldersViewed int64            `json:"foldersViewed"`
	CacheLevel    int              `json:"cacheLevel"`
}

// ImageViewer 是按 image-viewer 埋点格式解析并打印日志的小组件。
type ImageViewer struct {
	Out io.Writer
}

func NewImageViewer() *ImageViewer {
	return &ImageViewer{Out: os.Stdout}
}

func (c *ImageViewer) Name() string {
	return "image-viewer"
}

func (c *ImageViewer) Handle(_ context.Context, req Request) error {
	var p ImageViewerPayload
	if err := json.Unmarshal(req.Payload, &p); err != nil {
		return fmt.Errorf("解析 image-viewer 埋点失败: %w", err)
	}
	duration := p.SessionEnd - p.SessionStart
	if duration < 0 {
		duration = 0
	}
	out := c.Out
	if out == nil {
		out = os.Stdout
	}
	_, err := fmt.Fprintf(out,
		"[analytics][image-viewer] app=%s deviceId=%s licenseStatus=%s version=%s os=%s arch=%s sessionStart=%d sessionEnd=%d duration=%ds imagesViewed=%d uniqueImages=%d foldersViewed=%d cacheLevel=%d formats=%v\n",
		req.AppSlug, p.DeviceID, p.LicenseStatus, p.Version, p.OS, p.Arch,
		p.SessionStart, p.SessionEnd, duration, p.ImagesViewed, p.UniqueImages,
		p.FoldersViewed, p.CacheLevel, p.Formats,
	)
	return err
}
