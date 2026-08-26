package api

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"soft-candy/internal/auth"
	"soft-candy/internal/config"
	"soft-candy/internal/mail"
	"soft-candy/internal/pay"
	"soft-candy/internal/store"
)

// 前台「免费下载」入口由版本表派生（需求 2.26）：产品级手填 download_url 已移除，
// 公开接口的 downloadUrl 固定取 windows + stable 的最新版本安装包地址，随发布自动更新。
func TestStorefrontDownloadFromLatestStable(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st := store.NewMemoryStore()
	srv := NewServer(&config.Config{SiteBaseURL: "http://example.com"}, st, &pay.MockProvider{}, &mail.ConsoleSender{})
	srv.Auth = auth.NewAuthenticator("devpassword", "", false, []byte("test-secret"), time.Hour)
	token, ok := srv.Auth.Login("devpassword", "")
	if !ok {
		t.Fatal("admin login failed")
	}

	router := gin.New()
	srv.Register(router)

	publish := func(slug string, payload map[string]any) {
		t.Helper()
		res := doAuthedJSON(t, router, http.MethodPost, "/api/v1/admin/apps/"+slug+"/versions", token, payload)
		if res.Code != http.StatusCreated {
			t.Fatalf("publish %v status=%d body=%s", payload, res.Code, res.Body.String())
		}
	}

	// 未发布任何版本：downloadUrl 为空，前台隐藏下载按钮
	var detail store.App
	res := doJSON(t, router, http.MethodGet, "/api/v1/apps/sujiya", nil)
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &detail) != nil || detail.DownloadURL != "" {
		t.Fatalf("未发布版本时 downloadUrl 应为空，got %+v body=%s", detail, res.Body.String())
	}

	// stable(windows) 1.2.10 + beta(windows) 2.0.0 + stable(macos) 1.1.0
	publish("sujiya", map[string]any{
		"version": "1.2.10", "channel": "stable", "downloadUrl": "https://cdn.example.com/sujiya/1.2.10/setup.exe",
	})
	publish("sujiya", map[string]any{
		"version": "2.0.0", "channel": "beta", "downloadUrl": "https://cdn.example.com/sujiya/beta/setup.exe",
	})
	publish("sujiya", map[string]any{
		"version": "1.1.0", "platform": "macos", "channel": "stable",
		"downloadUrl": "https://cdn.example.com/sujiya/1.1.0/mac.dmg",
	})

	// 详情页：稳定版最新 1.2.10 优先于 beta 2.0.0 与 macos 1.1.0
	res = doJSON(t, router, http.MethodGet, "/api/v1/apps/sujiya", nil)
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &detail) != nil {
		t.Fatalf("getApp status=%d body=%s", res.Code, res.Body.String())
	}
	if detail.DownloadURL != "https://cdn.example.com/sujiya/1.2.10/setup.exe" {
		t.Errorf("详情页 downloadUrl = %q, want 最新 stable(windows) 1.2.10", detail.DownloadURL)
	}

	// 首页列表：同样派生；无版本产品保持为空
	var apps []store.App
	res = doJSON(t, router, http.MethodGet, "/api/v1/apps", nil)
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &apps) != nil {
		t.Fatalf("listApps status=%d body=%s", res.Code, res.Body.String())
	}
	bySlug := map[string]store.App{}
	for _, a := range apps {
		bySlug[a.Slug] = a
	}
	if bySlug["sujiya"].DownloadURL != "https://cdn.example.com/sujiya/1.2.10/setup.exe" {
		t.Errorf("列表 sujiya downloadUrl = %q, want 1.2.10", bySlug["sujiya"].DownloadURL)
	}
	if bySlug["jianqiexia"].DownloadURL != "" {
		t.Errorf("列表 jianqiexia downloadUrl = %q, want 空（无发布版本）", bySlug["jianqiexia"].DownloadURL)
	}

	// 再发布 stable(windows) 1.2.11：下载入口应自动指向新版本，无需任何产品级配置
	publish("sujiya", map[string]any{
		"version": "1.2.11", "channel": "stable", "downloadUrl": "https://cdn.example.com/sujiya/1.2.11/setup.exe",
	})
	res = doJSON(t, router, http.MethodGet, "/api/v1/apps/sujiya", nil)
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &detail) != nil {
		t.Fatalf("getApp status=%d body=%s", res.Code, res.Body.String())
	}
	if detail.DownloadURL != "https://cdn.example.com/sujiya/1.2.11/setup.exe" {
		t.Errorf("新版本发布后 downloadUrl = %q, want 1.2.11（应自动跟随最新 stable）", detail.DownloadURL)
	}
}
