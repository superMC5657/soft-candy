package mail

import (
	"context"
	"log"
	"sync"
	"sync/atomic"
	"time"
)

// PersistentQueue 是落库的异步发信队列：Send 先把邮件写入 Outbox（数据库）立即返回，
// 后台 worker 周期性领取到期邮件发送，失败按指数退避写回 Outbox 供下次重试。
//
// 与内存版 Queue 的区别：进程重启 / 崩溃不丢邮件，未发送的邮件留在 Outbox，
// 重启后 worker 继续认领发送；邮件状态（pending / sent / dropped）与重试次数可查。
type PersistentQueue struct {
	sender Sender
	outbox Outbox
	cfg    QueueConfig

	closed atomic.Bool
	stopCh chan struct{} // 关停信号，close 后 worker 退出
	wakeCh chan struct{} // 新邮件入队唤醒信号（非阻塞）
	wg     sync.WaitGroup
}

// NewPersistentQueue 创建一个持久化发信队列并立即启动 worker。
func NewPersistentQueue(sender Sender, outbox Outbox, cfg QueueConfig) *PersistentQueue {
	if sender == nil {
		panic("mail: NewPersistentQueue requires a non-nil sender")
	}
	if outbox == nil {
		panic("mail: NewPersistentQueue requires a non-nil outbox")
	}
	apply := func(v, def int) int {
		if v <= 0 {
			return def
		}
		return v
	}
	cfg.Workers = apply(cfg.Workers, 1)
	cfg.MaxAttempts = apply(cfg.MaxAttempts, 5)
	if cfg.RetryBase <= 0 {
		cfg.RetryBase = time.Second
	}
	if cfg.RetryMax <= 0 {
		cfg.RetryMax = 5 * time.Minute
	}
	if cfg.Lease <= 0 {
		cfg.Lease = time.Minute
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = time.Second
	}
	if cfg.OnDropped == nil {
		cfg.OnDropped = func(to, subject string, err error) {
			log.Printf("[mail] 邮件已超过最大重试次数，丢弃 to=%s subject=%q: %v", to, subject, err)
		}
	}
	q := &PersistentQueue{
		sender: sender,
		outbox: outbox,
		cfg:    cfg,
		stopCh: make(chan struct{}),
		wakeCh: make(chan struct{}, 1),
	}
	for i := 0; i < cfg.Workers; i++ {
		q.wg.Add(1)
		go q.worker()
	}
	return q
}

// Name 透传底层发送器的名字，供启动日志与调试使用。
func (q *PersistentQueue) Name() string { return q.sender.Name() }

// Send 先把邮件落库（Outbox）再返回；落库失败返回错误，由调用方记日志
// （邮件为辅助送达通道，页面展示为主）。入队成功不代表发送成功。
func (q *PersistentQueue) Send(ctx context.Context, to, subject, body string) error {
	if q.closed.Load() {
		return ErrQueueClosed
	}
	if err := q.outbox.Enqueue(ctx, QueuedMail{To: to, Subject: subject, Body: body, NextAt: time.Now()}); err != nil {
		return err
	}
	// 非阻塞唤醒 worker，减少入队到发送的延迟
	select {
	case q.wakeCh <- struct{}{}:
	default:
	}
	return nil
}

// Close 停止接收新邮件并等待 worker 退出；未发送的邮件留在 Outbox，下次启动续发。
func (q *PersistentQueue) Close(ctx context.Context) {
	if !q.closed.CompareAndSwap(false, true) {
		return
	}
	close(q.stopCh)
	done := make(chan struct{})
	go func() {
		q.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		log.Printf("[mail] 关停超时，worker 未退出；未发送邮件留在 outbox，下次启动续发")
	}
}

func (q *PersistentQueue) worker() {
	defer q.wg.Done()
	ticker := time.NewTicker(q.cfg.PollInterval)
	defer ticker.Stop()
	for {
		q.drain()
		select {
		case <-q.stopCh:
			// 关停前再排空一轮到期邮件（尽力而为，剩余留库）
			q.drain()
			return
		case <-ticker.C:
		case <-q.wakeCh:
		}
	}
}

// drain 领取并发送一批到期邮件。
func (q *PersistentQueue) drain() {
	const batchSize = 32
	mails, err := q.outbox.ClaimDue(context.Background(), time.Now(), batchSize, q.cfg.Lease)
	if err != nil {
		log.Printf("[mail] 领取待发邮件失败: %v", err)
		return
	}
	for _, m := range mails {
		q.sendOne(m)
	}
}

func (q *PersistentQueue) sendOne(m QueuedMail) {
	if err := q.sender.Send(context.Background(), m.To, m.Subject, m.Body); err != nil {
		attempts := m.Attempts + 1
		dropped := attempts >= q.cfg.MaxAttempts
		nextAt := time.Now()
		if !dropped {
			backoff := q.cfg.RetryBase * time.Duration(1<<(attempts-1)) // 1s → 2s → 4s …
			if backoff > q.cfg.RetryMax {
				backoff = q.cfg.RetryMax
			}
			nextAt = nextAt.Add(backoff)
		}
		if merr := q.outbox.MarkFailed(context.Background(), m.ID, attempts, nextAt, dropped, err.Error()); merr != nil {
			log.Printf("[mail] 记录发送失败状态出错 id=%d: %v", m.ID, merr)
		}
		if dropped {
			q.cfg.OnDropped(m.To, m.Subject, err)
		}
		return
	}
	if err := q.outbox.MarkSent(context.Background(), m.ID); err != nil {
		// 标记失败可能导致该邮件稍后被重复发送，但内容已送达，仅记日志
		log.Printf("[mail] 标记已发送出错 id=%d（可能重复发送）: %v", m.ID, err)
	}
}
