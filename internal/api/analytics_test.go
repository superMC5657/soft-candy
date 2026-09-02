package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"soft-candy/internal/analytics"
	"soft-candy/internal/config"
	"soft-candy/internal/mail"
	"soft-candy/internal/pay"
	"soft-candy/internal/store"
)

// TestAnalyticsEndpointLogsSessionPayload 覆盖：任意 slug 的会话上报都由统一 Session
// 组件处理（fallback 即组件，不按 slug 注册），公共字段解析成日志，自有字段照常忽略。
func TestAnalyticsEndpointLogsSessionPayload(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st := store.NewMemoryStore()
	ctx := t.Context()

	app := &store.App{
		Slug:                "z-viewer",
		Name:                "看图王",
		Category:            "效率工具",
		Price:               1,
		Accent:              "#0071E3",
		OnSale:              true,
		ActivationLimit:     2,
		Features:            []store.Feature{},
	}
	if err := st.CreateApp(ctx, app); err != nil {
		t.Fatalf("CreateApp: %v", err)
	}

	var buf bytes.Buffer
	// fallback 直接用 Session：任意 slug 上报都解析公共字段（与 main.go 装配一致）
	reg := analytics.NewRegistry(&analytics.Session{Out: &buf})
	srv := NewServer(&config.Config{SiteBaseURL: "http://example.com"}, st, &pay.MockProvider{}, &mail.ConsoleSender{})
	srv.Analytics = reg

	router := gin.New()
	srv.Register(router)

	res := doJSON(t, router, http.MethodPost, "/api/v1/apps/z-viewer/analytics", map[string]any{
		"deviceId":      "dev-1",
		"licenseStatus": "free",
		"version":       "0.3.3",
		"os":            "Windows 11 Pro (build 26100)",
		"arch":          "x86_64",
		"sessionStart":  100,
		"sessionEnd":    160,
		"imagesViewed":  2,
		"uniqueImages":  1,
		"formats":       map[string]any{"jpg": 2},
		"foldersViewed": 1,
		"cacheLevel":    0,
	})
	if res.Code != http.StatusOK {
		t.Fatalf("analytics status=%d body=%s", res.Code, res.Body.String())
	}
	var got struct {
		OK bool `json:"ok"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !got.OK {
		t.Fatalf("unexpected response: %s", res.Body.String())
	}
	if !strings.Contains(buf.String(), "[analytics][session] app=z-viewer") {
		t.Fatalf("component log not written: %s", buf.String())
	}
}

func TestAnalyticsEndpointRejectsNonObjectBody(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st := store.NewMemoryStore()
	srv := NewServer(&config.Config{SiteBaseURL: "http://example.com"}, st, &pay.MockProvider{}, &mail.ConsoleSender{})
	router := gin.New()
	srv.Register(router)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/sujiya/analytics", strings.NewReader(`"not-an-object"`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestAnalyticsEndpointRejectsUnknownApp(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st := store.NewMemoryStore()
	srv := NewServer(&config.Config{SiteBaseURL: "http://example.com"}, st, &pay.MockProvider{}, &mail.ConsoleSender{})
	router := gin.New()
	srv.Register(router)

	res := doJSON(t, router, http.MethodPost, "/api/v1/apps/unknown/analytics", map[string]any{"ok": true})
	if res.Code != http.StatusNotFound {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
}
