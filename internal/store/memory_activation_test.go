package store

import (
	"errors"
	"testing"
	"time"
)

// TestMemoryStoreTouchActivation 覆盖 last_seen_at 生命周期：首次绑定即有值、
// TouchActivation 刷新、未绑定返回 ErrNotFound。
func TestMemoryStoreTouchActivation(t *testing.T) {
	st := NewMemoryStore()
	ctx := t.Context()

	app, err := st.GetAppBySlug(ctx, "sujiya")
	if err != nil {
		t.Fatalf("GetAppBySlug: %v", err)
	}
	order := &Order{
		OrderNo: "TOUCHTEST0001", AppID: app.ID, AppSlug: app.Slug, AppName: app.Name,
		Email: "buyer@example.com", Price: app.Price, Status: "pending",
		ActivationLimit: 1, LicenseLevel: "pro",
	}
	if err := st.CreateOrder(ctx, order); err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	if err := st.MarkOrderPaid(ctx, order.OrderNo); err != nil {
		t.Fatalf("MarkOrderPaid: %v", err)
	}
	if err := st.CreateCDK(ctx, order.ID, app.ID, "TOUC-ABCD-EFGH-JKMN", "pro", 1); err != nil {
		t.Fatalf("CreateCDK: %v", err)
	}
	cdkRecord, err := st.GetCDKByCode(ctx, "TOUC-ABCD-EFGH-JKMN")
	if err != nil {
		t.Fatalf("GetCDKByCode: %v", err)
	}

	// 首次绑定后 last_seen 必须有值（曾因 Postgres INSERT 缺列而插入 NULL）。
	if bound, err := st.BindDevice(ctx, cdkRecord.ID, "dev-1"); err != nil || !bound {
		t.Fatalf("BindDevice bound=%v err=%v", bound, err)
	}
	act, err := st.GetActivation(ctx, cdkRecord.ID, "dev-1")
	if err != nil {
		t.Fatalf("GetActivation: %v", err)
	}
	if act.LastSeenAt == nil {
		t.Fatal("LastSeenAt = nil after first bind, want non-nil")
	}

	// 把 last_seen 拨回过去，Touch 后应被刷新。
	past := time.Now().Add(-time.Hour)
	st.activations[0].LastSeenAt = &past
	if err := st.TouchActivation(ctx, cdkRecord.ID, "dev-1"); err != nil {
		t.Fatalf("TouchActivation: %v", err)
	}
	act, err = st.GetActivation(ctx, cdkRecord.ID, "dev-1")
	if err != nil {
		t.Fatalf("GetActivation after touch: %v", err)
	}
	if !act.LastSeenAt.After(past) {
		t.Fatalf("LastSeenAt = %v, want refreshed after %v", act.LastSeenAt, past)
	}

	// 未绑定的设备 → ErrNotFound。
	if err := st.TouchActivation(ctx, cdkRecord.ID, "dev-unknown"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("TouchActivation unknown device err=%v, want ErrNotFound", err)
	}
}
