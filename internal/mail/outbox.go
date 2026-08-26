package mail

import (
	"context"
	"time"
)

// QueuedMail 是持久化邮件队列中的一封待发邮件。
type QueuedMail struct {
	ID       int64     // Outbox 主键，用于 MarkSent / MarkFailed 定位
	To       string
	Subject  string
	Body     string
	Attempts int       // 已尝试次数（不含当前这次）
	NextAt   time.Time // 最早可发送时间；失败退避由它表达
}

// Outbox 是邮件队列的持久化抽象（共识第 5 节邮件队列演进）：
// Send 先落库、进程重启/崩溃不丢邮件。生产由 store.PostgresStore 实现，
// 本地联调或测试可用内存实现。
type Outbox interface {
	// Enqueue 落库一封待发邮件。
	Enqueue(ctx context.Context, m QueuedMail) error
	// ClaimDue 原子领取 next_at <= now 的待发邮件（最多 limit 条），并把其 next_at
	// 推进到 now + lease 作为租约，保证多 worker 或崩溃重启后不会重复发送 / 永久卡死。
	ClaimDue(ctx context.Context, now time.Time, limit int, lease time.Duration) ([]QueuedMail, error)
	// MarkSent 标记邮件已成功发送。
	MarkSent(ctx context.Context, id int64) error
	// MarkFailed 记录一次发送失败：attempts 为累计尝试次数，nextAt 为下次重试时间；
	// dropped 为 true 时置为终态（不再重试），否则保持 pending 等待重试。
	MarkFailed(ctx context.Context, id int64, attempts int, nextAt time.Time, dropped bool, errMsg string) error
}
