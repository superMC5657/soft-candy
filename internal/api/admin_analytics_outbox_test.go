package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"soft-candy/internal/analytics"
)

func TestAdminAnalyticsOutboxListAndRetry(t *testing.T) {
	st, router, token := newAdminDeleteFixture(t)
	ctx := t.Context()
	app, err := st.GetAppBySlug(ctx, "sujiya")
	if err != nil {
		t.Fatalf("GetAppBySlug: %v", err)
	}

	// 种子队列：一条投递失败后 dropped，一条 sent，一条 pending。
	seed := func(device string, nextAt time.Time) int64 {
		if err := st.EnqueueEvent(ctx, analytics.QueuedEvent{
			AppID: app.ID, EventType: "session", DeviceID: device,
			LicenseStatus: "free", Version: "0.3.3", OS: "Windows 11", Arch: "x86_64",
			EventAt: time.Unix(100, 0), Payload: []byte(`{"deviceId":"` + device + `"}`),
			NextAt: nextAt,
		}); err != nil {
			t.Fatalf("EnqueueEvent: %v", err)
		}
		return 0
	}
	seed("drop-dev", time.Now())
	seed("ok-dev", time.Now())
	batch, err := st.ClaimDueEvents(ctx, time.Now(), 10, time.Minute)
	if err != nil {
		t.Fatalf("ClaimDueEvents: %v", err)
	}
	if len(batch) != 2 {
		t.Fatalf("ClaimDueEvents = %d, want 2", len(batch))
	}
	if err := st.MarkEventFailed(ctx, batch[0].ID, 5, time.Now(), true, "数据库连接失败"); err != nil {
		t.Fatalf("MarkEventFailed: %v", err)
	}
	if err := st.MarkEventSent(ctx, batch[1].ID); err != nil {
		t.Fatalf("MarkEventSent: %v", err)
	}

	// 未认证 → 401
	res := doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/analytics/outbox", "", nil)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("未认证 status=%d, want 401", res.Code)
	}

	// 全量列表
	res = doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/analytics/outbox", token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", res.Code, res.Body.String())
	}
	var list struct {
		Items []analytics.QueuedEvent `json:"items"`
		Total int                     `json:"total"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode outbox: %v", err)
	}
	if list.Total != 2 || len(list.Items) != 2 {
		t.Fatalf("total/len = %d/%d, want 2/2", list.Total, len(list.Items))
	}
	if list.Items[0].AppSlug != "sujiya" || list.Items[0].DeviceID == "" {
		t.Errorf("列表项缺少 appSlug/deviceId: %+v", list.Items[0])
	}

	// 前端读取 item.id，因此原始 JSON 必须是 camelCase id，不能序列化为 Go 字段名 ID。
	var raw struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode raw outbox: %v", err)
	}
	if len(raw.Items) == 0 {
		t.Fatalf("raw outbox items 为空: %s", res.Body.String())
	}
	if _, ok := raw.Items[0]["id"]; !ok {
		t.Fatalf("items[0] 缺少 id 字段: %s", res.Body.String())
	}
	if _, ok := raw.Items[0]["ID"]; ok {
		t.Fatalf("items[0] 暴露了大写 ID 字段: %s", res.Body.String())
	}

	// 状态筛选 dropped
	res = doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/analytics/outbox?status=dropped", token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("filter status=%d body=%s", res.Code, res.Body.String())
	}
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode dropped: %v", err)
	}
	if list.Total != 1 || len(list.Items) != 1 || list.Items[0].DeviceID != "drop-dev" ||
		list.Items[0].LastError != "数据库连接失败" {
		t.Fatalf("dropped 列表异常: %+v", list)
	}

	// 重试 dropped → pending
	res = doAuthedJSON(t, router, http.MethodPost, "/api/v1/admin/analytics/outbox/"+strconv.FormatInt(list.Items[0].ID, 10)+"/retry", token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("retry status=%d body=%s", res.Code, res.Body.String())
	}
	res = doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/analytics/outbox?status=pending", token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("pending after retry status=%d body=%s", res.Code, res.Body.String())
	}
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode pending: %v", err)
	}
	if list.Total != 1 || list.Items[0].DeviceID != "drop-dev" {
		t.Fatalf("重试后 pending 列表异常: %+v", list)
	}

	// 已投递不可重试 → 404
	res = doAuthedJSON(t, router, http.MethodPost, "/api/v1/admin/analytics/outbox/2/retry", token, nil)
	if res.Code != http.StatusNotFound {
		t.Fatalf("retry sent status=%d, want 404", res.Code)
	}
}
