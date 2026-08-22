package api

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"soft-candy/internal/auth"
	"soft-candy/internal/config"
	"soft-candy/internal/mail"
	"soft-candy/internal/pay"
	"soft-candy/internal/store"
)

func newMediaTestServer(t *testing.T) (*gin.Engine, string, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	uploadDir := t.TempDir()
	st := store.NewMemoryStore()
	srv := NewServer(&config.Config{SiteBaseURL: "http://example.com", UploadDir: uploadDir}, st, &pay.MockProvider{}, &mail.ConsoleSender{})
	srv.Auth = auth.NewAuthenticator("devpassword", "", false, []byte("test-secret"), time.Hour)

	token, ok := srv.Auth.Login("devpassword", "")
	if !ok {
		t.Fatal("admin login failed")
	}

	router := gin.New()
	srv.Register(router)
	return router, token, uploadDir
}

// pngHeader 是 PNG 魔数，足以让 http.DetectContentType 识别为 image/png
var pngHeader = []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}

func multipartBody(t *testing.T, content []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("file", "cover.png")
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("write form file: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	return &buf, w.FormDataContentType()
}

func doUpload(router http.Handler, token string, body *bytes.Buffer, contentType string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/media", body)
	req.Header.Set("Content-Type", contentType)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestAdminUploadMedia(t *testing.T) {
	router, token, uploadDir := newMediaTestServer(t)

	body, contentType := multipartBody(t, pngHeader)
	res := doUpload(router, token, body, contentType)
	if res.Code != http.StatusCreated {
		t.Fatalf("upload status=%d body=%s", res.Code, res.Body.String())
	}
	var uploaded struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &uploaded); err != nil {
		t.Fatalf("decode upload response: %v", err)
	}
	if want := "/uploads/apps/"; len(uploaded.URL) < len(want) || uploaded.URL[:len(want)] != want {
		t.Fatalf("unexpected url: %s", uploaded.URL)
	}
	if _, err := os.Stat(filepath.Join(uploadDir, "apps", filepath.Base(uploaded.URL))); err != nil {
		t.Fatalf("uploaded file missing on disk: %v", err)
	}
}

func TestAdminUploadMediaRejections(t *testing.T) {
	router, token, _ := newMediaTestServer(t)

	// 未认证
	body, contentType := multipartBody(t, pngHeader)
	res := doUpload(router, "", body, contentType)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status=%d body=%s", res.Code, res.Body.String())
	}

	// 非图片内容（文本）→ 嗅探失败
	body, contentType = multipartBody(t, []byte("plain text, definitely not an image"))
	res = doUpload(router, token, body, contentType)
	if res.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("non-image status=%d body=%s", res.Code, res.Body.String())
	}

	// 超过 5MB（靠 multipart 解析后的实际大小判定）
	oversize := append(append([]byte{}, pngHeader...), bytes.Repeat([]byte{0}, 5<<20+1)...)
	body, contentType = multipartBody(t, oversize)
	res = doUpload(router, token, body, contentType)
	if res.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize status=%d body=%s", res.Code, res.Body.String())
	}
}

// Content-Length 未知（chunked，值为 -1）时按头的预检失效，
// 必须由 MaxBytesReader 在 multipart 解析中兜底拒绝，不能等到文件落盘后
func TestAdminUploadMediaChunkedOversize(t *testing.T) {
	router, token, _ := newMediaTestServer(t)

	oversize := append(append([]byte{}, pngHeader...), bytes.Repeat([]byte{0}, 5<<20+1)...)
	body, contentType := multipartBody(t, oversize)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/media", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer "+token)
	req.ContentLength = -1 // 模拟 chunked 传输：请求体长度未知
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("chunked oversize status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestAdminAppCoverAndFeatureImages(t *testing.T) {
	router, token, _ := newMediaTestServer(t)

	res := doAuthedJSON(t, router, http.MethodPost, "/api/v1/admin/apps", token, map[string]any{
		"slug": "demo-app", "name": "演示应用", "price": 10,
		"coverImageUrl": "/uploads/apps/abc123.png",
		"features":      []map[string]any{{"title": "快", "text": "非常快", "imageUrl": "https://cdn.example.com/fast.png"}},
	})
	if res.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", res.Code, res.Body.String())
	}

	res = doJSON(t, router, http.MethodGet, "/api/v1/apps/demo-app", nil)
	if res.Code != http.StatusOK {
		t.Fatalf("get status=%d body=%s", res.Code, res.Body.String())
	}
	var app store.App
	if err := json.Unmarshal(res.Body.Bytes(), &app); err != nil {
		t.Fatalf("decode app: %v", err)
	}
	if app.CoverImageURL != "/uploads/apps/abc123.png" {
		t.Fatalf("unexpected coverImageUrl: %+v", app)
	}
	if len(app.Features) != 1 || app.Features[0].ImageURL != "https://cdn.example.com/fast.png" {
		t.Fatalf("unexpected features: %+v", app.Features)
	}

	// 更新可清空封面与配图（回退前台自动生成/纯文字）
	res = doAuthedJSON(t, router, http.MethodPut, "/api/v1/admin/apps/demo-app", token, map[string]any{
		"slug": "demo-app", "name": "演示应用", "price": 10,
		"features": []map[string]any{{"title": "快", "text": "非常快"}},
	})
	if res.Code != http.StatusOK {
		t.Fatalf("update status=%d body=%s", res.Code, res.Body.String())
	}
	res = doJSON(t, router, http.MethodGet, "/api/v1/apps/demo-app", nil)
	var updated store.App
	if err := json.Unmarshal(res.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode updated app: %v", err)
	}
	if updated.CoverImageURL != "" || updated.Features[0].ImageURL != "" {
		t.Fatalf("cover/feature image should be cleared: %+v", updated)
	}

	// 非法图片地址 → 422
	for _, payload := range []map[string]any{
		{"slug": "bad-app", "name": "坏应用", "price": 1, "coverImageUrl": "javascript:alert(1)"},
		{"slug": "bad-app", "name": "坏应用", "price": 1, "features": []map[string]any{{"title": "t", "text": "x", "imageUrl": "ftp://nope"}}},
	} {
		res = doAuthedJSON(t, router, http.MethodPost, "/api/v1/admin/apps", token, payload)
		if res.Code != http.StatusUnprocessableEntity {
			t.Fatalf("invalid image url status=%d body=%s", res.Code, res.Body.String())
		}
		var errBody struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &errBody); err != nil || errBody.Error != "INVALID_IMAGE_URL" {
			t.Fatalf("unexpected error body: %s", res.Body.String())
		}
	}
}
