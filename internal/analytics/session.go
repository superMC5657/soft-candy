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

// SessionPayload 是各应用会话统计埋点的公共字段。
// 应用自有字段（如 z-ffmpeg 的 events / presets）不在协议解析范围内，
// 由 payload JSONB 原样保留，后续按需分析。
type SessionPayload struct {
	DeviceID      string `json:"deviceId"`
	LicenseStatus string `json:"licenseStatus"`
	Version       string `json:"version"`
	OS            string `json:"os"`
	Arch          string `json:"arch"`
	SessionStart  int64  `json:"sessionStart"`
	SessionEnd    int64  `json:"sessionEnd"`
}

// Session 是统一会话埋点组件：解析公共字段、打印日志并（可选）落库。
// 所有应用共用本组件（main.go 将其注册为 Registry 的 fallback，不按 slug 区分），
// 应用自有字段由 payload JSONB 原样保留、按需分析；协议差异较大的应用才需要专用 Component。
type Session struct {
	Out  io.Writer
	Sink EventSink
}

func NewSession() *Session {
	return &Session{Out: os.Stdout}
}

func (c *Session) Name() string {
	return "session"
}

func (c *Session) Handle(ctx context.Context, req Request) error {
	var p SessionPayload
	if err := json.Unmarshal(req.Payload, &p); err != nil {
		return fmt.Errorf("解析 %s 会话埋点失败: %w", req.AppSlug, err)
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
		"[analytics][session] app=%s deviceId=%s licenseStatus=%s version=%s os=%s arch=%s sessionStart=%d sessionEnd=%d duration=%ds\n",
		req.AppSlug, p.DeviceID, p.LicenseStatus, p.Version, p.OS, p.Arch,
		p.SessionStart, p.SessionEnd, duration,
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
			log.Printf("[analytics][session] app=%s 落库失败（忽略，不影响上报）: %v", req.AppSlug, err)
		}
	}
	return nil
}
