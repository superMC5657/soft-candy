package mail

import (
	"context"
	"errors"
	"sort"
	"sync"
	"testing"
	"time"
)

// outboxMail 是 memoryOutbox 内部条目：QueuedMail + 持久化状态。
type outboxMail struct {
	QueuedMail
	status  string // pending | sent | dropped
	lastErr string
}

// memoryOutbox 测试用内存 Outbox，语义对齐 Postgres 实现（认领推进租约、状态机）。
type memoryOutbox struct {
	mu     sync.Mutex
	nextID int64
	mails  map[int64]*outboxMail
}

func newMemoryOutbox() *memoryOutbox {
	return &memoryOutbox{mails: map[int64]*outboxMail{}}
}

func (o *memoryOutbox) Enqueue(_ context.Context, m QueuedMail) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.nextID++
	m.ID = o.nextID
	o.mails[m.ID] = &outboxMail{QueuedMail: m, status: "pending"}
	return nil
}

func (o *memoryOutbox) ClaimDue(_ context.Context, now time.Time, limit int, lease time.Duration) ([]QueuedMail, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	ids := make([]int64, 0, len(o.mails))
	for id := range o.mails {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	var out []QueuedMail
	for _, id := range ids {
		if len(out) >= limit {
			break
		}
		m := o.mails[id]
		if m.status == "pending" && !m.NextAt.After(now) {
			out = append(out, m.QueuedMail)
			m.NextAt = now.Add(lease) // 推进租约
		}
	}
	return out, nil
}

func (o *memoryOutbox) MarkSent(_ context.Context, id int64) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if m, ok := o.mails[id]; ok {
		m.status = "sent"
	}
	return nil
}

func (o *memoryOutbox) MarkFailed(_ context.Context, id int64, attempts int, nextAt time.Time, dropped bool, errMsg string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if m, ok := o.mails[id]; ok {
		m.Attempts = attempts
		m.NextAt = nextAt
		m.lastErr = errMsg
		if dropped {
			m.status = "dropped"
		} else {
			m.status = "pending"
		}
	}
	return nil
}

func (o *memoryOutbox) statusCount(status string) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := 0
	for _, m := range o.mails {
		if m.status == status {
			n++
		}
	}
	return n
}

func (o *memoryOutbox) get(id int64) outboxMail {
	o.mu.Lock()
	defer o.mu.Unlock()
	return *o.mails[id]
}

func persistentConfig() QueueConfig {
	cfg := fastQueueConfig()
	cfg.PollInterval = 2 * time.Millisecond
	cfg.Lease = 20 * time.Millisecond
	return cfg
}

// TestPersistentQueueDeliversAndMarksSent 验证入队落库后 worker 异步送达并置 sent。
func TestPersistentQueueDeliversAndMarksSent(t *testing.T) {
	f := &fakeSender{}
	ob := newMemoryOutbox()
	q := NewPersistentQueue(f, ob, persistentConfig())
	defer q.Close(context.Background())

	if err := q.Send(context.Background(), "a@example.com", "主题", "正文"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	waitFor(t, func() bool { return f.count() == 1 })
	if got := f.last(); got.to != "a@example.com" || got.subject != "主题" || got.body != "正文" {
		t.Errorf("送达内容 = %+v, want 参数完整", got)
	}
	waitFor(t, func() bool { return ob.statusCount("sent") == 1 })
	if ob.get(1).status != "sent" {
		t.Errorf("outbox 状态 = %s, want sent", ob.get(1).status)
	}
}

// TestPersistentQueueRetriesThenSucceeds 验证失败退避重试：前 2 次失败、第 3 次成功并置 sent。
func TestPersistentQueueRetriesThenSucceeds(t *testing.T) {
	f := &fakeSender{failures: 2}
	ob := newMemoryOutbox()
	q := NewPersistentQueue(f, ob, persistentConfig())
	defer q.Close(context.Background())

	if err := q.Send(context.Background(), "b@example.com", "重试", "正文"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	waitFor(t, func() bool { return f.count() == 3 })
	waitFor(t, func() bool { return ob.statusCount("sent") == 1 })
	if got := ob.get(1).Attempts; got != 2 {
		t.Errorf("成功前的失败次数 = %d, want 2", got)
	}
}

// TestPersistentQueueDropsAfterMaxAttempts 验证超限丢弃：一直失败只尝试 MaxAttempts 次并置 dropped。
func TestPersistentQueueDropsAfterMaxAttempts(t *testing.T) {
	f := &fakeSender{failures: 1 << 30}
	var mu sync.Mutex
	var dropped []string
	cfg := persistentConfig()
	cfg.MaxAttempts = 3
	cfg.OnDropped = func(to, subject string, err error) {
		mu.Lock()
		dropped = append(dropped, to)
		mu.Unlock()
	}
	ob := newMemoryOutbox()
	q := NewPersistentQueue(f, ob, cfg)
	defer q.Close(context.Background())

	if err := q.Send(context.Background(), "c@example.com", "丢弃", "正文"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(dropped) == 1
	})
	if f.count() != 3 {
		t.Errorf("尝试次数 = %d, want 3（MaxAttempts）", f.count())
	}
	if got := ob.get(1).status; got != "dropped" {
		t.Errorf("outbox 状态 = %s, want dropped", got)
	}
}

// TestPersistentQueueCloseStopsAccepting 验证 Close 后不再接收新邮件。
func TestPersistentQueueCloseStopsAccepting(t *testing.T) {
	q := NewPersistentQueue(&fakeSender{}, newMemoryOutbox(), persistentConfig())
	q.Close(context.Background())
	if err := q.Send(context.Background(), "e@example.com", "关闭后", "正文"); !errors.Is(err, ErrQueueClosed) {
		t.Errorf("关闭后 Send err = %v, want ErrQueueClosed", err)
	}
}

// TestPersistentQueueResumesPendingAfterRestart 验证持久化价值：
// outbox 里遗留的 pending 邮件（模拟上次进程退出未发完）会被新队列续发，不丢失。
func TestPersistentQueueResumesPendingAfterRestart(t *testing.T) {
	f := &fakeSender{}
	ob := newMemoryOutbox()
	// 模拟上次进程落库但未发出（NextAt 已到）
	if err := ob.Enqueue(context.Background(), QueuedMail{To: "r@example.com", Subject: "遗留", Body: "正文", NextAt: time.Now().Add(-time.Second)}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	q := NewPersistentQueue(f, ob, persistentConfig())
	defer q.Close(context.Background())

	waitFor(t, func() bool { return f.count() == 1 })
	waitFor(t, func() bool { return ob.statusCount("sent") == 1 })
}
