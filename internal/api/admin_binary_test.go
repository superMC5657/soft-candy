package api

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"soft-candy/internal/auth"
	"soft-candy/internal/config"
	"soft-candy/internal/mail"
	"soft-candy/internal/pay"
	"soft-candy/internal/store"
)

func TestAdminUploadBinaryLocal(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	st := store.NewMemoryStore()
	srv := NewServer(&config.Config{SiteBaseURL: "http://example.com", UploadDir: dir}, st, &pay.MockProvider{}, &mail.ConsoleSender{})
	srv.Auth = auth.NewAuthenticator("devpassword", "", false, []byte("test-secret"), time.Hour)
	token, ok := srv.Auth.Login("devpassword", "")
	if !ok {
		t.Fatal("admin login failed")
	}
	router := gin.New()
	srv.Register(router)

	// 未认证 → 401
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/binaries", nil)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("未认证 status=%d, want 401", res.Code)
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", "setup.exe")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := fw.Write([]byte("binary-data")); err != nil {
		t.Fatalf("write form: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/v1/admin/binaries", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	res = httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("upload status=%d body=%s", res.Code, res.Body.String())
	}
	var out struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode upload: %v", err)
	}
	if out.URL == "" || !strings.HasPrefix(out.URL, "http://example.com/uploads/binaries/") {
		t.Fatalf("URL = %q, want http://example.com/uploads/binaries/...（绝对 URL）", out.URL)
	}
	diskPath := filepath.Join(dir, filepath.FromSlash(out.URL[len("http://example.com/uploads/"):]))
	data, err := os.ReadFile(diskPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(data) != "binary-data" {
		t.Errorf("file content = %q, want binary-data", data)
	}
}

func TestAdminUploadBinaryMissingFile(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st := store.NewMemoryStore()
	srv := NewServer(&config.Config{SiteBaseURL: "http://example.com", UploadDir: t.TempDir()}, st, &pay.MockProvider{}, &mail.ConsoleSender{})
	srv.Auth = auth.NewAuthenticator("devpassword", "", false, []byte("test-secret"), time.Hour)
	token, ok := srv.Auth.Login("devpassword", "")
	if !ok {
		t.Fatal("admin login failed")
	}
	router := gin.New()
	srv.Register(router)

	res := doAuthedJSON(t, router, http.MethodPost, "/api/v1/admin/binaries", token, map[string]any{"x": 1})
	if res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing file status=%d, want 422", res.Code)
	}
}
