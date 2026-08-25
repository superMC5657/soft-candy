package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"soft-candy/internal/auth"
	"soft-candy/internal/config"
	"soft-candy/internal/mail"
	"soft-candy/internal/pay"
	"soft-candy/internal/store"
)

func TestAdminVersionDownloadSourceTypes(t *testing.T) {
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

	versions := []map[string]any{
		{
			"version":     "1.2.10",
			"sourceType":  "github",
			"downloadUrl": "https://github.com/soft-candy/sujiya/releases/download/1.2.10/setup.exe",
			"notes":       "修复若干问题",
		},
		{
			"version":     "1.1.0",
			"sourceType":  "oss_cdn",
			"downloadUrl": "https://cdn.example.com/sujiya/1.1.0/setup.exe",
		},
		{
			"version":     "1.0.0",
			"downloadUrl": "https://cdn.example.com/sujiya/1.0.0/setup.exe",
		},
	}

	for _, payload := range versions {
		res := doAuthedJSON(t, router, http.MethodPost, "/api/v1/admin/apps/sujiya/versions", token, payload)
		if res.Code != http.StatusCreated {
			t.Fatalf("publish status=%d body=%s", res.Code, res.Body.String())
		}
	}

	res := doJSON(t, router, http.MethodGet, "/api/v1/apps/sujiya/latest", nil)
	if res.Code != http.StatusOK {
		t.Fatalf("latest status=%d body=%s", res.Code, res.Body.String())
	}
	var latest store.Version
	if err := json.Unmarshal(res.Body.Bytes(), &latest); err != nil {
		t.Fatalf("decode latest: %v", err)
	}
	if latest.Version != "1.2.10" || latest.SourceType != store.DownloadSourceGitHub {
		t.Fatalf("unexpected latest: %+v", latest)
	}

	res = doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/apps/sujiya/versions", token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", res.Code, res.Body.String())
	}
	var list []store.Version
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("unexpected version count: %d", len(list))
	}
	foundDefault := false
	for _, v := range list {
		if v.Version == "1.0.0" {
			foundDefault = true
			if v.SourceType != store.DownloadSourceOSSCDN {
				t.Fatalf("empty sourceType should default to oss_cdn: %+v", v)
			}
		}
	}
	if !foundDefault {
		t.Fatalf("version 1.0.0 not found in list: %+v", list)
	}

	res = doAuthedJSON(t, router, http.MethodPost, "/api/v1/admin/apps/sujiya/versions", token, map[string]any{
		"version":     "9.9.9",
		"sourceType":  "s3",
		"downloadUrl": "https://example.com/setup.exe",
	})
	if res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid source status=%d body=%s", res.Code, res.Body.String())
	}
	var errBody struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &errBody); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if errBody.Error != "INVALID_DOWNLOAD_SOURCE" {
		t.Fatalf("unexpected error: %s", res.Body.String())
	}
}

func TestAdminDeleteVersion(t *testing.T) {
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

	// 发布两个版本，随后删除最新版
	for _, v := range []string{"1.0.0", "2.0.0"} {
		res := doAuthedJSON(t, router, http.MethodPost, "/api/v1/admin/apps/sujiya/versions", token, map[string]any{
			"version":     v,
			"downloadUrl": "https://cdn.example.com/sujiya/" + v + "/setup.exe",
		})
		if res.Code != http.StatusCreated {
			t.Fatalf("publish %s status=%d body=%s", v, res.Code, res.Body.String())
		}
	}

	del := doAuthedJSON(t, router, http.MethodDelete,
		"/api/v1/admin/apps/sujiya/versions/windows/stable/2.0.0", token, nil)
	if del.Code != http.StatusOK {
		t.Fatalf("delete status=%d body=%s", del.Code, del.Body.String())
	}

	// 列表不再包含已删除版本
	res := doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/apps/sujiya/versions", token, nil)
	var list []store.Version
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(list) != 1 || list[0].Version != "1.0.0" {
		t.Fatalf("unexpected versions after delete: %+v", list)
	}

	// 公开接口回退到剩余最新版本
	latest := doJSON(t, router, http.MethodGet, "/api/v1/apps/sujiya/latest", nil)
	if latest.Code != http.StatusOK {
		t.Fatalf("latest status=%d body=%s", latest.Code, latest.Body.String())
	}
	var latestV store.Version
	if err := json.Unmarshal(latest.Body.Bytes(), &latestV); err != nil {
		t.Fatalf("decode latest: %v", err)
	}
	if latestV.Version != "1.0.0" {
		t.Fatalf("unexpected latest: %+v", latestV)
	}

	// 重复删除已不存在的版本 → 404 VERSION_NOT_FOUND
	gone := doAuthedJSON(t, router, http.MethodDelete,
		"/api/v1/admin/apps/sujiya/versions/windows/stable/2.0.0", token, nil)
	if gone.Code != http.StatusNotFound {
		t.Fatalf("delete missing status=%d body=%s", gone.Code, gone.Body.String())
	}
	var errBody struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(gone.Body.Bytes(), &errBody); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if errBody.Error != "VERSION_NOT_FOUND" {
		t.Fatalf("unexpected error: %s", gone.Body.String())
	}
}

func doAuthedJSON(t *testing.T, router http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(payload))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}
