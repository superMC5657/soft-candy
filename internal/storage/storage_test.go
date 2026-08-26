package storage

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalUploaderWritesBinary(t *testing.T) {
	dir := t.TempDir()
	u := &LocalUploader{Dir: dir}
	url, err := u.Upload(context.Background(), "setup.exe", "application/octet-stream", 5, strings.NewReader("hello"))
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if url != "/uploads/binaries/setup.exe" {
		t.Errorf("URL = %q, want /uploads/binaries/setup.exe", url)
	}
	data, err := os.ReadFile(filepath.Join(dir, "binaries", "setup.exe"))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(data) != "hello" {
		t.Errorf("file content = %q, want hello", data)
	}
}

func TestLocalUploaderAbsoluteURLWithBaseURL(t *testing.T) {
	dir := t.TempDir()
	u := &LocalUploader{Dir: dir, URLPrefix: "/uploads", BaseURL: "https://dl.example.com/"}
	url, err := u.Upload(context.Background(), "setup.exe", "application/octet-stream", 5, strings.NewReader("hello"))
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	// 必须返回带 host/scheme 的绝对 URL，桌面客户端才能直接解析 downloadUrl
	if url != "https://dl.example.com/uploads/binaries/setup.exe" {
		t.Errorf("URL = %q, want https://dl.example.com/uploads/binaries/setup.exe", url)
	}
}

func TestOssUploaderSignsAndReturnsCDNURL(t *testing.T) {
	var gotPath, gotAuth, gotType, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotType = r.Header.Get("Content-Type")
		if r.Header.Get("Date") == "" {
			t.Error("OSS 请求缺少 Date 头")
		}
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	u := &OssUploader{
		Bucket: "softcandy", Endpoint: srv.URL,
		AccessKeyID: "ak", AccessSecret: "sk", CDNBaseURL: "https://cdn.example.com",
	}
	url, err := u.Upload(context.Background(), "setup.exe", "application/octet-stream", 7, strings.NewReader("payload"))
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if url != "https://cdn.example.com/binaries/setup.exe" {
		t.Errorf("URL = %q, want CDN URL", url)
	}
	if gotPath != "/softcandy/binaries/setup.exe" {
		t.Errorf("path = %q, want /softcandy/binaries/setup.exe", gotPath)
	}
	if gotAuth == "" || !strings.HasPrefix(gotAuth, "OSS ak:") {
		t.Errorf("Authorization = %q, want OSS ak:...", gotAuth)
	}
	if gotType != "application/octet-stream" || gotBody != "payload" {
		t.Errorf("type/body = %q/%q, want octet-stream/payload", gotType, gotBody)
	}
}

func TestOssUploaderRequiresCredentials(t *testing.T) {
	u := &OssUploader{Bucket: "b"}
	if _, err := u.Upload(context.Background(), "setup.exe", "", 1, strings.NewReader("x")); err == nil {
		t.Fatal("缺少凭据时应返回错误")
	}
}
