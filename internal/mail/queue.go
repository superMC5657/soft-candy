package mail

import (
	"context"
	"errors"
	"log"
	"sync"
	"sync/atomic"
	"time"
)

// ErrQueueClosed 表示队列已关闭（进程关停中），不再接收新邮件。
var ErrQueueClosed = errors.New("mail queue closed")

// QueueConfig 控制异步发信队列的参数，零值使用默认值（见 NewQueue）。
type QueueConfig struct {
	Capacity    int                                 // 队列容量，默认 1024
	Workers     int                                 // 并发 worker 数，默认 1（SMTP 单连接串行发送最稳）
	MaxAttempts int                                 // 单个邮件最大尝试次数（含首次），默认 5
	RetryBase   time.Duration                       // 首次失败退避时长，默认 1s，之后每次翻倍
	RetryMax    time.Duration                       // 退避时长上限，默认 5 分钟
	OnDropped   func(to, subject string, err error) // 超限丢弃回调，默认记日志

	// 以下字段仅 PersistentQueue（落库队列）使用，内存 Queue 忽略：
	Lease        time.Duration // 认领租约时长，默认 1 分钟（防多 worker / 崩溃后重复发送）
	PollInterval time.Duration // worker 轮询间隔，默认 1 秒
}

// Queue 是异步发信队列：包装底层 Sender，Send 只负责入队并立即返回，
// 后台 worker 串行发送，失败按指数退避重试，超过 MaxAttempts 丢弃。
//
// 边界（有意设计）：队列在内存中，进程退出时未发送/未重试完的邮件会丢失；
// 由于支付回调等场景下邮件只是辅助送达通道（页面展示为主），可接受此取舍，
// 后续如需要可升级为基于数据库的持久化队列。
type Queue struct {
	sender Sender
	cfg    QueueConfig
	ch     chan queuedMail
	closed atomic.Bool
	sendMu sync.Mutex // 序列化入队与 Close，避免任何发送落在已关闭 channel 上
	wg     sync.WaitGroup
}

type queuedMail struct {
	to, subject, body string
	attempts          int
	nextAt            time.Time // 重试的最早发送时间（首次为零值）
}

// NewQueue 创建一个异步发信队列并立即启动 worker。
func NewQueue(sender Sender, cfg QueueConfig) *Queue {
	if sender == nil {
		panic("mail: NewQueue requires a non-nil sender")
	}
	apply := func(v, def int) int {
		if v <= 0 {
			return def
		}
		return v
	}
	cfg.Capacity = apply(cfg.Capacity, 1024)
	cfg.Workers = apply(cfg.Workers, 1)
	cfg.MaxAttempts = apply(cfg.MaxAttempts, 5)
	if cfg.RetryBase <= 0 {
		cfg.RetryBase = time.Second
	}
	if cfg.RetryMax <= 0 {
		cfg.RetryMax = 5 * time.Minute
	}
	if cfg.OnDropped == nil {
		cfg.OnDropped = func(to, subject string, err error) {
			log.Printf("[mail] 邮件已超过最大重试次数，丢弃 to=%s subject=%q: %v", to, subject, err)
		}
	}
	q := &Queue{sender: sender, cfg: cfg, ch: make(chan queuedMail, cfg.Capacity)}
	for i := 0; i < cfg.Workers; i++ {
		q.wg.Add(1)
		go q.worker()
	}
	return q
}

// Send 把邮件放入队列立即返回；仅队列已关闭时返回 ErrQueueClosed。
// 入队成功不代表发送成功，发送结果由 worker 决定（重试或丢弃）。
func (q *Queue) Send(_ context.Context, to, subject, body string) error {
	q.sendMu.Lock()
	defer q.sendMu.Unlock()
	if q.closed.Load() {
		return ErrQueueClosed
	}
	select {
	case q.ch <- queuedMail{to: to, subject: subject, body: body}:
		return nil
	default:
		// 队列满：记录日志并丢弃，避免阻塞支付回调等关键路径
		log.Printf("[mail] 队列已满，丢弃邮件 to=%s subject=%q", to, subject)
		return errors.New("mail queue full")
	}
}

// Name 透传底层发送器的名字，供启动日志与调试使用。
func (q *Queue) Name() string { return q.sender.Name() }

// Close 优雅关停：停止接收新邮件，等待 worker 把队列中已入队的邮件发送完
// （含重试），最多等待 ctx 超时；超时后剩余邮件丢弃。
func (q *Queue) Close(ctx context.Context) {
	q.sendMu.Lock()
	if !q.closed.CompareAndSwap(false, true) {
		q.sendMu.Unlock()
		return
	}
	close(q.ch)
	q.sendMu.Unlock()
	done := make(chan struct{})
	go func() {
		q.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		log.Printf("[mail] 关停超时，队列中剩余邮件丢弃（to 未全部送达）")
	}
}

func (q *Queue) worker() {
	defer q.wg.Done()
	for m := range q.ch {
		if wait := time.Until(m.nextAt); wait > 0 {
			time.Sleep(wait)
		}
		if err := q.sender.Send(context.Background(), m.to, m.subject, m.body); err != nil {
			m.attempts++
			if m.attempts >= q.cfg.MaxAttempts {
				q.cfg.OnDropped(m.to, m.subject, err)
				continue
			}
			// 指数退避后放回队尾重试；队列已满或已关闭时丢弃
			backoff := q.cfg.RetryBase * time.Duration(1<<(m.attempts-1)) // 1s → 2s → 4s …
			if backoff > q.cfg.RetryMax {
				backoff = q.cfg.RetryMax
			}
			m.nextAt = time.Now().Add(backoff)
			q.sendMu.Lock()
			if q.closed.Load() {
				q.sendMu.Unlock()
				q.cfg.OnDropped(m.to, m.subject, ErrQueueClosed)
				continue
			}
			select {
			case q.ch <- m:
				q.sendMu.Unlock()
			default:
				q.sendMu.Unlock()
				q.cfg.OnDropped(m.to, m.subject, errors.New("retry queue full"))
			}
		}
	}
}
