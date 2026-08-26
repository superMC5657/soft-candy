package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"soft-candy/internal/analytics"
)

// seedTracking 以当前时间写入 n 条埋点事件并返回。
// 覆盖两个 seed 产品（sujiya ID=1、jianqiexia ID=2）与 pro/free 两种授权状态。
func seedTracking(t *testing.T, s *MemoryStore, n int) []TrackingEvent {
	t.Helper()
	ctx := context.Background()
	apps := []string{"sujiya", "jianqiexia"}
	events := make([]TrackingEvent, 0, n)
	for i := 0; i < n; i++ {
		appSlug := apps[i%len(apps)]
		idx, ok := s.appBySlug[appSlug]
		if !ok {
			t.Fatalf("seed app %s 不存在", appSlug)
		}
		ev := TrackingEvent{
			AppID:         s.apps[idx].ID,
			EventType:     "session",
			DeviceID:      "device-" + string(rune('A'+i%4)),
			LicenseStatus: []string{"pro", "free"}[i%2],
			Version:       "0.5.0",
			OS:            "Windows",
			Arch:          "x86_64",
			EventAt:       time.Now().Add(-time.Duration(i) * time.Minute),
			ReceivedAt:    time.Now(),
			Payload:       []byte(`{"ok":true}`),
		}
		if err := s.RecordTrackingEvent(ctx, &ev); err != nil {
			t.Fatalf("RecordTrackingEvent #%d: %v", i, err)
		}
		events = append(events, ev)
	}
	return events
}

func TestMemoryTrackingSummary(t *testing.T) {
	s := NewMemoryStore()
	events := seedTracking(t, s, 8)

	sum, err := s.TrackingSummary(context.Background(), "", 7)
	if err != nil {
		t.Fatalf("TrackingSummary: %v", err)
	}
	if sum.Totals.Sessions != int64(len(events)) {
		t.Errorf("Sessions = %d, want %d", sum.Totals.Sessions, len(events))
	}
	if sum.Totals.ActiveDevices != 4 {
		t.Errorf("ActiveDevices = %d, want 4", sum.Totals.ActiveDevices)
	}
	if sum.Totals.PaidSessions != 4 || sum.Totals.FreeSessions != 4 {
		t.Errorf("Paid/Free = %d/%d, want 4/4", sum.Totals.PaidSessions, sum.Totals.FreeSessions)
	}
	if len(sum.Daily) != 7 {
		t.Errorf("Daily 长度 = %d, want 7", len(sum.Daily))
	}
	if sum.Daily[len(sum.Daily)-1].Sessions != 8 {
		t.Errorf("今日会话数 = %d, want 8", sum.Daily[len(sum.Daily)-1].Sessions)
	}
	if len(sum.ByLicense) != 2 {
		t.Errorf("ByLicense 长度 = %d, want 2", len(sum.ByLicense))
	}

	// 按应用过滤：sujiya（ID=1）应有 4 条，jianqiexia（ID=2）不应混入
	only, err := s.TrackingSummary(context.Background(), "sujiya", 7)
	if err != nil {
		t.Fatalf("TrackingSummary(sujiya): %v", err)
	}
	if only.Totals.Sessions != 4 {
		t.Errorf("sujiya Sessions = %d, want 4", only.Totals.Sessions)
	}
	if only.Totals.ActiveDevices != 2 {
		t.Errorf("sujiya ActiveDevices = %d, want 2（设备 A/C 交替，去重后 2 个）", only.Totals.ActiveDevices)
	}

	// 不存在的应用返回 ErrNotFound
	if _, err := s.TrackingSummary(context.Background(), "no-such-app", 7); !errors.Is(err, ErrNotFound) {
		t.Errorf("不存在应用 err = %v, want ErrNotFound", err)
	}

	// days<1 归一为 1
	one, err := s.TrackingSummary(context.Background(), "", 0)
	if err != nil {
		t.Fatalf("TrackingSummary(days=0): %v", err)
	}
	if one.Days != 1 || len(one.Daily) != 1 {
		t.Errorf("days=0 归一后 = %d / len=%d, want 1/1", one.Days, len(one.Daily))
	}

	// 窗口外事件不计入：插入一条 8 天前的旧事件后，近 1 天窗口仍只统计 seed 的 8 条，
	// 且旧设备 old-device 不计入活跃设备。
	old := TrackingEvent{
		AppID: 1, EventType: "session", DeviceID: "old-device",
		LicenseStatus: "pro", Version: "0.1.0", OS: "Windows",
		ReceivedAt: time.Now().AddDate(0, 0, -8), Payload: []byte(`{}`),
	}
	if err := s.RecordTrackingEvent(context.Background(), &old); err != nil {
		t.Fatalf("RecordTrackingEvent(old): %v", err)
	}
	recent, err := s.TrackingSummary(context.Background(), "", 1)
	if err != nil {
		t.Fatalf("TrackingSummary(days=1): %v", err)
	}
	if recent.Totals.Sessions != 8 {
		t.Errorf("近 1 天 Sessions = %d, want 8（8 天前的旧事件应被窗口过滤）", recent.Totals.Sessions)
	}
	if recent.Totals.ActiveDevices != 4 {
		t.Errorf("近 1 天 ActiveDevices = %d, want 4（old-device 不应计入）", recent.Totals.ActiveDevices)
	}
}

func TestMemoryDeleteAppClearsTrackingEvents(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()
	seedTracking(t, s, 8)

	if err := s.DeleteApp(ctx, "sujiya"); err != nil {
		t.Fatalf("DeleteApp(sujiya): %v", err)
	}
	sum, err := s.TrackingSummary(ctx, "", 7)
	if err != nil {
		t.Fatalf("TrackingSummary(after delete): %v", err)
	}
	if sum.Totals.Sessions != 4 || sum.Totals.ActiveDevices != 2 {
		t.Errorf("删除产品后 Sessions/Devices = %d/%d, want 4/2（埋点应随产品级联清理）",
			sum.Totals.Sessions, sum.Totals.ActiveDevices)
	}
	if _, err := s.TrackingSummary(ctx, "sujiya", 7); !errors.Is(err, ErrNotFound) {
		t.Errorf("删除后按产品聚合 err = %v, want ErrNotFound", err)
	}
}

func TestMemoryTrackingSummaryWindowStartsAtLocalDay(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()
	idx := s.appBySlug["sujiya"]
	appID := s.apps[idx].ID
	now := time.Now()

	// 昨天同一时刻在旧滚动窗口内，但不在“今天零点”开始的自然日窗口内。
	events := []TrackingEvent{
		{AppID: appID, EventType: "session", DeviceID: "window-device", LicenseStatus: "pro",
			Version: "0.5.0", OS: "Windows", ReceivedAt: now.AddDate(0, 0, -1)},
		{AppID: appID, EventType: "session", DeviceID: "window-device", LicenseStatus: "pro",
			Version: "0.5.0", OS: "Windows", ReceivedAt: now},
	}
	for i := range events {
		if err := s.RecordTrackingEvent(ctx, &events[i]); err != nil {
			t.Fatalf("RecordTrackingEvent #%d: %v", i, err)
		}
	}

	sum, err := s.TrackingSummary(ctx, "", 1)
	if err != nil {
		t.Fatalf("TrackingSummary: %v", err)
	}
	if sum.Totals.Sessions != 1 || sum.Totals.ActiveDevices != 1 {
		t.Errorf("近 1 天 Sessions/Devices = %d/%d, want 1/1（昨天事件不应计入自然日窗口）",
			sum.Totals.Sessions, sum.Totals.ActiveDevices)
	}
	if len(sum.Daily) != 1 || sum.Daily[0].Sessions != 1 {
		t.Errorf("Daily = %+v, want 仅今日 1 条会话", sum.Daily)
	}
	if len(sum.ByLicense) != 1 || sum.ByLicense[0].Count != 1 {
		t.Errorf("ByLicense = %+v, want 仅 pro 1 条会话", sum.ByLicense)
	}
}

func TestMemoryFeatureDistribution(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()
	idx := s.appBySlug["sujiya"]
	appID := s.apps[idx].ID
	now := time.Now()
	events := []TrackingEvent{
		{AppID: appID, EventType: "session", DeviceID: "dev-a", LicenseStatus: "pro",
			Version: "0.5.0", OS: "Windows", ReceivedAt: now, Payload: []byte(`{"formats":{"jpg":2,"png":1}}`)},
		{AppID: appID, EventType: "session", DeviceID: "dev-b", LicenseStatus: "free",
			Version: "0.5.0", OS: "Windows", ReceivedAt: now, Payload: []byte(`{"formats":{"jpg":1}}`)},
	}
	for i := range events {
		if err := s.RecordTrackingEvent(ctx, &events[i]); err != nil {
			t.Fatalf("RecordTrackingEvent #%d: %v", i, err)
		}
	}
	sum, err := s.TrackingSummary(ctx, "sujiya", 7)
	if err != nil {
		t.Fatalf("TrackingSummary: %v", err)
	}
	if len(sum.ByFeature) != 2 || sum.ByFeature[0].Key != "jpg" || sum.ByFeature[0].Count != 3 ||
		sum.ByFeature[1].Key != "png" || sum.ByFeature[1].Count != 1 {
		t.Errorf("ByFeature = %+v, want jpg=3, png=1", sum.ByFeature)
	}
}

func TestMemoryListAnalyticsOutboxOmitsPayload(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()
	idx := s.appBySlug["sujiya"]
	appID := s.apps[idx].ID

	if err := s.EnqueueEvent(ctx, analytics.QueuedEvent{
		AppID: appID, EventType: "session", DeviceID: "dev-payload",
		Payload: []byte(`{"secret":true}`),
		NextAt:  time.Now(),
	}); err != nil {
		t.Fatalf("EnqueueEvent: %v", err)
	}

	items, total, err := s.ListAnalyticsOutbox(ctx, "", 20, 0)
	if err != nil {
		t.Fatalf("ListAnalyticsOutbox: %v", err)
	}
	if total != 1 || len(items) != 1 {
		t.Fatalf("total/len = %d/%d, want 1/1", total, len(items))
	}
	if items[0].AppSlug != "sujiya" {
		t.Fatalf("AppSlug = %q, want sujiya", items[0].AppSlug)
	}
	if items[0].Payload != nil {
		t.Errorf("Payload = %s, want nil（列表接口不回传大字段）", items[0].Payload)
	}
}

func TestMemoryFeatureDistributionCoercesMalformedValues(t *testing.T) {
	now := time.Now()
	events := []TrackingEvent{
		{AppID: 1, EventType: "session", DeviceID: "dev-a", LicenseStatus: "pro",
			Version: "0.5.0", OS: "Windows", ReceivedAt: now,
			Payload: []byte(`{"formats":{"jpg":"2","png":5,"bad":9999999999999999999,"negative":"-1","decimal":"2.5","nested":{},"null":null}}`)},
		{AppID: 1, EventType: "session", DeviceID: "dev-b", LicenseStatus: "free",
			Version: "0.5.0", OS: "Windows", ReceivedAt: now,
			Payload: []byte(`{"formats":null}`)},
		{AppID: 1, EventType: "session", DeviceID: "dev-c", LicenseStatus: "free",
			Version: "0.5.0", OS: "Windows", ReceivedAt: now,
			Payload: []byte(`{"formats":{"jpg":1,"png":"3"}}`)},
	}

	got := map[string]int64{}
	for _, c := range featureCounts(events, 0, now.Add(-time.Hour), map[int64]string{1: "sujiya"}) {
		got[c.Key] = c.Count
	}
	if got["sujiya/jpg"] != 3 || got["sujiya/png"] != 8 {
		t.Fatalf("ByFeature = %+v, want sujiya/jpg=3, sujiya/png=8", got)
	}
	for _, key := range []string{"sujiya/bad", "sujiya/negative", "sujiya/decimal", "sujiya/nested", "sujiya/null"} {
		if got[key] != 0 {
			t.Errorf("ByFeature[%s] = %d, want 0", key, got[key])
		}
	}
}

// TestMemoryFeatureDistributionSplitsByApp 覆盖 byFeature 拆桶口径：全部应用时同名
// formats 键（如两类产品各自的 "png"）必须按 "appSlug/格式" 拆开，不得跨应用相加；
// 指定单应用时保持纯格式键。
func TestMemoryFeatureDistributionSplitsByApp(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()
	sujiyaID := s.apps[s.appBySlug["sujiya"]].ID
	jianqiexiaID := s.apps[s.appBySlug["jianqiexia"]].ID
	now := time.Now()
	events := []TrackingEvent{
		{AppID: sujiyaID, EventType: "session", DeviceID: "dev-a", LicenseStatus: "pro",
			Version: "0.5.0", OS: "Windows", ReceivedAt: now, Payload: []byte(`{"formats":{"png":2}}`)},
		{AppID: jianqiexiaID, EventType: "session", DeviceID: "dev-b", LicenseStatus: "free",
			Version: "0.1.0", OS: "Windows", ReceivedAt: now, Payload: []byte(`{"formats":{"png":3,"txt":1}}`)},
	}
	for i := range events {
		if err := s.RecordTrackingEvent(ctx, &events[i]); err != nil {
			t.Fatalf("RecordTrackingEvent #%d: %v", i, err)
		}
	}

	sum, err := s.TrackingSummary(ctx, "", 7) // 全部应用
	if err != nil {
		t.Fatalf("TrackingSummary: %v", err)
	}
	got := map[string]int64{}
	for _, c := range sum.ByFeature {
		got[c.Key] = c.Count
	}
	if got["sujiya/png"] != 2 || got["jianqiexia/png"] != 3 || got["jianqiexia/txt"] != 1 {
		t.Fatalf("ByFeature = %+v, want sujiya/png=2, jianqiexia/png=3, jianqiexia/txt=1（同名键跨应用不得相加）", sum.ByFeature)
	}
	if got["png"] != 0 {
		t.Fatalf("ByFeature 出现未拆桶的裸键 png: %+v", sum.ByFeature)
	}

	one, err := s.TrackingSummary(ctx, "sujiya", 7) // 指定单应用：纯格式键
	if err != nil {
		t.Fatalf("TrackingSummary(sujiya): %v", err)
	}
	if len(one.ByFeature) != 1 || one.ByFeature[0].Key != "png" || one.ByFeature[0].Count != 2 {
		t.Fatalf("ByFeature(sujiya) = %+v, want png=2", one.ByFeature)
	}
}

func TestFeatureFormatValueMirrorsPostgresCoercion(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want int64
		ok   bool
	}{
		{name: "plain number", raw: `5`, want: 5, ok: true},
		{name: "numeric string", raw: `"5"`, want: 5, ok: true},
		{name: "nine digit number", raw: `999999999`, want: 999999999, ok: true},
		{name: "too many digits", raw: `9999999999999999999`, want: 0, ok: false},
		{name: "too many digit string", raw: `"9999999999999999999"`, want: 0, ok: false},
		{name: "negative", raw: `-1`, want: 0, ok: false},
		{name: "decimal", raw: `2.5`, want: 0, ok: false},
		{name: "boolean", raw: `true`, want: 0, ok: false},
		{name: "null", raw: `null`, want: 0, ok: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := featureFormatValue([]byte(tt.raw))
			if got != tt.want || ok != tt.ok {
				t.Fatalf("featureFormatValue(%s) = (%d, %v), want (%d, %v)", tt.raw, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestAddFeatureCountClampsAtMaxInt64(t *testing.T) {
	if got := addFeatureCount(10, 5); got != 15 {
		t.Fatalf("addFeatureCount(10, 5) = %d, want 15", got)
	}
	if got := addFeatureCount(maxInt64-5, 10); got != maxInt64 {
		t.Fatalf("addFeatureCount(maxInt64-5, 10) = %d, want %d", got, maxInt64)
	}
	if got := addFeatureCount(maxInt64, 1); got != maxInt64 {
		t.Fatalf("addFeatureCount(maxInt64, 1) = %d, want %d", got, maxInt64)
	}
}
