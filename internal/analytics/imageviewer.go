package analytics

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"time"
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

// ImageViewer 是按 image-viewer 埋点格式解析、打印日志并（可选）落库的小组件。
// Sink 非 nil 时，解析成功后会产出 canonical Event 交给 Sink 持久化；
// 落库失败只记日志不报错——埋点是尽力而为，存储故障不应阻塞客户端上报。
type ImageViewer struct {
	Out  io.Writer
	Sink EventSink
}

func NewImageViewer() *ImageViewer {
	return &ImageViewer{Out: os.Stdout}
}

func (c *ImageViewer) Name() string {
	return "image-viewer"
}

func (c *ImageViewer) Handle(ctx context.Context, req Request) error {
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
	if err != nil {
		return err
	}
	if c.Sink != nil {
		if err := c.Sink(ctx, Event{
			AppID:         req.AppID,
			EventType:     "session",
			DeviceID:      p.DeviceID,
			LicenseStatus: p.LicenseStatus,
			Version:       p.Version,
			OS:            p.OS,
			Arch:          p.Arch,
			EventAt:       time.Unix(p.SessionStart, 0),
			Payload:       req.Payload,
		}); err != nil {
			log.Printf("[analytics][image-viewer] app=%s 落库失败（忽略，不影响上报）: %v", req.AppSlug, err)
		}
	}
	return nil
}
