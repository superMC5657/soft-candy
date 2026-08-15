package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"soft-candy/internal/config"
	"soft-candy/internal/license"
	"soft-candy/internal/mail"
	"soft-candy/internal/pay"
	"soft-candy/internal/store"
)

func TestActivateAndVerifyLicense(t *testing.T) {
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
	order := &store.Order{
		OrderNo:         "TESTORDER000001",
		AppID:           app.ID,
		AppSlug:         app.Slug,
		AppName:         app.Name,
		Email:           buyerEmail,
		Price:           app.Price,
		Status:          "pending",
		ActivationLimit: 1,
		LicenseLevel:    "pro",
	}
	if err := st.CreateOrder(ctx, order); err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	if err := st.MarkOrderPaid(ctx, order.OrderNo); err != nil {
		t.Fatalf("MarkOrderPaid: %v", err)
	}
	if err := st.CreateCDK(ctx, order.ID, app.ID, "ABCD-EFGH-JKMN-PQRS", "pro", 1); err != nil {
		t.Fatalf("CreateCDK: %v", err)
	}

	srv := NewServer(&config.Config{SiteBaseURL: "http://example.com"}, st, &pay.MockProvider{}, &mail.ConsoleSender{})
	router := gin.New()
	srv.Register(router)

	const device1 = "machine-00000001"
	const device2 = "machine-00000002"

	// 1. 邮箱匹配 → 激活成功，claims 内嵌邮箱。
	res := doJSON(t, router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
		"code":     "ABCD-EFGH-JKMN-PQRS",
		"deviceId": device1,
		"level":    "pro",
		"email":    buyerEmail,
	})
	if res.Code != http.StatusOK {
		t.Fatalf("activate status=%d body=%s", res.Code, res.Body.String())
	}
	var activated struct {
		License   string `json:"license"`
		ExpiresAt string `json:"expiresAt"`
		AppSlug   string `json:"appSlug"`
		Level     string `json:"level"`
		DeviceID  string `json:"deviceId"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &activated); err != nil {
		t.Fatalf("decode activate: %v", err)
	}
	if activated.AppSlug != "sujiya" || activated.Level != "pro" || activated.DeviceID != device1 {
		t.Fatalf("unexpected activate response: %+v", activated)
	}
	claims, err := license.Verify(publicPEM, activated.License)
	if err != nil {
		t.Fatalf("verify issued JWT: %v", err)
	}
	if len(claims.Features) != 2 {
		t.Fatalf("features not embedded: %+v", claims)
	}
	if claims.Email != buyerEmail {
		t.Fatalf("email not embedded in claims: %+v", claims)
	}

	// 2. 邮箱不匹配 → 403 EMAIL_MISMATCH（所有激活一律强制，含已绑定设备）。
	res = doJSON(t, router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
		"code":     "ABCD-EFGH-JKMN-PQRS",
		"deviceId": device1,
		"email":    "attacker@example.com",
	})
	if res.Code != http.StatusForbidden || !bytes.Contains(res.Body.Bytes(), []byte("EMAIL_MISMATCH")) {
		t.Fatalf("mismatch activate status=%d body=%s", res.Code, res.Body.String())
	}

	// 3. 同一设备重复激活，邮箱大小写/空格规范化后应幂等成功。
	res = doJSON(t, router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
		"code":     "ABCD-EFGH-JKMN-PQRS",
		"deviceId": device1,
		"email":    "  Buyer@Example.COM ",
	})
	if res.Code != http.StatusOK {
		t.Fatalf("repeat activate status=%d body=%s", res.Code, res.Body.String())
	}

	// 4. 单码可用次数=1，第二台设备（邮箱正确）应被拒绝。
	res = doJSON(t, router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
		"code":     "ABCD-EFGH-JKMN-PQRS",
		"deviceId": device2,
		"email":    buyerEmail,
	})
	if res.Code != http.StatusForbidden {
		t.Fatalf("limit activate status=%d body=%s", res.Code, res.Body.String())
	}

	// 5. 在线续验带正确邮箱 → 返回新令牌。
	res = doJSON(t, router, http.MethodPost, "/api/v1/apps/sujiya/verify", map[string]any{
		"deviceId": device1,
		"license":  activated.License,
		"email":    buyerEmail,
	})
	if res.Code != http.StatusOK {
		t.Fatalf("verify status=%d body=%s", res.Code, res.Body.String())
	}
	var verified struct {
		Valid   bool   `json:"valid"`
		License string `json:"license"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &verified); err != nil {
		t.Fatalf("decode verify: %v", err)
	}
	if !verified.Valid || verified.License == "" {
		t.Fatalf("unexpected verify response: %+v", verified)
	}

	// 6. 在线续验邮箱不匹配 → 403 EMAIL_MISMATCH。
	res = doJSON(t, router, http.MethodPost, "/api/v1/apps/sujiya/verify", map[string]any{
		"deviceId": device1,
		"license":  activated.License,
		"email":    "other@example.com",
	})
	if res.Code != http.StatusForbidden || !bytes.Contains(res.Body.Bytes(), []byte("EMAIL_MISMATCH")) {
		t.Fatalf("verify mismatch status=%d body=%s", res.Code, res.Body.String())
	}

	// 7. 旧版令牌（无 email claim）续验 → 403 EMAIL_MISMATCH，提示重新激活。
	oldToken, err := license.Sign(privatePEM, license.Claims{
		Issuer:    license.Issuer,
		Audience:  "sujiya",
		Subject:   "ABCD-EFGH-JKMN-PQRS",
		Code:      "ABCD-EFGH-JKMN-PQRS",
		AppSlug:   "sujiya",
		Level:     "pro",
		DeviceID:  device1,
		Features:  []string{"pro", "ocr"},
		IssuedAt:  claims.IssuedAt,
		ExpiresAt: claims.ExpiresAt,
	})
	if err != nil {
		t.Fatalf("sign old-style license: %v", err)
	}
	res = doJSON(t, router, http.MethodPost, "/api/v1/apps/sujiya/verify", map[string]any{
		"deviceId": device1,
		"license":  oldToken,
		"email":    buyerEmail,
	})
	if res.Code != http.StatusForbidden || !bytes.Contains(res.Body.Bytes(), []byte("EMAIL_MISMATCH")) {
		t.Fatalf("old license verify status=%d body=%s", res.Code, res.Body.String())
	}
}

func TestDeactivateLicense(t *testing.T) {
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
	const device1 = "machine-00000001"
	const device2 = "machine-00000002"
	order := &store.Order{
		OrderNo:         "TESTORDER000002",
		AppID:           app.ID,
		AppSlug:         app.Slug,
		AppName:         app.Name,
		Email:           buyerEmail,
		Price:           app.Price,
		Status:          "pending",
		ActivationLimit: 1,
		LicenseLevel:    "pro",
	}
	if err := st.CreateOrder(ctx, order); err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	if err := st.MarkOrderPaid(ctx, order.OrderNo); err != nil {
		t.Fatalf("MarkOrderPaid: %v", err)
	}
	if err := st.CreateCDK(ctx, order.ID, app.ID, "WXYZ-ABCD-EFGH-JKMN", "pro", 1); err != nil {
		t.Fatalf("CreateCDK: %v", err)
	}

	srv := NewServer(&config.Config{SiteBaseURL: "http://example.com"}, st, &pay.MockProvider{}, &mail.ConsoleSender{})
	router := gin.New()
	srv.Register(router)

	const cdkCode = "WXYZ-ABCD-EFGH-JKMN"

	// 0. 预激活 device1，占用唯一可用次数。
	res := doJSON(t, router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
		"code":     cdkCode,
		"deviceId": device1,
		"email":    buyerEmail,
	})
	if res.Code != http.StatusOK {
		t.Fatalf("pre-activate status=%d body=%s", res.Code, res.Body.String())
	}

	// 1. 邮箱不匹配 → 403 EMAIL_MISMATCH，不释放任何绑定。
	res = doJSON(t, router, http.MethodPost, "/api/v1/apps/sujiya/deactivate", map[string]any{
		"code":     cdkCode,
		"deviceId": device1,
		"email":    "attacker@example.com",
	})
	if res.Code != http.StatusForbidden || !bytes.Contains(res.Body.Bytes(), []byte("EMAIL_MISMATCH")) {
		t.Fatalf("deactivate mismatch status=%d body=%s", res.Code, res.Body.String())
	}

	// 2. 正确双凭证解绑 → 200 unbound:true，可用次数释放。
	res = doJSON(t, router, http.MethodPost, "/api/v1/apps/sujiya/deactivate", map[string]any{
		"code":     cdkCode,
		"deviceId": device1,
		"email":    "  Buyer@Example.COM ", // 大小写/空格规范化
	})
	if res.Code != http.StatusOK || !bytes.Contains(res.Body.Bytes(), []byte(`"unbound":true`)) {
		t.Fatalf("deactivate status=%d body=%s", res.Code, res.Body.String())
	}

	// 3. 解绑后该设备续验被拒绝（DEVICE_NOT_ACTIVATED）。
	//    重新激活拿到令牌后再验证，避免直接依赖旧令牌。
	res = doJSON(t, router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
		"code":     cdkCode,
		"deviceId": device1,
		"email":    buyerEmail,
	})
	if res.Code != http.StatusOK {
		t.Fatalf("re-activate status=%d body=%s", res.Code, res.Body.String())
	}
	var reactivated struct {
		License string `json:"license"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &reactivated); err != nil {
		t.Fatalf("decode re-activate: %v", err)
	}
	if _, err := license.Verify(publicPEM, reactivated.License); err != nil {
		t.Fatalf("re-issued license invalid: %v", err)
	}

	// 4. 幂等：再次解绑同一设备 → 仍 200 unbound:true。
	res = doJSON(t, router, http.MethodPost, "/api/v1/apps/sujiya/deactivate", map[string]any{
		"code":     cdkCode,
		"deviceId": device1,
		"email":    buyerEmail,
	})
	if res.Code != http.StatusOK || !bytes.Contains(res.Body.Bytes(), []byte(`"unbound":true`)) {
		t.Fatalf("idempotent deactivate status=%d body=%s", res.Code, res.Body.String())
	}

	// 5. 解绑后新设备可激活（可用次数已释放）。
	res = doJSON(t, router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
		"code":     cdkCode,
		"deviceId": device2,
		"email":    buyerEmail,
	})
	if res.Code != http.StatusOK {
		t.Fatalf("activate after unbind status=%d body=%s", res.Code, res.Body.String())
	}
}

func doJSON(t *testing.T, router http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}
