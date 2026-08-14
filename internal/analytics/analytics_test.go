package analytics

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

type captureComponent struct {
	name string
	req  *Request
	err  error
}

func (c *captureComponent) Name() string {
	return c.name
}

func (c *captureComponent) Handle(_ context.Context, req Request) error {
	c.req = &req
	return c.err
}

func TestRegistryRoutesByAppSlug(t *testing.T) {
	fallback := &captureComponent{name: "fallback"}
	iv := &captureComponent{name: "image-viewer"}
	r := NewRegistry(fallback)
	r.Register("image-viewer", iv)

	ctx := context.Background()
	if err := r.Handle(ctx, Request{AppSlug: "image-viewer", Payload: []byte(`{"a":1}`)}); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if iv.req == nil || iv.req.AppSlug != "image-viewer" {
		t.Fatalf("image-viewer component not called: %+v", iv.req)
	}
	if fallback.req != nil {
		t.Fatalf("fallback should not be called for registered app: %+v", fallback.req)
	}

	if err := r.Handle(ctx, Request{AppSlug: "new-app", Payload: []byte(`{}`)}); err != nil {
		t.Fatalf("Handle fallback: %v", err)
	}
	if fallback.req == nil || fallback.req.AppSlug != "new-app" {
		t.Fatalf("fallback not called: %+v", fallback.req)
	}
}

func TestRegistryReturnsComponentError(t *testing.T) {
	want := errors.New("parse failed")
	r := NewRegistry(&captureComponent{name: "fallback", err: want})
	if err := r.Handle(context.Background(), Request{AppSlug: "app", Payload: []byte(`{}`)}); !errors.Is(err, want) {
		t.Fatalf("Handle error = %v, want %v", err, want)
	}
}

func TestImageViewerLogsParsedPayload(t *testing.T) {
	var buf bytes.Buffer
	c := &ImageViewer{Out: &buf}
	err := c.Handle(context.Background(), Request{
		AppSlug: "image-viewer",
		Payload: []byte(`{
			"deviceId": "dev-1",
			"licenseStatus": "free",
			"version": "0.3.3",
			"os": "Windows 11 Pro (build 26100)",
			"arch": "x86_64",
			"sessionStart": 100,
			"sessionEnd": 160,
			"imagesViewed": 2,
			"uniqueImages": 1,
			"formats": {"jpg": 2},
			"foldersViewed": 1,
			"cacheLevel": 0
		}`),
	})
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"[analytics][image-viewer]",
		"app=image-viewer",
		"deviceId=dev-1",
		"licenseStatus=free",
		"version=0.3.3",
		"duration=60s",
		"imagesViewed=2",
		"formats=map[jpg:2]",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("log missing %q: %s", want, out)
		}
	}
}

func TestImageViewerRejectsInvalidPayload(t *testing.T) {
	var buf bytes.Buffer
	c := &ImageViewer{Out: &buf}
	if err := c.Handle(context.Background(), Request{AppSlug: "image-viewer", Payload: []byte(`not-json`)}); err == nil {
		t.Fatal("Handle should fail for invalid JSON")
	}
}
