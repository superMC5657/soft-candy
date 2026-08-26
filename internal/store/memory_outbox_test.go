package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"soft-candy/internal/mail"
)

func TestMemoryMailOutboxListFilterAndRetry(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()

	for i, to := range []string{"a@example.com", "b@example.com", "c@example.com"} {
		if err := s.Enqueue(ctx, mail.QueuedMail{To: to, Subject: "主题", Body: "正文", NextAt: time.Now()}); err != nil {
			t.Fatalf("Enqueue #%d: %v", i, err)
		}
	}

	// 第一条被 worker 认领后模拟失败达到上限，第三条正常发送。
	batch, err := s.ClaimDue(ctx, time.Now(), 10, time.Minute)
	if err != nil {
		t.Fatalf("ClaimDue: %v", err)
	}
	if len(batch) != 3 {
		t.Fatalf("ClaimDue = %d, want 3", len(batch))
	}
	if err := s.MarkFailed(ctx, batch[0].ID, 5, time.Now(), true, "smtp 失败"); err != nil {
		t.Fatalf("MarkFailed(drop): %v", err)
	}
	if err := s.MarkSent(ctx, batch[2].ID); err != nil {
		t.Fatalf("MarkSent: %v", err)
	}

	all, total, err := s.ListMailOutbox(ctx, "", 20, 0)
	if err != nil {
		t.Fatalf("ListMailOutbox: %v", err)
	}
	if total != 3 || len(all) != 3 {
		t.Fatalf("ListMailOutbox total/len = %d/%d, want 3/3", total, len(all))
	}
	if all[0].ID != 3 || all[0].Status != "sent" {
		t.Errorf("最新邮件应排最前且为 sent: %+v", all[0])
	}

	dropped, droppedTotal, err := s.ListMailOutbox(ctx, "dropped", 20, 0)
	if err != nil {
		t.Fatalf("ListMailOutbox(dropped): %v", err)
	}
	if droppedTotal != 1 || len(dropped) != 1 || dropped[0].LastError != "smtp 失败" {
		t.Fatalf("dropped 列表异常: total=%d rows=%+v", droppedTotal, dropped)
	}

	// 手动重试 dropped 后回到 pending，且清空错误历史。
	if err := s.RetryMail(ctx, dropped[0].ID); err != nil {
		t.Fatalf("RetryMail: %v", err)
	}
	after, _, _ := s.ListMailOutbox(ctx, "pending", 20, 0)
	found := false
	for _, m := range after {
		if m.ID == dropped[0].ID {
			found = true
			if m.Attempts != 0 || m.LastError != "" || m.Status != "pending" {
				t.Errorf("重试后字段未清空: %+v", m)
			}
		}
	}
	if !found {
		t.Error("重试后的邮件应回到 pending 列表")
	}

	// batch[1] 仍处于 worker 认领租约内：手动重试应拒绝，且不能被重新认领，
	// 否则同一封邮件可能被并发发送两次。
	if err := s.RetryMail(ctx, batch[1].ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("RetryMail(租约内 pending) err = %v, want ErrNotFound", err)
	}
	leaseAgain, _ := s.ClaimDue(ctx, time.Now(), 10, time.Minute)
	for _, m := range leaseAgain {
		if m.ID == batch[1].ID {
			t.Error("租约内 pending 被手动重试后又被认领")
		}
	}

	// 已发送邮件不允许重试；不存在的 ID 返回 ErrNotFound。
	if err := s.RetryMail(ctx, 3); !errors.Is(err, ErrNotFound) {
		t.Errorf("RetryMail(sent) err = %v, want ErrNotFound", err)
	}
	if err := s.RetryMail(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("RetryMail(missing) err = %v, want ErrNotFound", err)
	}
}
