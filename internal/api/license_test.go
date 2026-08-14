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

	order := &store.Order{
		OrderNo:         "TESTORDER000001",
		AppID:           app.ID,
		AppSlug:         app.Slug,
		AppName:         app.Name,
		Email:           "buyer@example.com",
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

	res := doJSON(t, router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
		"code":     "ABCD-EFGH-JKMN-PQRS",
		"deviceId": "machine-00000001",
		"level":    "pro",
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
	if activated.AppSlug != "sujiya" || activated.Level != "pro" || activated.DeviceID != "machine-00000001" {
		t.Fatalf("unexpected activate response: %+v", activated)
	}
	claims, err := license.Verify(publicPEM, activated.License)
	if err != nil {
		t.Fatalf("verify issued JWT: %v", err)
	}
	if len(claims.Features) != 2 {
		t.Fatalf("features not embedded: %+v", claims)
	}

	// 同一设备重复激活应幂等成功。
	res = doJSON(t, router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
		"code":     "ABCD-EFGH-JKMN-PQRS",
		"deviceId": "machine-00000001",
	})
	if res.Code != http.StatusOK {
		t.Fatalf("repeat activate status=%d body=%s", res.Code, res.Body.String())
	}

	// 单码可用次数=1，第二台设备应被拒绝。
	res = doJSON(t, router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
		"code":     "ABCD-EFGH-JKMN-PQRS",
		"deviceId": "machine-00000002",
	})
	if res.Code != http.StatusForbidden {
		t.Fatalf("limit activate status=%d body=%s", res.Code, res.Body.String())
	}

	// 在线续验应返回新令牌。
	res = doJSON(t, router, http.MethodPost, "/api/v1/apps/sujiya/verify", map[string]any{
		"deviceId": "machine-00000001",
		"license":  activated.License,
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
