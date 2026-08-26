package analytics

import (
	"context"
	"errors"
	"sort"
	"sync"
	"testing"
	"time"
)

// waitFor 轮询等待条件成立，避免 worker 时序造成不稳定断言。
func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("等待条件超时")
}

// outboxEvent 是 memoryOutbox 内部条目：QueuedEvent + 持久化状态。
type outboxEvent struct {
	QueuedEvent
	status  string // pending | sent | dropped
	lastErr string
}

// memoryOutbox 测试用内存 Outbox，语义对齐 Postgres 实现（认领推进租约、状态机）。
type memoryOutbox struct {
	mu     sync.Mutex
	nextID int64
	events map[int64]*outboxEvent
}

func newMemoryOutbox() *memoryOutbox {
	return &memoryOutbox{events: map[int64]*outboxEvent{}}
}

func (o *memoryOutbox) EnqueueEvent(_ context.Context, e QueuedEvent) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.nextID++
	e.ID = o.nextID
	o.events[e.ID] = &outboxEvent{QueuedEvent: e, status: "pending"}
	return nil
}

func (o *memoryOutbox) ClaimDueEvents(_ context.Context, now time.Time, limit int, lease time.Duration) ([]QueuedEvent, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	ids := make([]int64, 0, len(o.events))
	for id := range o.events {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	var out []QueuedEvent
	for _, id := range ids {
		if len(out) >= limit {
			break
		}
		e := o.events[id]
		if e.status == "pending" && !e.NextAt.After(now) {
			out = append(out, e.QueuedEvent)
			e.NextAt = now.Add(lease) // 推进租约
		}
	}
	return out, nil
}

func (o *memoryOutbox) MarkEventSent(_ context.Context, id int64) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if e, ok := o.events[id]; ok {
		e.status = "sent"
	}
	return nil
}

func (o *memoryOutbox) MarkEventFailed(_ context.Context, id int64, attempts int, nextAt time.Time, dropped bool, errMsg string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if e, ok := o.events[id]; ok {
		e.Attempts = attempts
		e.NextAt = nextAt
		e.lastErr = errMsg
		if dropped {
			e.status = "dropped"
		} else {
			e.status = "pending"
		}
	}
	return nil
}

func (o *memoryOutbox) statusCount(status string) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := 0
	for _, e := range o.events {
		if e.status == status {
			n++
		}
	}
	return n
}

func (o *memoryOutbox) get(id int64) outboxEvent {
	o.mu.Lock()
	defer o.mu.Unlock()
	return *o.events[id]
}

// fakeSink 可编程失败的投递目标：记录每次调用的事件，前 N 次返回错误。
type fakeSink struct {
	mu       sync.Mutex
	calls    []Event
	failures int
}

func (f *fakeSink) deliver(ctx context.Context, e Event) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, e)
	if len(f.calls) <= f.failures {
		return errors.New("落库临时失败")
	}
	return nil
}

func (f *fakeSink) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeSink) last() Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[len(f.calls)-1]
}

func outboxConfig() OutboxConfig {
	return OutboxConfig{
		Workers:      1,
		MaxAttempts:  5,
		RetryBase:    5 * time.Millisecond,
		RetryMax:     20 * time.Millisecond,
		Lease:        20 * time.Millisecond,
		PollInterval: 2 * time.Millisecond,
	}
}

func sampleEvent() Event {
	return Event{
		AppID:         1,
		EventType:     "session",
		DeviceID:      "dev-1",
		LicenseStatus: "free",
		Version:       "0.3.3",
		OS:            "Windows 11",
		Arch:          "x86_64",
		EventAt:       time.Unix(100, 0),
		Payload:       []byte(`{"deviceId":"dev-1"}`),
	}
}

// TestPersistentQueueDeliversAndMarksSent 验证入队后 worker 异步投递并置 sent。
func TestPersistentQueueDeliversAndMarksSent(t *testing.T) {
	sink := &fakeSink{}
	ob := newMemoryOutbox()
	q := NewPersistentQueue(sink.deliver, ob, outboxConfig())
	defer q.Close(context.Background())

	e := sampleEvent()
	if err := q.Enqueue(context.Background(), e); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	waitFor(t, func() bool { return sink.count() == 1 })
	got := sink.last()
	if got.AppID != e.AppID || got.DeviceID != e.DeviceID || got.LicenseStatus != e.LicenseStatus ||
		got.Version != e.Version || got.OS != e.OS || got.Arch != e.Arch || got.EventType != e.EventType {
		t.Errorf("投递事件 = %+v, want 字段完整", got)
	}
	if string(got.Payload) != string(e.Payload) {
		t.Errorf("payload = %s, want 原样保留", got.Payload)
	}
	waitFor(t, func() bool { return ob.statusCount("sent") == 1 })
	if ob.get(1).status != "sent" {
		t.Errorf("outbox 状态 = %s, want sent", ob.get(1).status)
	}
}

// TestPersistentQueuePreservesReceivedAt 验证重放事件沿用首次入队时的 received_at，
// 而不是把重试成功时间写进 tracking_events，避免自然日聚合被重试时间污染。
func TestPersistentQueuePreservesReceivedAt(t *testing.T) {
	sink := &fakeSink{failures: 1}
	ob := newMemoryOutbox()
	q := NewPersistentQueue(sink.deliver, ob, outboxConfig())
	defer q.Close(context.Background())

	original := time.Date(2025, 1, 1, 23, 59, 30, 0, time.Local)
	e := sampleEvent()
	e.ReceivedAt = original
	if err := q.Enqueue(context.Background(), e); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}

	waitFor(t, func() bool { return sink.count() == 2 })
	got := sink.last()
	if !got.ReceivedAt.Equal(original) {
		t.Errorf("ReceivedAt = %v, want 首次入队时间 %v", got.ReceivedAt, original)
	}
}

// TestPersistentQueueRetriesThenSucceeds 验证失败退避重试：前 2 次失败、第 3 次成功并置 sent。
func TestPersistentQueueRetriesThenSucceeds(t *testing.T) {
	sink := &fakeSink{failures: 2}
	ob := newMemoryOutbox()
	q := NewPersistentQueue(sink.deliver, ob, outboxConfig())
	defer q.Close(context.Background())

	if err := q.Enqueue(context.Background(), sampleEvent()); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	waitFor(t, func() bool { return sink.count() == 3 })
	waitFor(t, func() bool { return ob.statusCount("sent") == 1 })
	if got := ob.get(1).Attempts; got != 2 {
		t.Errorf("成功前的失败次数 = %d, want 2", got)
	}
}

// TestPersistentQueueDropsAfterMaxAttempts 验证超限丢弃：一直失败只尝试 MaxAttempts 次并置 dropped。
func TestPersistentQueueDropsAfterMaxAttempts(t *testing.T) {
	sink := &fakeSink{failures: 1 << 30}
	var mu sync.Mutex
	var dropped []int64
	cfg := outboxConfig()
	cfg.MaxAttempts = 3
	cfg.OnDropped = func(e QueuedEvent, err error) {
		mu.Lock()
		dropped = append(dropped, e.ID)
		mu.Unlock()
	}
	ob := newMemoryOutbox()
	q := NewPersistentQueue(sink.deliver, ob, cfg)
	defer q.Close(context.Background())

	if err := q.Enqueue(context.Background(), sampleEvent()); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(dropped) == 1
	})
	if sink.count() != 3 {
		t.Errorf("尝试次数 = %d, want 3（MaxAttempts）", sink.count())
	}
	if got := ob.get(1).status; got != "dropped" {
		t.Errorf("outbox 状态 = %s, want dropped", got)
	}
}

// TestPersistentQueueCloseStopsAccepting 验证 Close 后不再接收新事件。
func TestPersistentQueueCloseStopsAccepting(t *testing.T) {
	q := NewPersistentQueue((&fakeSink{}).deliver, newMemoryOutbox(), outboxConfig())
	q.Close(context.Background())
	if err := q.Enqueue(context.Background(), sampleEvent()); !errors.Is(err, ErrQueueClosed) {
		t.Errorf("关闭后 Enqueue err = %v, want ErrQueueClosed", err)
	}
}

// TestPersistentQueueResumesPendingAfterRestart 验证持久化价值：
// outbox 里遗留的 pending 事件（模拟上次进程退出未投递完）会被新队列续投，不丢失。
func TestPersistentQueueResumesPendingAfterRestart(t *testing.T) {
	sink := &fakeSink{}
	ob := newMemoryOutbox()
	// 模拟上次进程入队但未投递（NextAt 已到）
	if err := ob.EnqueueEvent(context.Background(), QueuedEvent{
		AppID: 1, EventType: "session", DeviceID: "dev-legacy",
		EventAt: time.Unix(100, 0), Payload: []byte(`{}`),
		NextAt: time.Now().Add(-time.Second),
	}); err != nil {
		t.Fatalf("EnqueueEvent: %v", err)
	}
	q := NewPersistentQueue(sink.deliver, ob, outboxConfig())
	defer q.Close(context.Background())

	waitFor(t, func() bool { return sink.count() == 1 })
	waitFor(t, func() bool { return ob.statusCount("sent") == 1 })
}
