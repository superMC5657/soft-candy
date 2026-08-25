package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"soft-candy/internal/analytics"
	"soft-candy/internal/config"
	"soft-candy/internal/mail"
	"soft-candy/internal/pay"
	"soft-candy/internal/store"
)

// newAnalyticsAuthFixture 搭建带 sink 的 image-viewer 埋点组件 + 限流器（低阈值便于测试）。
func newAnalyticsAuthFixture(t *testing.T) (*store.MemoryStore, *gin.Engine, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	st := store.NewMemoryStore()
	srv := NewServer(&config.Config{SiteBaseURL: "http://example.com"}, st, &pay.MockProvider{}, &mail.ConsoleSender{})
	token := enableAdminAuth(t, srv)

	iv := analytics.NewImageViewer()
	iv.Sink = func(ctx context.Context, e analytics.Event) error {
		return st.RecordTrackingEvent(ctx, &store.TrackingEvent{
			AppID:         e.AppID,
			EventType:     e.EventType,
			DeviceID:      e.DeviceID,
			LicenseStatus: e.LicenseStatus,
			Version:       e.Version,
			OS:            e.OS,
			Arch:          e.Arch,
			EventAt:       e.EventAt,
			ReceivedAt:    time.Now(),
			Payload:       e.Payload,
		})
	}
	srv.Analytics.Register("image-viewer", iv)
	srv.analyticsLimiter = NewIPLimiter(time.Minute, 2) // 阈值 2，第 3 次触发 429

	router := gin.New()
	srv.Register(router)
	return st, router, token
}

const analyticsBody = `{
	"deviceId": "dev-1", "licenseStatus": "pro", "version": "0.5.0",
	"os": "Windows 11", "arch": "x86_64",
	"sessionStart": 1725000000, "sessionEnd": 1725000060,
	"imagesViewed": 1, "uniqueImages": 1, "foldersViewed": 1, "cacheLevel": 0,
	"formats": {"jpg": 1}
}`

func postAnalytics(t *testing.T, router http.Handler, slug, bearer string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/"+slug+"/analytics", bytes.NewBufferString(analyticsBody))
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	return res
}

// TestAnalyticsRequiresToken 覆盖：产品配置 token 后必须带 Bearer 上报，
// 缺失/错误 401，正确 200；未配置 token 的产品不受影响（兼容已接入客户端）。
func TestAnalyticsRequiresToken(t *testing.T) {
	st, router, _ := newAnalyticsAuthFixture(t)
	ctx := context.Background()
	if err := st.CreateApp(ctx, &store.App{Slug: "image-viewer", Name: "看图王", Category: "工具", Price: 30}); err != nil {
		t.Fatalf("CreateApp: %v", err)
	}
	if err := st.SetAnalyticsToken(ctx, "image-viewer", "secret-token-123"); err != nil {
		t.Fatalf("SetAnalyticsToken: %v", err)
	}

	// 未带 token → 401
	if res := postAnalytics(t, router, "image-viewer", ""); res.Code != http.StatusUnauthorized {
		t.Errorf("无 token status=%d, want 401 (%s)", res.Code, res.Body.String())
	}
	// token 错误 → 401
	if res := postAnalytics(t, router, "image-viewer", "wrong"); res.Code != http.StatusUnauthorized {
		t.Errorf("错误 token status=%d, want 401", res.Code)
	}
	// token 正确 → 200
	if res := postAnalytics(t, router, "image-viewer", "secret-token-123"); res.Code != http.StatusOK {
		t.Errorf("正确 token status=%d, want 200 (%s)", res.Code, res.Body.String())
	}

	// 未配置 token 的 seed 产品（sujiya）仍可无 token 上报（兼容）
	if res := postAnalytics(t, router, "sujiya", ""); res.Code != http.StatusOK {
		t.Errorf("无 token 产品 status=%d, want 200 (%s)", res.Code, res.Body.String())
	}
}

// TestAnalyticsRateLimited 覆盖：同一产品同一 IP 超过阈值后 429。
func TestAnalyticsRateLimited(t *testing.T) {
	_, router, _ := newAnalyticsAuthFixture(t)
	// 阈值 2：前 2 次放行，第 3 次 429
	for i := 0; i < 2; i++ {
		if res := postAnalytics(t, router, "sujiya", ""); res.Code != http.StatusOK {
			t.Fatalf("第 %d 次 status=%d, want 200", i+1, res.Code)
		}
	}
	if res := postAnalytics(t, router, "sujiya", ""); res.Code != http.StatusTooManyRequests {
		t.Errorf("超限 status=%d, want 429 (%s)", res.Code, res.Body.String())
	}
	// 限流按 产品+IP 维度：不同产品不受影响
	if res := postAnalytics(t, router, "jianqiexia", ""); res.Code != http.StatusOK {
		t.Errorf("另一产品 status=%d, want 200", res.Code)
	}
}

// TestAdminGenerateAnalyticsToken 覆盖：管理端生成 token → 公开接口不暴露 →
// 客户端须带新 token 上报；404 产品。
func TestAdminGenerateAnalyticsToken(t *testing.T) {
	st, router, adminToken := newAnalyticsAuthFixture(t)
	ctx := context.Background()
	if err := st.CreateApp(ctx, &store.App{Slug: "image-viewer", Name: "看图王", Category: "工具", Price: 30}); err != nil {
		t.Fatalf("CreateApp: %v", err)
	}

	// 生成 token
	res := doAuthedJSON(t, router, http.MethodPost, "/api/v1/admin/apps/image-viewer/analytics-token", adminToken, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("生成 token status=%d (%s)", res.Code, res.Body.String())
	}
	var gen struct {
		AnalyticsToken string `json:"analyticsToken"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &gen); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(gen.AnalyticsToken) != 64 {
		t.Errorf("token 长度 = %d, want 64（32 字节 hex）", len(gen.AnalyticsToken))
	}

	// 未登录 → 401
	res = doAuthedJSON(t, router, http.MethodPost, "/api/v1/admin/apps/image-viewer/analytics-token", "", nil)
	if res.Code != http.StatusUnauthorized {
		t.Errorf("未登录 status=%d, want 401", res.Code)
	}

	// 公开接口不暴露 token
	res = doJSON(t, router, http.MethodGet, "/api/v1/apps/image-viewer", nil)
	if res.Code != http.StatusOK {
		t.Fatalf("getApp status=%d", res.Code)
	}
	if strings.Contains(res.Body.String(), gen.AnalyticsToken) {
		t.Error("公开 getApp 不应包含 analyticsToken")
	}
	var app store.App
	if err := json.Unmarshal(res.Body.Bytes(), &app); err != nil {
		t.Fatalf("decode app: %v", err)
	}
	if app.AnalyticsToken != "" {
		t.Errorf("公开 getApp analyticsToken = %q, want 空", app.AnalyticsToken)
	}

	// 客户端必须带新 token
	if res := postAnalytics(t, router, "image-viewer", ""); res.Code != http.StatusUnauthorized {
		t.Errorf("生成后无 token status=%d, want 401", res.Code)
	}
	if res := postAnalytics(t, router, "image-viewer", gen.AnalyticsToken); res.Code != http.StatusOK {
		t.Errorf("生成后带 token status=%d, want 200", res.Code)
	}

	// 不存在的产品 → 404
	res = doAuthedJSON(t, router, http.MethodPost, "/api/v1/admin/apps/no-such/analytics-token", adminToken, nil)
	if res.Code != http.StatusNotFound {
		t.Errorf("404 产品 status=%d, want 404", res.Code)
	}
}
