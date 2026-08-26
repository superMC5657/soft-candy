package analytics

import (
	"context"
	"errors"
	"log"
	"sync"
	"sync/atomic"
	"time"
)

// ErrQueueClosed 表示重试队列已关闭（进程关停中），不再接收新事件。
var ErrQueueClosed = errors.New("analytics queue closed")

// OutboxConfig 控制埋点失败重试队列的参数，零值使用默认值（见 NewPersistentQueue）。
type OutboxConfig struct {
	Workers      int                            // 并发 worker 数，默认 1
	MaxAttempts  int                            // 单条事件最大投递尝试次数（含首次），默认 5
	RetryBase    time.Duration                  // 首次失败退避时长，默认 1s，之后每次翻倍
	RetryMax     time.Duration                  // 退避时长上限，默认 5 分钟
	Lease        time.Duration                  // 认领租约时长，默认 1 分钟（防多 worker / 崩溃后重复投递）
	PollInterval time.Duration                  // worker 轮询间隔，默认 1 秒
	OnDropped    func(e QueuedEvent, err error) // 超限丢弃回调，默认记日志
}

// PersistentQueue 是落库的埋点失败重试队列：tracking_events 落库失败时先把事件写入
// analytics_outbox（Outbox）立即返回，后台 worker 周期性领取到期事件重新投递，
// 失败按指数退避写回 Outbox 供下次重试。
//
// 与「落库失败只记日志」的旧行为相比：进程重启 / 崩溃不丢排队中的事件，剩余事件留在
// Outbox，重启后 worker 继续认领投递；事件状态（pending / sent / dropped）与重试次数可查。
type PersistentQueue struct {
	sink   EventSink // 投递目标：把 canonical 事件再次落库（main 注入，绝不能回指本队列的入队函数）
	outbox Outbox
	cfg    OutboxConfig

	closed atomic.Bool
	stopCh chan struct{} // 关停信号，close 后 worker 退出
	wakeCh chan struct{} // 新事件入队唤醒信号（非阻塞）
	wg     sync.WaitGroup
}

// NewPersistentQueue 创建一个埋点失败重试队列并立即启动 worker。
func NewPersistentQueue(sink EventSink, outbox Outbox, cfg OutboxConfig) *PersistentQueue {
	if sink == nil {
		panic("analytics: NewPersistentQueue requires a non-nil sink")
	}
	if outbox == nil {
		panic("analytics: NewPersistentQueue requires a non-nil outbox")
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
		cfg.OnDropped = func(e QueuedEvent, err error) {
			log.Printf("[analytics] 埋点事件已超过最大重试次数，丢弃 id=%d deviceId=%s: %v", e.ID, e.DeviceID, err)
		}
	}
	q := &PersistentQueue{
		sink:   sink,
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

// Enqueue 把一条 canonical 事件写入 Outbox 待重试并立即返回；入队失败返回错误，
// 由调用方（组件 Sink）记日志——落库与入队同故障面时数据丢失不可避免，埋点仍尽力而为。
func (q *PersistentQueue) Enqueue(ctx context.Context, e Event) error {
	if q.closed.Load() {
		return ErrQueueClosed
	}
	receivedAt := e.ReceivedAt
	if receivedAt.IsZero() {
		receivedAt = time.Now()
	}
	if err := q.outbox.EnqueueEvent(ctx, QueuedEvent{
		AppID:         e.AppID,
		EventType:     e.EventType,
		DeviceID:      e.DeviceID,
		LicenseStatus: e.LicenseStatus,
		Version:       e.Version,
		OS:            e.OS,
		Arch:          e.Arch,
		EventAt:       e.EventAt,
		ReceivedAt:    receivedAt,
		Payload:       e.Payload,
		NextAt:        time.Now(),
	}); err != nil {
		return err
	}
	// 非阻塞唤醒 worker，减少入队到投递的延迟
	select {
	case q.wakeCh <- struct{}{}:
	default:
	}
	return nil
}

// Close 停止接收新事件并等待 worker 退出；未投递的事件留在 Outbox，下次启动续投。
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
		log.Printf("[analytics] 关停超时，worker 未退出；未投递事件留在 outbox，下次启动续投")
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
			// 关停前再排空一轮到期事件（尽力而为，剩余留库）
			q.drain()
			return
		case <-ticker.C:
		case <-q.wakeCh:
		}
	}
}

// drain 领取并投递一批到期事件。
func (q *PersistentQueue) drain() {
	const batchSize = 32
	events, err := q.outbox.ClaimDueEvents(context.Background(), time.Now(), batchSize, q.cfg.Lease)
	if err != nil {
		log.Printf("[analytics] 领取待重试埋点事件失败: %v", err)
		return
	}
	for _, e := range events {
		q.deliverOne(e)
	}
}

func (q *PersistentQueue) deliverOne(e QueuedEvent) {
	if err := q.sink(context.Background(), e.Event()); err != nil {
		attempts := e.Attempts + 1
		dropped := attempts >= q.cfg.MaxAttempts
		nextAt := time.Now()
		if !dropped {
			backoff := q.cfg.RetryBase * time.Duration(1<<(attempts-1)) // 1s → 2s → 4s …
			if backoff > q.cfg.RetryMax {
				backoff = q.cfg.RetryMax
			}
			nextAt = nextAt.Add(backoff)
		}
		if merr := q.outbox.MarkEventFailed(context.Background(), e.ID, attempts, nextAt, dropped, err.Error()); merr != nil {
			log.Printf("[analytics] 记录投递失败状态出错 id=%d: %v", e.ID, merr)
		}
		if dropped {
			q.cfg.OnDropped(e, err)
		}
		return
	}
	if err := q.outbox.MarkEventSent(context.Background(), e.ID); err != nil {
		// 标记失败可能导致该事件稍后被重复投递，但已落库一次，埋点幂等可接受，仅记日志
		log.Printf("[analytics] 标记已落库出错 id=%d（可能重复投递）: %v", e.ID, err)
	}
}
