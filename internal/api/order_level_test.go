package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"soft-candy/internal/config"
	"soft-candy/internal/mail"
	"soft-candy/internal/pay"
	"soft-candy/internal/store"
)

// setupOrderFixture 只搭下单/详情所需的最小脚手架：sujiya 应用
// + 启用的 pro 等级 + 停用的 ultra 等级（验证停用不可购）。
func setupOrderFixture(t *testing.T) (*store.MemoryStore, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	st := store.NewMemoryStore()
	ctx := t.Context()

	app, err := st.GetAppBySlug(ctx, "sujiya")
	if err != nil {
		t.Fatalf("GetAppBySlug: %v", err)
	}
	if err := st.CreateLicenseLevel(ctx, &store.LicenseLevel{
		AppSlug: app.Slug, Name: "pro", Label: "专业版",
		PublicKey: "pub", PrivateKey: "priv", Enabled: true,
	}); err != nil {
		t.Fatalf("CreateLicenseLevel: %v", err)
	}
	if err := st.CreateLicenseLevel(ctx, &store.LicenseLevel{
		AppSlug: app.Slug, Name: "ultra", Label: "至尊版",
		PublicKey: "pub", PrivateKey: "priv", Enabled: false,
	}); err != nil {
		t.Fatalf("CreateLicenseLevel(disabled): %v", err)
	}

	srv := NewServer(&config.Config{SiteBaseURL: "http://example.com"}, st, &pay.MockProvider{}, &mail.ConsoleSender{})
	router := gin.New()
	srv.Register(router)
	return st, router
}

func postOrder(t *testing.T, router *gin.Engine, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/orders", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

// 订单等级完全由下单请求 level 决定：必填、必须存在且启用，服务端无默认等级。
func TestCreateOrderLevel(t *testing.T) {
	st, router := setupOrderFixture(t)

	t.Run("缺少 level 拒绝下单", func(t *testing.T) {
		w := postOrder(t, router, `{"appSlug":"sujiya","email":"buyer@example.com"}`)
		if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "INVALID_LEVEL") {
			t.Fatalf("want 422 INVALID_LEVEL, got %d %s", w.Code, w.Body.String())
		}
	})

	t.Run("不存在的等级拒绝下单", func(t *testing.T) {
		w := postOrder(t, router, `{"appSlug":"sujiya","email":"buyer@example.com","level":"free"}`)
		if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "LEVEL_NOT_FOUND") {
			t.Fatalf("want 422 LEVEL_NOT_FOUND, got %d %s", w.Code, w.Body.String())
		}
	})

	t.Run("停用的等级拒绝下单", func(t *testing.T) {
		w := postOrder(t, router, `{"appSlug":"sujiya","email":"buyer@example.com","level":"ultra"}`)
		if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "LEVEL_DISABLED") {
			t.Fatalf("want 422 LEVEL_DISABLED, got %d %s", w.Code, w.Body.String())
		}
	})

	t.Run("启用等级下单成功并落库订单等级", func(t *testing.T) {
		w := postOrder(t, router, `{"appSlug":"sujiya","email":"buyer@example.com","level":"pro"}`)
		if w.Code != http.StatusCreated {
			t.Fatalf("want 201, got %d %s", w.Code, w.Body.String())
		}
		var resp struct {
			OrderNo string `json:"orderNo"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		order, err := st.GetOrderByNo(t.Context(), resp.OrderNo)
		if err != nil {
			t.Fatalf("GetOrderByNo: %v", err)
		}
		if order.LicenseLevel != "pro" {
			t.Fatalf("order licenseLevel = %q, want pro", order.LicenseLevel)
		}
	})
}

// 公开 getApp 只输出启用等级的摘要（name/label/description），不含密钥，停用等级不可见。
func TestGetAppExposesPublicLicenseLevels(t *testing.T) {
	_, router := setupOrderFixture(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps/sujiya", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if !strings.Contains(body, `"licenseLevels"`) || !strings.Contains(body, `"pro"`) {
		t.Fatalf("enabled level missing from public app: %s", body)
	}
	if strings.Contains(body, "ultra") {
		t.Fatalf("disabled level must not appear in public app: %s", body)
	}
	if strings.Contains(body, "publicKey") || strings.Contains(body, "privateKey") {
		t.Fatalf("key material must not appear in public app: %s", body)
	}
}
