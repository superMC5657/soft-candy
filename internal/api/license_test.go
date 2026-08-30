package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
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

type licenseFixture struct {
	st         *store.MemoryStore
	srv        *Server
	router     *gin.Engine
	order      *store.Order
	publicPEM  string
	privatePEM string
}

// setupLicenseFixture 搭建通用脚手架：sujiya 应用 + pro 等级（Ed25519 密钥对）
// + buyer@example.com 已支付订单 + 指定激活码（可用次数同订单），并注册好路由。
func setupLicenseFixture(t *testing.T, orderNo, cdkCode string, maxUses int) *licenseFixture {
	t.Helper()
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

	order := &store.Order{
		OrderNo:         orderNo,
		AppID:           app.ID,
		AppSlug:         app.Slug,
		AppName:         app.Name,
		Email:           "buyer@example.com",
		Price:           app.Price,
		Status:          "pending",
		ActivationLimit: maxUses,
		LicenseLevel:    "pro",
	}
	if err := st.CreateOrder(ctx, order); err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	if err := st.MarkOrderPaid(ctx, order.OrderNo); err != nil {
		t.Fatalf("MarkOrderPaid: %v", err)
	}
	if err := st.CreateCDK(ctx, order.ID, app.ID, cdkCode, "pro", maxUses); err != nil {
		t.Fatalf("CreateCDK: %v", err)
	}

	srv := NewServer(&config.Config{SiteBaseURL: "http://example.com"}, st, &pay.MockProvider{}, &mail.ConsoleSender{})
	router := gin.New()
	srv.Register(router)
	return &licenseFixture{st: st, srv: srv, router: router, order: order, publicPEM: publicPEM, privatePEM: privatePEM}
}

// enableAdminAuth 为 fixture 开启后台鉴权并返回登录令牌。
func enableAdminAuth(t *testing.T, srv *Server) string {
	t.Helper()
	srv.Auth = auth.NewAuthenticator("devpassword", "", false, []byte("test-secret"), time.Hour)
	token, ok := srv.Auth.Login("devpassword", "")
	if !ok {
		t.Fatal("admin login failed")
	}
	return token
}

func TestActivateAndVerifyLicense(t *testing.T) {
	f := setupLicenseFixture(t, "TESTORDER000001", "ABCD-EFGH-JKMN-PQRS", 1)

	const buyerEmail = "buyer@example.com"
	const cdkCode = "ABCD-EFGH-JKMN-PQRS"
	const device1 = "machine-00000001"
	const device2 = "machine-00000002"

	// 1. 邮箱匹配 → 激活成功，claims 内嵌邮箱。
	res := doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
		"code":     cdkCode,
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
	claims, err := license.Verify(f.publicPEM, activated.License)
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
	res = doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
		"code":     cdkCode,
		"deviceId": device1,
		"email":    "attacker@example.com",
	})
	if res.Code != http.StatusForbidden || !bytes.Contains(res.Body.Bytes(), []byte("EMAIL_MISMATCH")) {
		t.Fatalf("mismatch activate status=%d body=%s", res.Code, res.Body.String())
	}

	// 3. 同一设备重复激活，邮箱大小写/空格规范化后应幂等成功。
	res = doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
		"code":     cdkCode,
		"deviceId": device1,
		"email":    "  Buyer@Example.COM ",
	})
	if res.Code != http.StatusOK {
		t.Fatalf("repeat activate status=%d body=%s", res.Code, res.Body.String())
	}

	// 4. 单码可用次数=1，第二台设备（邮箱正确）应被拒绝。
	res = doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
		"code":     cdkCode,
		"deviceId": device2,
		"email":    buyerEmail,
	})
	if res.Code != http.StatusForbidden {
		t.Fatalf("limit activate status=%d body=%s", res.Code, res.Body.String())
	}

	// 5. 在线续验带正确邮箱 → 返回新令牌。
	res = doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/verify", map[string]any{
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
	res = doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/verify", map[string]any{
		"deviceId": device1,
		"license":  activated.License,
		"email":    "other@example.com",
	})
	if res.Code != http.StatusForbidden || !bytes.Contains(res.Body.Bytes(), []byte("EMAIL_MISMATCH")) {
		t.Fatalf("verify mismatch status=%d body=%s", res.Code, res.Body.String())
	}

	// 7. 旧版令牌（无 email claim）续验 → 403 EMAIL_MISMATCH，提示重新激活。
	oldToken, err := license.Sign(f.privatePEM, license.Claims{
		Issuer:    license.Issuer,
		Audience:  "sujiya",
		Subject:   cdkCode,
		Code:      cdkCode,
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
	res = doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/verify", map[string]any{
		"deviceId": device1,
		"license":  oldToken,
		"email":    buyerEmail,
	})
	if res.Code != http.StatusForbidden || !bytes.Contains(res.Body.Bytes(), []byte("EMAIL_MISMATCH")) {
		t.Fatalf("old license verify status=%d body=%s", res.Code, res.Body.String())
	}
}

func TestTokenTTLFromLevelConfig(t *testing.T) {
	f := setupLicenseFixture(t, "TESTORDER000003", "THRT-ABCD-EFGH-JKMN", 1)

	const buyerEmail = "buyer@example.com"
	const device = "machine-ttl-test"

	// 1. 未配置 tokenTtlDays（0）→ 兜底默认 30 天。
	res := doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
		"code":     "THRT-ABCD-EFGH-JKMN",
		"deviceId": device,
		"level":    "pro",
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
	claims, err := license.Verify(f.publicPEM, activated.License)
	if err != nil {
		t.Fatalf("verify issued JWT: %v", err)
	}
	if got := time.Duration(claims.ExpiresAt-claims.IssuedAt) * time.Second; got != 30*24*time.Hour {
		t.Fatalf("default TTL = %v, want 30d", got)
	}

	// 2. 等级配置 7 天 → 续验签发的新令牌按 7 天计算。
	levels, err := f.st.ListLicenseLevels(t.Context(), "sujiya")
	if err != nil {
		t.Fatalf("ListLicenseLevels: %v", err)
	}
	level := levels[0]
	level.TokenTTLDays = 7
	if err := f.st.UpdateLicenseLevel(t.Context(), &level); err != nil {
		t.Fatalf("UpdateLicenseLevel: %v", err)
	}
	res = doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/verify", map[string]any{
		"deviceId": device,
		"license":  activated.License,
		"email":    buyerEmail,
	})
	if res.Code != http.StatusOK {
		t.Fatalf("verify status=%d body=%s", res.Code, res.Body.String())
	}
	var verified struct {
		License string `json:"license"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &verified); err != nil {
		t.Fatalf("decode verify: %v", err)
	}
	renewed, err := license.Verify(f.publicPEM, verified.License)
	if err != nil {
		t.Fatalf("verify renewed JWT: %v", err)
	}
	if got := time.Duration(renewed.ExpiresAt-renewed.IssuedAt) * time.Second; got != 7*24*time.Hour {
		t.Fatalf("configured TTL = %v, want 7d", got)
	}
}

func TestAdminLicenseLevelTokenTTL(t *testing.T) {
	f := setupLicenseFixture(t, "TESTORDER000004", "ADMT-ABCD-EFGH-JKMN", 1)
	token := enableAdminAuth(t, f.srv)

	publicPEM, privatePEM, err := license.GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair: %v", err)
	}

	// 1. 创建时指定 90 天。
	res := doAuthedJSON(t, f.router, http.MethodPost, "/api/v1/admin/apps/sujiya/license-levels", token, map[string]any{
		"name":         "pro90",
		"publicKey":    publicPEM,
		"privateKey":   privatePEM,
		"tokenTtlDays": 90,
	})
	if res.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", res.Code, res.Body.String())
	}
	var created store.LicenseLevel
	if err := json.Unmarshal(res.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	if created.TokenTTLDays != 90 {
		t.Fatalf("created TokenTTLDays = %d, want 90", created.TokenTTLDays)
	}

	// 2. PUT 缺省 tokenTtlDays 且公私钥留空 → 沿用 90 天与原密钥。
	res = doAuthedJSON(t, f.router, http.MethodPut, fmt.Sprintf("/api/v1/admin/license-levels/%d", created.ID), token, map[string]any{
		"name":  "pro90",
		"label": "九十天版",
	})
	if res.Code != http.StatusOK {
		t.Fatalf("update status=%d body=%s", res.Code, res.Body.String())
	}
	var updated store.LicenseLevel
	if err := json.Unmarshal(res.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode update: %v", err)
	}
	if updated.TokenTTLDays != 90 {
		t.Fatalf("updated TokenTTLDays = %d, want 90 (kept)", updated.TokenTTLDays)
	}

	// 3. 超范围 → 422 INVALID_TOKEN_TTL。
	res = doAuthedJSON(t, f.router, http.MethodPut, fmt.Sprintf("/api/v1/admin/license-levels/%d", created.ID), token, map[string]any{
		"name":         "pro90",
		"tokenTtlDays": 0,
	})
	if res.Code != http.StatusUnprocessableEntity || !bytes.Contains(res.Body.Bytes(), []byte("INVALID_TOKEN_TTL")) {
		t.Fatalf("invalid ttl status=%d body=%s", res.Code, res.Body.String())
	}
}

func TestVerifyTouchesLastSeen(t *testing.T) {
	f := setupLicenseFixture(t, "TESTORDER000006", "SEEN-ABCD-EFGH-JKMN", 1)

	const buyerEmail = "buyer@example.com"
	const device = "machine-lastseen"

	res := doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
		"code":     "SEEN-ABCD-EFGH-JKMN",
		"deviceId": device,
		"level":    "pro",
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
	cdkRecord, err := f.st.GetCDKByCode(t.Context(), "SEEN-ABCD-EFGH-JKMN")
	if err != nil {
		t.Fatalf("GetCDKByCode: %v", err)
	}
	before, err := f.st.GetActivation(t.Context(), cdkRecord.ID, device)
	if err != nil {
		t.Fatalf("GetActivation before verify: %v", err)
	}

	time.Sleep(20 * time.Millisecond) // 保证时钟可分辨
	res = doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/verify", map[string]any{
		"deviceId": device,
		"license":  activated.License,
		"email":    buyerEmail,
	})
	if res.Code != http.StatusOK {
		t.Fatalf("verify status=%d body=%s", res.Code, res.Body.String())
	}
	after, err := f.st.GetActivation(t.Context(), cdkRecord.ID, device)
	if err != nil {
		t.Fatalf("GetActivation after verify: %v", err)
	}
	if !after.LastSeenAt.After(*before.LastSeenAt) {
		t.Fatalf("LastSeenAt not refreshed by verify: before=%v after=%v", before.LastSeenAt, after.LastSeenAt)
	}
}

func TestDeactivateLicense(t *testing.T) {
	f := setupLicenseFixture(t, "TESTORDER000002", "WXYZ-ABCD-EFGH-JKMN", 1)

	const buyerEmail = "buyer@example.com"
	const cdkCode = "WXYZ-ABCD-EFGH-JKMN"
	const device1 = "machine-00000001"
	const device2 = "machine-00000002"

	// 0. 预激活 device1，占用唯一可用次数，留存旧令牌供第 3 步续验。
	res := doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
		"code":     cdkCode,
		"deviceId": device1,
		"email":    buyerEmail,
	})
	if res.Code != http.StatusOK {
		t.Fatalf("pre-activate status=%d body=%s", res.Code, res.Body.String())
	}
	var activated struct {
		License string `json:"license"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &activated); err != nil {
		t.Fatalf("decode pre-activate: %v", err)
	}

	// 1. 邮箱不匹配 → 403 EMAIL_MISMATCH，不释放任何绑定。
	res = doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/deactivate", map[string]any{
		"code":     cdkCode,
		"deviceId": device1,
		"email":    "attacker@example.com",
	})
	if res.Code != http.StatusForbidden || !bytes.Contains(res.Body.Bytes(), []byte("EMAIL_MISMATCH")) {
		t.Fatalf("deactivate mismatch status=%d body=%s", res.Code, res.Body.String())
	}

	// 2. 正确双凭证解绑 → 200 unbound:true，可用次数释放。
	res = doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/deactivate", map[string]any{
		"code":     cdkCode,
		"deviceId": device1,
		"email":    "  Buyer@Example.COM ", // 大小写/空格规范化
	})
	if res.Code != http.StatusOK || !bytes.Contains(res.Body.Bytes(), []byte(`"unbound":true`)) {
		t.Fatalf("deactivate status=%d body=%s", res.Code, res.Body.String())
	}

	// 3. 解绑后旧令牌在线续验被拒（401 DEVICE_NOT_ACTIVATED）。
	res = doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/verify", map[string]any{
		"deviceId": device1,
		"license":  activated.License,
		"email":    buyerEmail,
	})
	if res.Code != http.StatusUnauthorized || !bytes.Contains(res.Body.Bytes(), []byte("DEVICE_NOT_ACTIVATED")) {
		t.Fatalf("verify after unbind status=%d body=%s", res.Code, res.Body.String())
	}

	// 4. 重新激活拿到新令牌（可用次数已释放）。
	res = doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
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
	if _, err := license.Verify(f.publicPEM, reactivated.License); err != nil {
		t.Fatalf("re-issued license invalid: %v", err)
	}

	// 5. 幂等：再次解绑同一设备 → 仍 200 unbound:true。
	res = doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/deactivate", map[string]any{
		"code":     cdkCode,
		"deviceId": device1,
		"email":    buyerEmail,
	})
	if res.Code != http.StatusOK || !bytes.Contains(res.Body.Bytes(), []byte(`"unbound":true`)) {
		t.Fatalf("idempotent deactivate status=%d body=%s", res.Code, res.Body.String())
	}

	// 6. 解绑后新设备可激活（可用次数已释放）。
	res = doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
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
