package analytics

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

func TestSessionLogsParsedPayload(t *testing.T) {
	var buf bytes.Buffer
	c := &Session{Out: &buf}
	err := c.Handle(context.Background(), Request{
		AppSlug: "z-ffmpeg",
		Payload: []byte(`{
			"deviceId": "0b8522fa-a440-4161-8e93-d5cd5b19ffc5",
			"licenseStatus": "pro",
			"version": "0.3.0",
			"os": "Windows 10 (19045)",
			"arch": "x86_64",
			"sessionStart": 100,
			"sessionEnd": 190,
			"jobsAdded": 3,
			"events": {"page_view:/": 1, "page_view:/queue": 2}
		}`),
	})
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"[analytics][session]",
		"app=z-ffmpeg",
		"deviceId=0b8522fa-a440-4161-8e93-d5cd5b19ffc5",
		"licenseStatus=pro",
		"version=0.3.0",
		"duration=90s",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("log missing %q: %s", want, out)
		}
	}
}

func TestSessionSinksCanonicalEvent(t *testing.T) {
	var got *Event
	c := &Session{Out: &bytes.Buffer{}, Sink: func(_ context.Context, e Event) error {
		got = &e
		return nil
	}}
	err := c.Handle(context.Background(), Request{
		AppID:   7,
		AppSlug: "z-ffmpeg",
		Payload: []byte(`{"deviceId":"dev-1","licenseStatus":"free","version":"0.3.0","os":"Windows 10","arch":"x86_64","sessionStart":100,"sessionEnd":160}`),
	})
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if got == nil {
		t.Fatal("sink not called")
	}
	if got.AppID != 7 || got.EventType != "session" || got.DeviceID != "dev-1" ||
		got.LicenseStatus != "free" || got.Version != "0.3.0" || got.OS != "Windows 10" ||
		got.Arch != "x86_64" {
		t.Fatalf("unexpected event: %+v", got)
	}
	if !got.EventAt.Equal(time.Unix(100, 0)) {
		t.Fatalf("EventAt = %v, want %v", got.EventAt, time.Unix(100, 0))
	}
	if string(got.Payload) == "" {
		t.Fatal("payload not preserved")
	}
}

func TestSessionToleratesUnknownFields(t *testing.T) {
	var buf bytes.Buffer
	c := &Session{Out: &buf}
	// 自有字段（presets / ffmpegDownloaded / 嵌套 events）不应导致解析失败
	payload := `{"deviceId":"dev-1","licenseStatus":"pro","version":"0.3.0","os":"Windows 10 (19045)","arch":"x86_64","sessionStart":1788114825,"sessionEnd":1788114825,"commandsExported":0,"ffmpegDownloaded":0,"hwAccelJobs":0,"presets":{"exported":0,"imported":0,"saved":0},"events":{"page_view:/":1,"page_view:/history":2}}`
	if err := c.Handle(context.Background(), Request{AppSlug: "z-ffmpeg", Payload: []byte(payload)}); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if !strings.Contains(buf.String(), "duration=0s") {
		t.Fatalf("log missing duration=0s: %s", buf.String())
	}
}

func TestSessionRejectsInvalidPayload(t *testing.T) {
	var buf bytes.Buffer
	c := &Session{Out: &buf}
	if err := c.Handle(context.Background(), Request{AppSlug: "z-ffmpeg", Payload: []byte(`not-json`)}); err == nil {
		t.Fatal("Handle should fail for invalid JSON")
	}
}
