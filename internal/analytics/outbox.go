package analytics

import (
	"context"
	"time"
)

// QueuedEvent 是 analytics_outbox（埋点失败重试队列）中的一条待重试事件。
// tracking_events 落库失败时入队，后台 worker 领取后按 Event 重新投递；
// 字段即 canonical Event + 队列元数据，供管理端查看状态与失败原因。
type QueuedEvent struct {
	ID            int64      `json:"id"` // Outbox 主键，用于 MarkEventSent / MarkEventFailed 定位
	AppID         int64      `json:"-"`
	AppSlug       string     `json:"appSlug,omitempty"` // 仅管理端列表返回（List 实现 join 反查），入队/投递不需要
	EventType     string     `json:"eventType"`
	DeviceID      string     `json:"deviceId"`
	LicenseStatus string     `json:"licenseStatus"`
	Version       string     `json:"version"`
	OS            string     `json:"os"`
	Arch          string     `json:"arch"`
	EventAt       time.Time  `json:"eventAt"`           // 事件发生时间（客户端上报）
	ReceivedAt    time.Time  `json:"receivedAt"`        // 服务端接收时间
	Payload       []byte     `json:"payload,omitempty"` // 应用原始负载 JSON（列表接口不回传，避免大字段）
	Attempts      int        `json:"attempts"`          // 已尝试次数（不含当前这次）
	Status        string     `json:"status"`            // pending | sent | dropped
	NextAt        time.Time  `json:"nextAt"`            // 最早可重试时间；失败退避由它表达
	LastError     string     `json:"lastError"`         // 最近一次投递失败原因
	CreatedAt     time.Time  `json:"createdAt"`
	SentAt        *time.Time `json:"sentAt,omitempty"`
}

// Event 把队列条目还原为 canonical 事件，供 worker 投递（重放落库）。
func (q QueuedEvent) Event() Event {
	return Event{
		AppID:         q.AppID,
		EventType:     q.EventType,
		DeviceID:      q.DeviceID,
		LicenseStatus: q.LicenseStatus,
		Version:       q.Version,
		OS:            q.OS,
		Arch:          q.Arch,
		EventAt:       q.EventAt,
		ReceivedAt:    q.ReceivedAt,
		Payload:       q.Payload,
	}
}

// Outbox 是埋点失败重试队列的持久化抽象（设计见 docs/tracking-design.md §6.1，
// 模式对齐邮件 outbox，见 docs/adr/0002-persistent-mail-outbox.md）：
// canonical 事件落库 tracking_events 失败时先写入 outbox、进程重启/崩溃不丢排队事件。
// 生产由 store.PostgresStore 实现，本地联调或测试可用内存实现。
type Outbox interface {
	// EnqueueEvent 入队一条待重试事件。
	EnqueueEvent(ctx context.Context, e QueuedEvent) error
	// ClaimDueEvents 原子领取 next_at <= now 的待重试事件（最多 limit 条），并把其
	// next_at 推进到 now + lease 作为租约，保证多 worker 或崩溃重启后不会重复投递 / 永久卡死。
	ClaimDueEvents(ctx context.Context, now time.Time, limit int, lease time.Duration) ([]QueuedEvent, error)
	// MarkEventSent 标记事件已成功落库。
	MarkEventSent(ctx context.Context, id int64) error
	// MarkEventFailed 记录一次投递失败：attempts 为累计尝试次数，nextAt 为下次重试时间；
	// dropped 为 true 时置为终态（不再重试），否则保持 pending 等待重试。
	MarkEventFailed(ctx context.Context, id int64, attempts int, nextAt time.Time, dropped bool, errMsg string) error
}
