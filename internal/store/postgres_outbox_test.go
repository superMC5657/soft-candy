package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"soft-candy/internal/mail"
)

// 邮件持久化队列 Outbox（mail.Outbox）的 Postgres 集成测试：
// 依赖 SC_TEST_DATABASE_URL（门控见 postgres_test.go），验证落库、原子认领租约、状态机。
// 各用例共享同一测试库，开头清空 mail_outbox 避免认领租约过期的遗留邮件干扰断言。

func clearOutbox(t *testing.T, s *PostgresStore) {
	t.Helper()
	if _, err := s.pool.Exec(context.Background(), `DELETE FROM mail_outbox`); err != nil {
		t.Fatalf("清理 mail_outbox: %v", err)
	}
}

func TestOutboxEnqueueClaimAndMarkSent(t *testing.T) {
	s := pg(t)
	ctx := context.Background()
	clearOutbox(t, s)

	if err := s.Enqueue(ctx, mail.QueuedMail{To: "a@example.com", Subject: "主题", Body: "正文"}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	batch, err := s.ClaimDue(ctx, time.Now(), 10, time.Minute)
	if err != nil {
		t.Fatalf("ClaimDue: %v", err)
	}
	if len(batch) != 1 {
		t.Fatalf("ClaimDue 返回 %d 封, want 1", len(batch))
	}
	m := batch[0]
	if m.To != "a@example.com" || m.Subject != "主题" || m.Body != "正文" {
		t.Errorf("认领内容 = %+v, want 参数完整", m)
	}
	if m.Attempts != 0 {
		t.Errorf("首次认领 attempts = %d, want 0", m.Attempts)
	}

	if err := s.MarkSent(ctx, m.ID); err != nil {
		t.Fatalf("MarkSent: %v", err)
	}
	// 已发送的邮件不再被认领
	again, err := s.ClaimDue(ctx, time.Now().Add(2*time.Minute), 10, time.Minute)
	if err != nil {
		t.Fatalf("再次 ClaimDue: %v", err)
	}
	if len(again) != 0 {
		t.Errorf("MarkSent 后仍被认领 %d 封, want 0", len(again))
	}
}

func TestOutboxClaimLeasePreventsDuplicate(t *testing.T) {
	s := pg(t)
	ctx := context.Background()
	clearOutbox(t, s)

	if err := s.Enqueue(ctx, mail.QueuedMail{To: "b@example.com", Subject: "s", Body: "b"}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	batch, err := s.ClaimDue(ctx, time.Now(), 10, time.Minute)
	if err != nil {
		t.Fatalf("ClaimDue: %v", err)
	}
	if len(batch) != 1 {
		t.Fatalf("首次 ClaimDue = %d, want 1", len(batch))
	}
	// 租约内（next_at 已推进 1 分钟）再次认领应为空
	again, err := s.ClaimDue(ctx, time.Now(), 10, time.Minute)
	if err != nil {
		t.Fatalf("租约内再次 ClaimDue: %v", err)
	}
	if len(again) != 0 {
		t.Errorf("租约内被重复认领 %d 封, want 0", len(again))
	}
}

func TestOutboxMarkFailedRetryThenDrop(t *testing.T) {
	s := pg(t)
	ctx := context.Background()
	clearOutbox(t, s)

	if err := s.Enqueue(ctx, mail.QueuedMail{To: "c@example.com", Subject: "s", Body: "b"}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	batch, _ := s.ClaimDue(ctx, time.Now(), 10, time.Minute)
	id := batch[0].ID

	// 失败退避到未来 1 小时：退避内不应被认领，仍保持 pending
	if err := s.MarkFailed(ctx, id, 1, time.Now().Add(time.Hour), false, "smtp 临时失败"); err != nil {
		t.Fatalf("MarkFailed(重试): %v", err)
	}
	beforeRetry, _ := s.ClaimDue(ctx, time.Now(), 10, time.Minute)
	if len(beforeRetry) != 0 {
		t.Errorf("退避窗口内被认领 %d 封, want 0", len(beforeRetry))
	}

	// 达到上限置 dropped：终态不再被认领
	if err := s.MarkFailed(ctx, id, 5, time.Now(), true, "超限丢弃"); err != nil {
		t.Fatalf("MarkFailed(drop): %v", err)
	}
	afterDrop, _ := s.ClaimDue(ctx, time.Now().Add(2*time.Hour), 10, time.Minute)
	if len(afterDrop) != 0 {
		t.Errorf("dropped 后仍被认领 %d 封, want 0", len(afterDrop))
	}
}

func TestOutboxListAndManualRetry(t *testing.T) {
	s := pg(t)
	ctx := context.Background()
	clearOutbox(t, s)

	if err := s.Enqueue(ctx, mail.QueuedMail{To: "d@example.com", Subject: "丢弃", Body: "b"}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	if err := s.Enqueue(ctx, mail.QueuedMail{To: "e@example.com", Subject: "成功", Body: "b"}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	batch, err := s.ClaimDue(ctx, time.Now(), 10, time.Minute)
	if err != nil {
		t.Fatalf("ClaimDue: %v", err)
	}
	if len(batch) != 2 {
		t.Fatalf("ClaimDue = %d, want 2", len(batch))
	}
	if err := s.MarkFailed(ctx, batch[0].ID, 5, time.Now(), true, "smtp 失败"); err != nil {
		t.Fatalf("MarkFailed: %v", err)
	}
	if err := s.MarkSent(ctx, batch[1].ID); err != nil {
		t.Fatalf("MarkSent: %v", err)
	}

	all, total, err := s.ListMailOutbox(ctx, "", 20, 0)
	if err != nil {
		t.Fatalf("ListMailOutbox: %v", err)
	}
	if total != 2 || len(all) != 2 {
		t.Fatalf("ListMailOutbox total/len = %d/%d, want 2/2", total, len(all))
	}
	if all[0].Status != "sent" || all[1].Status != "dropped" || all[1].LastError != "smtp 失败" {
		t.Errorf("ListMailOutbox 返回内容异常: %+v", all)
	}

	if err := s.RetryMail(ctx, batch[0].ID); err != nil {
		t.Fatalf("RetryMail: %v", err)
	}
	pending, pendingTotal, err := s.ListMailOutbox(ctx, "pending", 20, 0)
	if err != nil {
		t.Fatalf("ListMailOutbox(pending): %v", err)
	}
	if pendingTotal != 1 || len(pending) != 1 || pending[0].ID != batch[0].ID ||
		pending[0].Attempts != 0 || pending[0].LastError != "" {
		t.Fatalf("重试后 pending 异常: %+v", pending)
	}

	if err := s.RetryMail(ctx, 999999); !errors.Is(err, ErrNotFound) {
		t.Errorf("RetryMail(不存在) err = %v, want ErrNotFound", err)
	}
}

func TestOutboxManualRetryDoesNotResetLease(t *testing.T) {
	s := pg(t)
	ctx := context.Background()
	clearOutbox(t, s)

	if err := s.Enqueue(ctx, mail.QueuedMail{To: "lease@example.com", Subject: "发送中", Body: "b"}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	batch, err := s.ClaimDue(ctx, time.Now(), 10, time.Minute)
	if err != nil {
		t.Fatalf("ClaimDue: %v", err)
	}
	if len(batch) != 1 {
		t.Fatalf("ClaimDue = %d, want 1", len(batch))
	}

	// 邮件已被认领（status 仍为 pending，next_at 已推进到租约）：
	// 手动重试必须失败，且租约内不得再次被认领。
	if err := s.RetryMail(ctx, batch[0].ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("RetryMail(租约内 pending) err = %v, want ErrNotFound", err)
	}
	again, err := s.ClaimDue(ctx, time.Now(), 10, time.Minute)
	if err != nil {
		t.Fatalf("再次 ClaimDue: %v", err)
	}
	if len(again) != 0 {
		t.Errorf("租约内 pending 被手动重试后又被认领 %d 封, want 0", len(again))
	}
}
