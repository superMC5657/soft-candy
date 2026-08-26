package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"soft-candy/internal/mail"
)

func TestAdminMailOutboxListAndRetry(t *testing.T) {
	st, router, token := newAdminDeleteFixture(t)
	ctx := t.Context()

	// 种子队列：一条发送中失败后 dropped，一条 sent，一条 pending。
	if err := st.Enqueue(ctx, mail.QueuedMail{To: "drop@example.com", Subject: "丢弃", Body: "正文", NextAt: time.Now()}); err != nil {
		t.Fatalf("Enqueue drop: %v", err)
	}
	if err := st.Enqueue(ctx, mail.QueuedMail{To: "ok@example.com", Subject: "成功", Body: "正文", NextAt: time.Now()}); err != nil {
		t.Fatalf("Enqueue ok: %v", err)
	}
	batch, err := st.ClaimDue(ctx, time.Now(), 10, time.Minute)
	if err != nil {
		t.Fatalf("ClaimDue: %v", err)
	}
	if len(batch) != 2 {
		t.Fatalf("ClaimDue = %d, want 2", len(batch))
	}
	if err := st.MarkFailed(ctx, batch[0].ID, 5, time.Now(), true, "smtp 超时"); err != nil {
		t.Fatalf("MarkFailed: %v", err)
	}
	if err := st.MarkSent(ctx, batch[1].ID); err != nil {
		t.Fatalf("MarkSent: %v", err)
	}

	// 未认证 → 401
	res := doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/mail/outbox", "", nil)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("未认证 status=%d, want 401", res.Code)
	}

	// 全量列表
	res = doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/mail/outbox", token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", res.Code, res.Body.String())
	}
	var list struct {
		Items []mail.QueuedMail `json:"items"`
		Total int               `json:"total"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode outbox: %v", err)
	}
	if list.Total != 2 || len(list.Items) != 2 {
		t.Fatalf("total/len = %d/%d, want 2/2", list.Total, len(list.Items))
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
	res = doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/mail/outbox?status=dropped", token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("filter status=%d body=%s", res.Code, res.Body.String())
	}
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode dropped: %v", err)
	}
	if list.Total != 1 || len(list.Items) != 1 || list.Items[0].To != "drop@example.com" || list.Items[0].LastError != "smtp 超时" {
		t.Fatalf("dropped 列表异常: %+v", list)
	}

	// 重试 dropped → pending
	res = doAuthedJSON(t, router, http.MethodPost, "/api/v1/admin/mail/outbox/"+strconv.FormatInt(list.Items[0].ID, 10)+"/retry", token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("retry status=%d body=%s", res.Code, res.Body.String())
	}
	res = doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/mail/outbox?status=pending", token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("pending after retry status=%d body=%s", res.Code, res.Body.String())
	}
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode pending: %v", err)
	}
	if list.Total != 1 || list.Items[0].To != "drop@example.com" {
		t.Fatalf("重试后 pending 列表异常: %+v", list)
	}

	// 已发送不可重试 → 404
	res = doAuthedJSON(t, router, http.MethodPost, "/api/v1/admin/mail/outbox/2/retry", token, nil)
	if res.Code != http.StatusNotFound {
		t.Fatalf("retry sent status=%d, want 404", res.Code)
	}
}
