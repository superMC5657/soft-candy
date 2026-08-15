package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"soft-candy/internal/auth"
	"soft-candy/internal/config"
	"soft-candy/internal/license"
	"soft-candy/internal/mail"
	"soft-candy/internal/pay"
	"soft-candy/internal/store"
)

// 退款后激活码进入黑名单：revoked=true + 原因 refund + 时间戳；
// 激活/续验被拒；补发作废的原因标记为 replace。
func TestRefundBlacklistsCDK(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st := store.NewMemoryStore()
	ctx := t.Context()

	app, err := st.GetAppBySlug(ctx, "sujiya")
	if err != nil {
		t.Fatalf("GetAppBySlug: %v", err)
	}
	publicPEM, privatePEM, err := license.GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair: %v", err)
	}
	level := &store.LicenseLevel{
		AppSlug:    app.Slug,
		Name:       "pro",
		Label:      "专业版",
		PublicKey:  publicPEM,
		PrivateKey: privatePEM,
		Features:   []string{"pro", "ocr"},
		Enabled:    true,
	}
	if err := st.CreateLicenseLevel(ctx, level); err != nil {
		t.Fatalf("CreateLicenseLevel: %v", err)
	}

	const buyerEmail = "buyer@example.com"
	const deviceID = "machine-00000001"
	order := &store.Order{
		OrderNo:         "TESTORDER000003",
		AppID:           app.ID,
		AppSlug:         app.Slug,
		AppName:         app.Name,
		Email:           buyerEmail,
		Price:           app.Price,
		Status:          "pending",
		ActivationLimit: 2,
		LicenseLevel:    "pro",
	}
	if err := st.CreateOrder(ctx, order); err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	if err := st.MarkOrderPaid(ctx, order.OrderNo); err != nil {
		t.Fatalf("MarkOrderPaid: %v", err)
	}
	if err := st.CreateCDK(ctx, order.ID, app.ID, "MVNP-QRST-UVWX-YZAB", "pro", 2); err != nil {
		t.Fatalf("CreateCDK: %v", err)
	}
	const cdkCode = "MVNP-QRST-UVWX-YZAB"

	srv := NewServer(&config.Config{SiteBaseURL: "http://example.com"}, st, &pay.MockProvider{}, &mail.ConsoleSender{})
	srv.Auth = auth.NewAuthenticator("devpassword", "", false, []byte("test-secret"), time.Hour)
	token, ok := srv.Auth.Login("devpassword", "")
	if !ok {
		t.Fatal("admin login failed")
	}
	router := gin.New()
	srv.Register(router)

	// 1. 正常激活成功。
	res := doJSON(t, router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
		"code":     cdkCode,
		"deviceId": deviceID,
		"email":    buyerEmail,
	})
	if res.Code != http.StatusOK {
		t.Fatalf("activate status=%d body=%s", res.Code, res.Body.String())
	}
	var activated struct {
		License string `json:"license"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &activated); err != nil {
		t.Fatalf("decode activate: %v", err)
	}

	// 2. 管理后台退款 → 激活码拉黑（原因 refund）。
	res = doAuthedJSON(t, router, http.MethodPost, "/api/v1/admin/orders/TESTORDER000003/refund", token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("refund status=%d body=%s", res.Code, res.Body.String())
	}
	cdkRec, err := st.GetCDKByCode(ctx, cdkCode)
	if err != nil {
		t.Fatalf("GetCDKByCode: %v", err)
	}
	if !cdkRec.Revoked || cdkRec.RevokeReason != "refund" || cdkRec.RevokedAt == nil {
		t.Fatalf("expected blacklisted(refund) but got revoked=%v reason=%q at=%v",
			cdkRec.Revoked, cdkRec.RevokeReason, cdkRec.RevokedAt)
	}

	// 3. 拉黑后激活被拒。
	res = doJSON(t, router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
		"code":     cdkCode,
		"deviceId": "machine-00000002",
		"email":    buyerEmail,
	})
	if res.Code != http.StatusUnprocessableEntity || !bytes.Contains(res.Body.Bytes(), []byte("CDK_UNAVAILABLE")) {
		t.Fatalf("activate after refund status=%d body=%s", res.Code, res.Body.String())
	}

	// 4. 拉黑后在线续验被拒。
	res = doJSON(t, router, http.MethodPost, "/api/v1/apps/sujiya/verify", map[string]any{
		"deviceId": deviceID,
		"license":  activated.License,
		"email":    buyerEmail,
	})
	if res.Code != http.StatusUnauthorized || !bytes.Contains(res.Body.Bytes(), []byte("CDK_REVOKED")) {
		t.Fatalf("verify after refund status=%d body=%s", res.Code, res.Body.String())
	}

	// 5. 管理后台 activations 查询带出黑名单信息。
	res = doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/apps/sujiya/activations?code="+cdkCode, token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("list activations status=%d body=%s", res.Code, res.Body.String())
	}
	var actResp struct {
		Cdk struct {
			Revoked      bool   `json:"revoked"`
			RevokeReason string `json:"revokeReason"`
			RevokedAt    string `json:"revokedAt"`
		} `json:"cdk"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &actResp); err != nil {
		t.Fatalf("decode activations: %v", err)
	}
	if !actResp.Cdk.Revoked || actResp.Cdk.RevokeReason != "refund" || actResp.Cdk.RevokedAt == "" {
		t.Fatalf("unexpected activations cdk info: %+v", actResp.Cdk)
	}
}

// 补发卡密时原码作废，原因标记为 replace（与退款拉黑语义区分）。
func TestReissueCDKMarksOldAsReplace(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st := store.NewMemoryStore()
	ctx := t.Context()

	app, err := st.GetAppBySlug(ctx, "sujiya")
	if err != nil {
		t.Fatalf("GetAppBySlug: %v", err)
	}
	order := &store.Order{
		OrderNo:         "TESTORDER000004",
		AppID:           app.ID,
		AppSlug:         app.Slug,
		AppName:         app.Name,
		Email:           "buyer@example.com",
		Price:           app.Price,
		Status:          "pending",
		ActivationLimit: 2,
		LicenseLevel:    "pro",
	}
	if err := st.CreateOrder(ctx, order); err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	if err := st.MarkOrderPaid(ctx, order.OrderNo); err != nil {
		t.Fatalf("MarkOrderPaid: %v", err)
	}
	if err := st.CreateCDK(ctx, order.ID, app.ID, "BCDE-FGHJ-KMNP-QRST", "pro", 2); err != nil {
		t.Fatalf("CreateCDK: %v", err)
	}
	const oldCode = "BCDE-FGHJ-KMNP-QRST"

	srv := NewServer(&config.Config{SiteBaseURL: "http://example.com"}, st, &pay.MockProvider{}, &mail.ConsoleSender{})
	srv.Auth = auth.NewAuthenticator("devpassword", "", false, []byte("test-secret"), time.Hour)
	token, ok := srv.Auth.Login("devpassword", "")
	if !ok {
		t.Fatal("admin login failed")
	}
	router := gin.New()
	srv.Register(router)

	res := doAuthedJSON(t, router, http.MethodPost, "/api/v1/admin/orders/TESTORDER000004/reissue-cdk", token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("reissue status=%d body=%s", res.Code, res.Body.String())
	}
	var reissued struct {
		Cdk string `json:"cdk"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &reissued); err != nil {
		t.Fatalf("decode reissue: %v", err)
	}
	if reissued.Cdk == "" || reissued.Cdk == oldCode {
		t.Fatalf("expected a new code, got %q", reissued.Cdk)
	}

	old, err := st.GetCDKByCode(ctx, oldCode)
	if err != nil {
		t.Fatalf("GetCDKByCode(old): %v", err)
	}
	if !old.Revoked || old.RevokeReason != "replace" || old.RevokedAt == nil {
		t.Fatalf("expected old code marked replace, got revoked=%v reason=%q at=%v",
			old.Revoked, old.RevokeReason, old.RevokedAt)
	}
	neu, err := st.GetCDKByCode(ctx, reissued.Cdk)
	if err != nil {
		t.Fatalf("GetCDKByCode(new): %v", err)
	}
	if neu.Revoked {
		t.Fatalf("new code must not be revoked: %+v", neu)
	}
}
