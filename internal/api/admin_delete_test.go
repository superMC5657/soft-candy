package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"

	"soft-candy/internal/config"
	"soft-candy/internal/mail"
	"soft-candy/internal/pay"
	"soft-candy/internal/store"
)

// newAdminDeleteFixture 搭建管理后台鉴权路由 + 种子产品（sujiya / jianqiexia），不创建任何订单。
func newAdminDeleteFixture(t *testing.T) (*store.MemoryStore, *gin.Engine, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	st := store.NewMemoryStore()
	srv := NewServer(&config.Config{SiteBaseURL: "http://example.com"}, st, &pay.MockProvider{}, &mail.ConsoleSender{})
	token := enableAdminAuth(t, srv)
	router := gin.New()
	srv.Register(router)
	return st, router, token
}

// mustCreateOrder 直接落库一笔订单，返回订单号。
// status 支持 pending / paid / expired / refunded；refunded 会附带生成激活码以验证删除时清理。
func mustCreateOrder(t *testing.T, st *store.MemoryStore, orderNo, status string) string {
	t.Helper()
	ctx := t.Context()
	app, err := st.GetAppBySlug(ctx, "sujiya")
	if err != nil {
		t.Fatalf("GetAppBySlug: %v", err)
	}
	order := &store.Order{
		OrderNo: orderNo, AppID: app.ID, AppSlug: app.Slug, AppName: app.Name,
		Email: "buyer@example.com", Price: app.Price, Status: "pending",
	}
	if err := st.CreateOrder(ctx, order); err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	switch status {
	case "paid":
		if err := st.MarkOrderPaid(ctx, orderNo); err != nil {
			t.Fatalf("MarkOrderPaid: %v", err)
		}
	case "expired":
		if err := st.MarkOrderExpired(ctx, orderNo); err != nil {
			t.Fatalf("MarkOrderExpired: %v", err)
		}
	case "refunded":
		if err := st.MarkOrderPaid(ctx, orderNo); err != nil {
			t.Fatalf("MarkOrderPaid: %v", err)
		}
		if err := st.CreateCDK(ctx, order.ID, app.ID, "CDK-"+orderNo, "pro", app.ActivationLimit); err != nil {
			t.Fatalf("CreateCDK: %v", err)
		}
		if err := st.MarkOrderRefunded(ctx, orderNo); err != nil {
			t.Fatalf("MarkOrderRefunded: %v", err)
		}
	}
	return orderNo
}

func TestAdminDeleteApp(t *testing.T) {
	st, router, token := newAdminDeleteFixture(t)

	// 无历史交易的产品（jianqiexia）可删除
	res := doAuthedJSON(t, router, http.MethodDelete, "/api/v1/admin/apps/jianqiexia", token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("delete app status=%d body=%s", res.Code, res.Body.String())
	}
	res = doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/apps", token, nil)
	var apps []store.App
	if err := json.Unmarshal(res.Body.Bytes(), &apps); err != nil {
		t.Fatalf("decode apps: %v", err)
	}
	for _, a := range apps {
		if a.Slug == "jianqiexia" {
			t.Fatalf("deleted app still listed: %+v", apps)
		}
	}

	// 有订单的产品拒绝删除（保留交易审计）
	mustCreateOrder(t, st, "ORDER-WITH-APP-1", "pending")
	res = doAuthedJSON(t, router, http.MethodDelete, "/api/v1/admin/apps/sujiya", token, nil)
	if res.Code != http.StatusConflict {
		t.Fatalf("delete app with orders status=%d body=%s", res.Code, res.Body.String())
	}
	var errBody struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &errBody); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if errBody.Error != "APP_HAS_ORDERS" {
		t.Fatalf("unexpected error: %s", res.Body.String())
	}

	// 不存在的产品 404
	res = doAuthedJSON(t, router, http.MethodDelete, "/api/v1/admin/apps/not-exist", token, nil)
	if res.Code != http.StatusNotFound {
		t.Fatalf("delete missing app status=%d body=%s", res.Code, res.Body.String())
	}

	// 重复删除已删除产品 404
	res = doAuthedJSON(t, router, http.MethodDelete, "/api/v1/admin/apps/jianqiexia", token, nil)
	if res.Code != http.StatusNotFound {
		t.Fatalf("re-delete status=%d body=%s", res.Code, res.Body.String())
	}
}

func TestAdminDeleteOrder(t *testing.T) {
	st, router, token := newAdminDeleteFixture(t)
	_ = st

	// pending 可删
	pendingNo := mustCreateOrder(t, st, "ORDER-DEL-PENDING", "pending")
	res := doAuthedJSON(t, router, http.MethodDelete, "/api/v1/admin/orders/"+pendingNo, token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("delete pending status=%d body=%s", res.Code, res.Body.String())
	}

	// expired 可删
	expiredNo := mustCreateOrder(t, st, "ORDER-DEL-EXPIRED", "expired")
	res = doAuthedJSON(t, router, http.MethodDelete, "/api/v1/admin/orders/"+expiredNo, token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("delete expired status=%d body=%s", res.Code, res.Body.String())
	}

	// paid 拒绝删除
	paidNo := mustCreateOrder(t, st, "ORDER-DEL-PAID", "paid")
	res = doAuthedJSON(t, router, http.MethodDelete, "/api/v1/admin/orders/"+paidNo, token, nil)
	if res.Code != http.StatusConflict {
		t.Fatalf("delete paid status=%d body=%s", res.Code, res.Body.String())
	}
	var errBody struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &errBody); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if errBody.Error != "ORDER_NOT_DELETABLE" {
		t.Fatalf("unexpected error: %s", res.Body.String())
	}

	// refunded 可删，且其激活码记录一并清理
	refundedNo := mustCreateOrder(t, st, "ORDER-DEL-REFUNDED", "refunded")
	if _, err := st.GetCDKByCode(t.Context(), "CDK-ORDER-DEL-REFUNDED"); err != nil {
		t.Fatalf("refunded cdk should exist before delete: %v", err)
	}
	res = doAuthedJSON(t, router, http.MethodDelete, "/api/v1/admin/orders/"+refundedNo, token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("delete refunded status=%d body=%s", res.Code, res.Body.String())
	}
	if _, err := st.GetCDKByCode(t.Context(), "CDK-ORDER-DEL-REFUNDED"); err != store.ErrNotFound {
		t.Fatalf("refunded cdk should be cleaned up, got err=%v", err)
	}

	// 删除后列表总数减少：只剩 1 笔 paid
	res = doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/orders?limit=50", token, nil)
	var list struct {
		Orders []store.Order `json:"orders"`
		Total  int           `json:"total"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode orders: %v", err)
	}
	if list.Total != 1 || len(list.Orders) != 1 || list.Orders[0].OrderNo != paidNo {
		t.Fatalf("unexpected orders after delete: total=%d rows=%+v", list.Total, list.Orders)
	}

	// 不存在的订单 404
	res = doAuthedJSON(t, router, http.MethodDelete, "/api/v1/admin/orders/ORDER-NOT-EXIST", token, nil)
	if res.Code != http.StatusNotFound {
		t.Fatalf("delete missing order status=%d body=%s", res.Code, res.Body.String())
	}
}
