package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"soft-candy/internal/analytics"
)

// 埋点失败重试队列 Outbox（analytics.Outbox）的 Postgres 集成测试：
// 依赖 SC_TEST_DATABASE_URL（门控见 postgres_test.go），验证落库、原子认领租约、状态机、
// 管理端列表（join apps 填 AppSlug）与手动重试。各用例共享同一测试库，开头清空
// analytics_outbox 避免认领租约过期的遗留事件干扰断言。

func clearAnalyticsOutbox(t *testing.T, s *PostgresStore) {
	t.Helper()
	if _, err := s.pool.Exec(context.Background(), `DELETE FROM analytics_outbox`); err != nil {
		t.Fatalf("清理 analytics_outbox: %v", err)
	}
}

// seedQueuedEvent 入队一条默认待重试事件并返回种子应用 AppID。
func seedQueuedEvent(t *testing.T, s *PostgresStore, ctx context.Context) int64 {
	t.Helper()
	app, err := s.GetAppBySlug(ctx, "sujiya")
	if err != nil {
		t.Fatalf("获取种子应用失败: %v", err)
	}
	if err := s.EnqueueEvent(ctx, analytics.QueuedEvent{
		AppID: app.ID, EventType: "session", DeviceID: "pg-dev-1",
		LicenseStatus: "free", Version: "0.3.3", OS: "Windows 11", Arch: "x86_64",
		EventAt: time.Unix(100, 0), Payload: []byte(`{"deviceId":"pg-dev-1"}`),
	}); err != nil {
		t.Fatalf("EnqueueEvent: %v", err)
	}
	return app.ID
}

func TestAnalyticsOutboxEnqueueClaimAndMarkSent(t *testing.T) {
	s := pg(t)
	ctx := context.Background()
	clearAnalyticsOutbox(t, s)
	appID := seedQueuedEvent(t, s, ctx)

	batch, err := s.ClaimDueEvents(ctx, time.Now(), 10, time.Minute)
	if err != nil {
		t.Fatalf("ClaimDueEvents: %v", err)
	}
	if len(batch) != 1 {
		t.Fatalf("ClaimDueEvents 返回 %d 条, want 1", len(batch))
	}
	e := batch[0]
	if e.AppID != appID || e.DeviceID != "pg-dev-1" || e.LicenseStatus != "free" ||
		e.Version != "0.3.3" || e.OS != "Windows 11" || e.Arch != "x86_64" || e.EventType != "session" {
		t.Errorf("认领内容 = %+v, want 参数完整", e)
	}
	// payload 以 JSONB 存库，PG 会规范化空白/键序，解析后比较内容
	var gotPayload struct {
		DeviceID string `json:"deviceId"`
	}
	if err := json.Unmarshal(e.Payload, &gotPayload); err != nil {
		t.Fatalf("解析认领 payload: %v", err)
	}
	if gotPayload.DeviceID != "pg-dev-1" {
		t.Errorf("payload deviceId = %s, want pg-dev-1", gotPayload.DeviceID)
	}
	if e.Attempts != 0 {
		t.Errorf("首次认领 attempts = %d, want 0", e.Attempts)
	}

	if err := s.MarkEventSent(ctx, e.ID); err != nil {
		t.Fatalf("MarkEventSent: %v", err)
	}
	again, err := s.ClaimDueEvents(ctx, time.Now().Add(2*time.Minute), 10, time.Minute)
	if err != nil {
		t.Fatalf("再次 ClaimDueEvents: %v", err)
	}
	if len(again) != 0 {
		t.Errorf("MarkEventSent 后仍被认领 %d 条, want 0", len(again))
	}
}

func TestAnalyticsOutboxClaimLeasePreventsDuplicate(t *testing.T) {
	s := pg(t)
	ctx := context.Background()
	clearAnalyticsOutbox(t, s)
	seedQueuedEvent(t, s, ctx)

	batch, err := s.ClaimDueEvents(ctx, time.Now(), 10, time.Minute)
	if err != nil {
		t.Fatalf("ClaimDueEvents: %v", err)
	}
	if len(batch) != 1 {
		t.Fatalf("首次 ClaimDueEvents = %d, want 1", len(batch))
	}
	// 租约内（next_at 已推进 1 分钟）再次认领应为空
	again, err := s.ClaimDueEvents(ctx, time.Now(), 10, time.Minute)
	if err != nil {
		t.Fatalf("租约内再次 ClaimDueEvents: %v", err)
	}
	if len(again) != 0 {
		t.Errorf("租约内被重复认领 %d 条, want 0", len(again))
	}
}

func TestAnalyticsOutboxMarkFailedRetryThenDrop(t *testing.T) {
	s := pg(t)
	ctx := context.Background()
	clearAnalyticsOutbox(t, s)
	seedQueuedEvent(t, s, ctx)

	batch, _ := s.ClaimDueEvents(ctx, time.Now(), 10, time.Minute)
	id := batch[0].ID

	// 失败退避到未来 1 小时：退避内不应被认领，仍保持 pending
	if err := s.MarkEventFailed(ctx, id, 1, time.Now().Add(time.Hour), false, "数据库连接失败"); err != nil {
		t.Fatalf("MarkEventFailed(重试): %v", err)
	}
	beforeRetry, _ := s.ClaimDueEvents(ctx, time.Now(), 10, time.Minute)
	if len(beforeRetry) != 0 {
		t.Errorf("退避窗口内被认领 %d 条, want 0", len(beforeRetry))
	}

	// 达到上限置 dropped：终态不再被认领
	if err := s.MarkEventFailed(ctx, id, 5, time.Now(), true, "超限丢弃"); err != nil {
		t.Fatalf("MarkEventFailed(drop): %v", err)
	}
	afterDrop, _ := s.ClaimDueEvents(ctx, time.Now().Add(2*time.Hour), 10, time.Minute)
	if len(afterDrop) != 0 {
		t.Errorf("dropped 后仍被认领 %d 条, want 0", len(afterDrop))
	}
}

func TestAnalyticsOutboxListAndManualRetry(t *testing.T) {
	s := pg(t)
	ctx := context.Background()
	clearAnalyticsOutbox(t, s)
	seedQueuedEvent(t, s, ctx)
	seedQueuedEvent(t, s, ctx)

	batch, err := s.ClaimDueEvents(ctx, time.Now(), 10, time.Minute)
	if err != nil {
		t.Fatalf("ClaimDueEvents: %v", err)
	}
	if len(batch) != 2 {
		t.Fatalf("ClaimDueEvents = %d, want 2", len(batch))
	}
	if err := s.MarkEventFailed(ctx, batch[0].ID, 5, time.Now(), true, "数据库连接失败"); err != nil {
		t.Fatalf("MarkEventFailed: %v", err)
	}
	if err := s.MarkEventSent(ctx, batch[1].ID); err != nil {
		t.Fatalf("MarkEventSent: %v", err)
	}

	// 列表 join apps 填 AppSlug，且新事件在前（id DESC）
	all, total, err := s.ListAnalyticsOutbox(ctx, "", 20, 0)
	if err != nil {
		t.Fatalf("ListAnalyticsOutbox: %v", err)
	}
	if total != 2 || len(all) != 2 {
		t.Fatalf("ListAnalyticsOutbox total/len = %d/%d, want 2/2", total, len(all))
	}
	if all[0].Status != "sent" || all[1].Status != "dropped" || all[1].LastError != "数据库连接失败" {
		t.Errorf("ListAnalyticsOutbox 返回内容异常: %+v", all)
	}
	if all[0].AppSlug != "sujiya" || all[1].AppSlug != "sujiya" {
		t.Errorf("AppSlug 填充异常: %+v", all)
	}

	// 手动重试 dropped → pending 且清空失败历史
	if err := s.RetryAnalyticsEvent(ctx, batch[0].ID); err != nil {
		t.Fatalf("RetryAnalyticsEvent: %v", err)
	}
	pending, pendingTotal, err := s.ListAnalyticsOutbox(ctx, "pending", 20, 0)
	if err != nil {
		t.Fatalf("ListAnalyticsOutbox(pending): %v", err)
	}
	if pendingTotal != 1 || len(pending) != 1 || pending[0].ID != batch[0].ID ||
		pending[0].Attempts != 0 || pending[0].LastError != "" {
		t.Fatalf("重试后 pending 异常: %+v", pending)
	}

	if err := s.RetryAnalyticsEvent(ctx, 999999); !errors.Is(err, ErrNotFound) {
		t.Errorf("RetryAnalyticsEvent(不存在) err = %v, want ErrNotFound", err)
	}
}

func TestAnalyticsOutboxManualRetryDoesNotResetLease(t *testing.T) {
	s := pg(t)
	ctx := context.Background()
	clearAnalyticsOutbox(t, s)
	seedQueuedEvent(t, s, ctx)

	batch, err := s.ClaimDueEvents(ctx, time.Now(), 10, time.Minute)
	if err != nil {
		t.Fatalf("ClaimDueEvents: %v", err)
	}
	if len(batch) != 1 {
		t.Fatalf("ClaimDueEvents = %d, want 1", len(batch))
	}

	// 事件已被认领（status 仍为 pending，next_at 已推进到租约）：
	// 手动重试必须失败，且租约内不得再次被认领。
	if err := s.RetryAnalyticsEvent(ctx, batch[0].ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("RetryAnalyticsEvent(租约内 pending) err = %v, want ErrNotFound", err)
	}
	again, err := s.ClaimDueEvents(ctx, time.Now(), 10, time.Minute)
	if err != nil {
		t.Fatalf("再次 ClaimDueEvents: %v", err)
	}
	if len(again) != 0 {
		t.Errorf("租约内 pending 被手动重试后又被认领 %d 条, want 0", len(again))
	}
}
