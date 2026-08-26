package mail

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// fakeSender 可编程失败的测试发送器：记录每次调用的参数。
type fakeSender struct {
	mu       sync.Mutex
	calls    []mailCall
	failures int // 前 N 次调用返回错误
}

type mailCall struct {
	to, subject, body string
}

// gatedSender 可让测试控制首次发送何时返回失败，用来稳定复现 Close 期间的重试路径。
type gatedSender struct {
	started chan struct{}
	release chan struct{}
	calls   int
}

func (s *gatedSender) Name() string { return "gated" }

func (s *gatedSender) Send(_ context.Context, to, subject, body string) error {
	s.calls++
	s.started <- struct{}{}
	<-s.release
	return errors.New("smtp 临时失败")
}

func (f *fakeSender) Name() string { return "fake" }

func (f *fakeSender) Send(_ context.Context, to, subject, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, mailCall{to, subject, body})
	if len(f.calls) <= f.failures {
		return errors.New("smtp 临时失败")
	}
	return nil
}

func (f *fakeSender) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeSender) last() mailCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[len(f.calls)-1]
}

func fastQueueConfig() QueueConfig {
	return QueueConfig{
		Capacity:    16,
		Workers:     1,
		MaxAttempts: 5,
		RetryBase:   5 * time.Millisecond,
		RetryMax:    20 * time.Millisecond,
	}
}

// TestQueueDeliversAsync 验证入队后 worker 异步送达，参数完整。
func TestQueueDeliversAsync(t *testing.T) {
	f := &fakeSender{}
	q := NewQueue(f, fastQueueConfig())
	defer q.Close(context.Background())

	if err := q.Send(context.Background(), "a@example.com", "主题", "正文"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	waitFor(t, func() bool { return f.count() == 1 })
	got := f.last()
	if got.to != "a@example.com" || got.subject != "主题" || got.body != "正文" {
		t.Errorf("送达内容 = %+v, want 参数完整", got)
	}
}

// TestQueueRetriesThenSucceeds 验证失败自动重试：前 2 次失败、第 3 次成功。
func TestQueueRetriesThenSucceeds(t *testing.T) {
	f := &fakeSender{failures: 2}
	q := NewQueue(f, fastQueueConfig())
	defer q.Close(context.Background())

	if err := q.Send(context.Background(), "b@example.com", "重试", "正文"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	waitFor(t, func() bool { return f.count() == 3 })
}

// TestQueueDropsAfterMaxAttempts 验证超限丢弃：一直失败时只尝试 MaxAttempts 次。
func TestQueueDropsAfterMaxAttempts(t *testing.T) {
	f := &fakeSender{failures: 1 << 30}
	var mu sync.Mutex
	var dropped []string
	cfg := fastQueueConfig()
	cfg.MaxAttempts = 3
	cfg.OnDropped = func(to, subject string, err error) {
		mu.Lock()
		dropped = append(dropped, to)
		mu.Unlock()
	}
	q := NewQueue(f, cfg)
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
}

// TestQueueCloseDrains 验证 Close 会等待已入队邮件全部送达。
func TestQueueCloseDrains(t *testing.T) {
	f := &fakeSender{}
	q := NewQueue(f, fastQueueConfig())
	for i := 0; i < 5; i++ {
		if err := q.Send(context.Background(), "d@example.com", "批量", "正文"); err != nil {
			t.Fatalf("Send #%d: %v", i, err)
		}
	}
	q.Close(context.Background())
	if got := f.count(); got != 5 {
		t.Errorf("Close 后送达数 = %d, want 5", got)
	}
	// 关闭后不再接收新邮件
	if err := q.Send(context.Background(), "e@example.com", "关闭后", "正文"); !errors.Is(err, ErrQueueClosed) {
		t.Errorf("关闭后 Send err = %v, want ErrQueueClosed", err)
	}
}

// TestQueueRetryDuringCloseDropsWithoutPanic 验证 Close 已关闭 channel 后，
// worker 的失败重试路径直接丢弃，不会触发 send on closed channel。
func TestQueueRetryDuringCloseDropsWithoutPanic(t *testing.T) {
	f := &gatedSender{started: make(chan struct{}, 1), release: make(chan struct{})}
	var droppedErr error
	cfg := fastQueueConfig()
	cfg.OnDropped = func(to, subject string, err error) {
		droppedErr = err
	}
	q := NewQueue(f, cfg)
	if err := q.Send(context.Background(), "close-retry@example.com", "重试", "正文"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	<-f.started

	closeDone := make(chan struct{})
	go func() {
		q.Close(context.Background())
		close(closeDone)
	}()
	waitFor(t, func() bool { return q.closed.Load() })
	close(f.release)
	<-closeDone

	if droppedErr == nil || !errors.Is(droppedErr, ErrQueueClosed) {
		t.Errorf("关停期间重试丢弃原因 = %v, want ErrQueueClosed", droppedErr)
	}
	if f.calls != 1 {
		t.Errorf("发送尝试次数 = %d, want 1", f.calls)
	}
}

// TestQueueConcurrentSendAndCloseDoesNotPanic 覆盖 Send 与 Close 并发时
// closed.Load 通过后 channel 已被关闭的窗口。
func TestQueueConcurrentSendAndCloseDoesNotPanic(t *testing.T) {
	for i := 0; i < 20; i++ {
		q := NewQueue(&fakeSender{}, fastQueueConfig())
		done := make(chan struct{})
		go func() {
			defer close(done)
			for j := 0; j < 200; j++ {
				_ = q.Send(context.Background(), "close-race@example.com", "并发", "正文")
			}
		}()
		time.Sleep(time.Microsecond)
		q.Close(context.Background())
		<-done
	}
}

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
