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

// newAnalyticsFixture 搭建后台鉴权路由 + 注册带 sink 的 image-viewer 埋点组件。
func newAnalyticsFixture(t *testing.T) (*store.MemoryStore, *gin.Engine, string, *[]analytics.Event) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	st := store.NewMemoryStore()
	srv := NewServer(&config.Config{SiteBaseURL: "http://example.com"}, st, &pay.MockProvider{}, &mail.ConsoleSender{})
	token := enableAdminAuth(t, srv)

	captured := []analytics.Event{}
	iv := analytics.NewImageViewer()
	iv.Sink = func(ctx context.Context, e analytics.Event) error {
		captured = append(captured, e)
		// 与 main.go 一致：canonical Event → store 落库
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

	router := gin.New()
	srv.Register(router)
	return st, router, token, &captured
}

// TestAnalyticsPostRecordsEvent 覆盖：埋点上报 → handler 校验产品存在并注入 AppID →
// 组件解析后经 Sink 产出 canonical Event → 可在 store 聚合到。
func TestAnalyticsPostRecordsEvent(t *testing.T) {
	st, router, _, captured := newAnalyticsFixture(t)

	// image-viewer 需先创建为产品（seed 只有 sujiya / jianqiexia）
	if err := st.CreateApp(context.Background(), &store.App{
		Slug: "image-viewer", Name: "看图王", Category: "工具", Price: 30,
	}); err != nil {
		t.Fatalf("CreateApp: %v", err)
	}
	app, err := st.GetAppBySlug(context.Background(), "image-viewer")
	if err != nil {
		t.Fatalf("GetAppBySlug: %v", err)
	}

	body := `{
		"deviceId": "dev-1", "licenseStatus": "pro", "version": "0.5.0",
		"os": "Windows 11", "arch": "x86_64",
		"sessionStart": 1725000000, "sessionEnd": 1725000060,
		"imagesViewed": 3, "uniqueImages": 2, "foldersViewed": 1, "cacheLevel": 0,
		"formats": {"jpg": 3}
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/image-viewer/analytics", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("POST analytics status=%d body=%s", res.Code, res.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil || out["ok"] != true {
		t.Fatalf("响应应为 {ok:true}: %s", res.Body.String())
	}

	// Sink 应收到 canonical Event：AppID 来自 handler 校验后的产品
	if len(*captured) != 1 {
		t.Fatalf("Sink 收到 %d 条事件, want 1", len(*captured))
	}
	ev := (*captured)[0]
	if ev.AppID != app.ID {
		t.Errorf("AppID = %d, want %d", ev.AppID, app.ID)
	}
	if ev.EventType != "session" || ev.DeviceID != "dev-1" || ev.LicenseStatus != "pro" || ev.Version != "0.5.0" {
		t.Errorf("canonical 字段不正确: %+v", ev)
	}
	if ev.EventAt.Unix() != 1725000000 {
		t.Errorf("EventAt = %d, want 1725000000", ev.EventAt.Unix())
	}

	// store 聚合应能统计到这条会话
	sum, err := st.TrackingSummary(context.Background(), "image-viewer", 7)
	if err != nil {
		t.Fatalf("TrackingSummary: %v", err)
	}
	if sum.Totals.Sessions != 1 || sum.Totals.ActiveDevices != 1 || sum.Totals.PaidSessions != 1 {
		t.Errorf("聚合结果不正确: %+v", sum.Totals)
	}
}

// TestAnalyticsPostUnknownApp 覆盖：不存在或已下架的产品返回 404 APP_NOT_FOUND。
func TestAnalyticsPostUnknownApp(t *testing.T) {
	_, router, _, _ := newAnalyticsFixture(t)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/no-such-app/analytics", bytes.NewBufferString(`{}`))
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusNotFound {
		t.Fatalf("status=%d, want 404", res.Code)
	}
}

// TestAdminAnalyticsSummary 覆盖看板聚合端点：鉴权、按 app 过滤、404、非法 days 回退。
func TestAdminAnalyticsSummary(t *testing.T) {
	st, router, token, _ := newAnalyticsFixture(t)
	ctx := context.Background()
	app, err := st.GetAppBySlug(ctx, "sujiya")
	if err != nil {
		t.Fatalf("GetAppBySlug: %v", err)
	}
	now := time.Now()
	for _, ev := range []store.TrackingEvent{
		{AppID: app.ID, EventType: "session", DeviceID: "dev-a", LicenseStatus: "pro", Version: "0.5.0", OS: "Windows", Arch: "x86_64", EventAt: now, ReceivedAt: now, Payload: []byte(`{}`)},
		{AppID: app.ID, EventType: "session", DeviceID: "dev-a", LicenseStatus: "pro", Version: "0.5.0", OS: "Windows", Arch: "x86_64", EventAt: now, ReceivedAt: now, Payload: []byte(`{}`)},
		{AppID: app.ID, EventType: "session", DeviceID: "dev-b", LicenseStatus: "free", Version: "0.4.0", OS: "Windows", Arch: "arm64", EventAt: now, ReceivedAt: now, Payload: []byte(`{"formats":{"jpg":2,"png":1}}`)},
	} {
		if err := st.RecordTrackingEvent(ctx, &ev); err != nil {
			t.Fatalf("RecordTrackingEvent: %v", err)
		}
	}

	// 未认证 → 401
	res := doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/analytics/summary?app=sujiya&days=7", "", nil)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("未认证 status=%d, want 401", res.Code)
	}

	// 正常聚合
	res = doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/analytics/summary?app=sujiya&days=7", token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("summary status=%d body=%s", res.Code, res.Body.String())
	}
	var sum store.TrackingSummary
	if err := json.Unmarshal(res.Body.Bytes(), &sum); err != nil {
		t.Fatalf("decode summary: %v", err)
	}
	if sum.Days != 7 || len(sum.Daily) != 7 {
		t.Errorf("Days/len(Daily) = %d/%d, want 7/7", sum.Days, len(sum.Daily))
	}
	if sum.Totals.Sessions != 3 || sum.Totals.ActiveDevices != 2 {
		t.Errorf("Sessions/Devices = %d/%d, want 3/2", sum.Totals.Sessions, sum.Totals.ActiveDevices)
	}
	if sum.Totals.PaidSessions != 2 || sum.Totals.FreeSessions != 1 {
		t.Errorf("Paid/Free = %d/%d, want 2/1", sum.Totals.PaidSessions, sum.Totals.FreeSessions)
	}
	// 契约测试：API 必须返回前端读取的 camelCase JSON 字段，而不是 Go 默认的 PascalCase。
	var raw map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode raw summary: %v", err)
	}
	for _, key := range []string{"appSlug", "days", "totals", "daily", "byLicense", "byVersion", "byOS", "byArch", "byFeature"} {
		if _, ok := raw[key]; !ok {
			t.Errorf("响应缺少 camelCase 字段 %q: %s", key, res.Body.String())
		}
	}
	if len(sum.ByArch) != 2 || sum.ByArch[0].Key != "x86_64" || sum.ByArch[0].Count != 2 {
		t.Errorf("ByArch = %+v, want x86_64=2, arm64=1", sum.ByArch)
	}
	if len(sum.ByFeature) != 2 || sum.ByFeature[0].Key != "jpg" || sum.ByFeature[0].Count != 2 ||
		sum.ByFeature[1].Key != "png" || sum.ByFeature[1].Count != 1 {
		t.Errorf("ByFeature = %+v, want jpg=2, png=1", sum.ByFeature)
	}
	totals, ok := raw["totals"].(map[string]any)
	if !ok {
		t.Fatalf("totals 不是 JSON 对象: %#v", raw["totals"])
	}
	for _, key := range []string{"sessions", "activeDevices", "paidSessions", "freeSessions"} {
		if _, ok := totals[key]; !ok {
			t.Errorf("totals 缺少 camelCase 字段 %q: %s", key, res.Body.String())
		}
	}

	// 全部应用（不传 app）时 byFeature 按 appSlug 拆桶，同名格式键不得跨应用相加
	res = doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/analytics/summary?days=7", token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("summary(all) status=%d body=%s", res.Code, res.Body.String())
	}
	var all store.TrackingSummary
	if err := json.Unmarshal(res.Body.Bytes(), &all); err != nil {
		t.Fatalf("decode summary(all): %v", err)
	}
	if len(all.ByFeature) != 2 || all.ByFeature[0].Key != "sujiya/jpg" || all.ByFeature[0].Count != 2 ||
		all.ByFeature[1].Key != "sujiya/png" || all.ByFeature[1].Count != 1 {
		t.Errorf("ByFeature(all) = %+v, want sujiya/jpg=2, sujiya/png=1（全部应用拆桶）", all.ByFeature)
	}

	// 不存在的应用 → 404
	res = doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/analytics/summary?app=no-such-app", token, nil)
	if res.Code != http.StatusNotFound {
		t.Fatalf("不存在应用 status=%d, want 404", res.Code)
	}

	// 非法 days → 回退默认 14
	res = doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/analytics/summary?days=abc", token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("非法 days status=%d", res.Code)
	}
	var fallback store.TrackingSummary
	if err := json.Unmarshal(res.Body.Bytes(), &fallback); err != nil {
		t.Fatalf("decode fallback: %v", err)
	}
	if fallback.Days != 14 {
		t.Errorf("非法 days 回退后 Days = %d, want 14", fallback.Days)
	}
}

// TestAdminAnalyticsRetention 覆盖留存分析端点：鉴权、cohort 语义、404、非法 days 回退。
func TestAdminAnalyticsRetention(t *testing.T) {
	st, router, token, _ := newAnalyticsFixture(t)
	ctx := context.Background()
	app, err := st.GetAppBySlug(ctx, "sujiya")
	if err != nil {
		t.Fatalf("GetAppBySlug: %v", err)
	}
	now := time.Now()
	noon := func(daysAgo int) time.Time {
		d := now.AddDate(0, 0, -daysAgo)
		return time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, d.Location())
	}
	for _, ev := range []store.TrackingEvent{
		{AppID: app.ID, EventType: "session", DeviceID: "r-d0", LicenseStatus: "pro", Version: "0.5.0", OS: "Windows", Arch: "x86_64", EventAt: noon(1), ReceivedAt: noon(1), Payload: []byte(`{}`)},
		{AppID: app.ID, EventType: "session", DeviceID: "r-d0", LicenseStatus: "pro", Version: "0.5.0", OS: "Windows", Arch: "x86_64", EventAt: noon(0), ReceivedAt: noon(0), Payload: []byte(`{}`)},
		{AppID: app.ID, EventType: "session", DeviceID: "r-d1", LicenseStatus: "free", Version: "0.4.0", OS: "Windows", Arch: "arm64", EventAt: noon(1), ReceivedAt: noon(1), Payload: []byte(`{}`)},
		{AppID: app.ID, EventType: "session", DeviceID: "r-d2", LicenseStatus: "free", Version: "0.4.0", OS: "Windows", Arch: "arm64", EventAt: noon(3), ReceivedAt: noon(3), Payload: []byte(`{}`)},
		{AppID: app.ID, EventType: "session", DeviceID: "r-d2", LicenseStatus: "free", Version: "0.4.0", OS: "Windows", Arch: "arm64", EventAt: noon(0), ReceivedAt: noon(0), Payload: []byte(`{}`)},
	} {
		if err := st.RecordTrackingEvent(ctx, &ev); err != nil {
			t.Fatalf("RecordTrackingEvent: %v", err)
		}
	}

	// 未认证 → 401
	res := doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/analytics/retention?app=sujiya&days=7", "", nil)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("未认证 status=%d, want 401", res.Code)
	}

	// 正常聚合
	res = doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/analytics/retention?app=sujiya&days=7", token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("retention status=%d body=%s", res.Code, res.Body.String())
	}
	var ret store.TrackingRetention
	if err := json.Unmarshal(res.Body.Bytes(), &ret); err != nil {
		t.Fatalf("decode retention: %v", err)
	}
	if ret.Days != 7 || len(ret.Cohorts) != 7 {
		t.Errorf("Days/len(Cohorts) = %d/%d, want 7/7", ret.Days, len(ret.Cohorts))
	}
	byDay := map[string]store.RetentionCohort{}
	for _, c := range ret.Cohorts {
		byDay[c.Date] = c
	}
	yesterday := noon(1).Format("2006-01-02")
	// 昨天 cohort：r-d0 + r-d1，第 1 天仅 r-d0 活跃 → 1 台 50%
	c := byDay[yesterday]
	if c.Devices != 2 {
		t.Errorf("昨天 cohort 设备数 = %d, want 2", c.Devices)
	}
	found := false
	for _, p := range c.Retention {
		if p.Day == 1 {
			found = true
			if p.Devices != 1 || p.Rate != 50 {
				t.Errorf("第 1 天留存 = %+v, want Devices=1 Rate=50", p)
			}
		}
	}
	if !found {
		t.Errorf("昨天 cohort 缺少第 1 天留存点: %+v", c.Retention)
	}
	// 3 天前 cohort：r-d2 首次活跃于 3 天前 + 今天活跃 → 第 3 天留存 1 台
	c3 := byDay[noon(3).Format("2006-01-02")]
	if c3.Devices != 1 {
		t.Errorf("day3 cohort 设备数 = %d, want 1", c3.Devices)
	}
	for _, p := range c3.Retention {
		if p.Day == 3 && (p.Devices != 1 || p.Rate != 100) {
			t.Errorf("第 3 天留存 = %+v, want Devices=1 Rate=100", p)
		}
	}

	// 契约测试：响应含 camelCase 字段
	var raw map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode raw retention: %v", err)
	}
	for _, key := range []string{"appSlug", "days", "cohorts"} {
		if _, ok := raw[key]; !ok {
			t.Errorf("响应缺少 camelCase 字段 %q: %s", key, res.Body.String())
		}
	}

	// 不存在的应用 → 404
	res = doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/analytics/retention?app=no-such-app", token, nil)
	if res.Code != http.StatusNotFound {
		t.Fatalf("不存在应用 status=%d, want 404", res.Code)
	}

	// 非法 days → 回退默认 14
	res = doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/analytics/retention?days=abc", token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("非法 days status=%d", res.Code)
	}
	var fallback store.TrackingRetention
	if err := json.Unmarshal(res.Body.Bytes(), &fallback); err != nil {
		t.Fatalf("decode fallback: %v", err)
	}
	if fallback.Days != 14 || len(fallback.Cohorts) != 14 {
		t.Errorf("非法 days 回退后 Days/len = %d/%d, want 14/14", fallback.Days, len(fallback.Cohorts))
	}
}

func TestAdminAnalyticsExport(t *testing.T) {
	st, router, token, _ := newAnalyticsFixture(t)
	ctx := context.Background()
	app, err := st.GetAppBySlug(ctx, "sujiya")
	if err != nil {
		t.Fatalf("GetAppBySlug: %v", err)
	}
	now := time.Now()
	for _, ev := range []store.TrackingEvent{
		{AppID: app.ID, EventType: "session", DeviceID: "dev-a", LicenseStatus: "pro", Version: "0.5.0", OS: "Windows", Arch: "x86_64", EventAt: now, ReceivedAt: now, Payload: []byte(`{"formats":{"jpg":2,"png":1}}`)},
		{AppID: app.ID, EventType: "session", DeviceID: "dev-b", LicenseStatus: "free", Version: "0.4.0", OS: "Windows", Arch: "x86_64", EventAt: now, ReceivedAt: now, Payload: []byte(`{"formats":{"jpg":1}}`)},
	} {
		if err := st.RecordTrackingEvent(ctx, &ev); err != nil {
			t.Fatalf("RecordTrackingEvent: %v", err)
		}
	}

	// 未认证 → 401
	res := doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/analytics/export?app=sujiya&days=7", "", nil)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("未认证 status=%d, want 401", res.Code)
	}

	// 正常导出
	res = doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/analytics/export?app=sujiya&days=7", token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("export status=%d body=%s", res.Code, res.Body.String())
	}
	if ct := res.Header().Get("Content-Type"); ct != "text/csv; charset=utf-8" {
		t.Errorf("Content-Type = %q, want text/csv; charset=utf-8", ct)
	}
	body := res.Body.String()
	for _, want := range []string{
		"section,key,value",
		"totals,sessions,2",
		"totals,paidSessions,1",
		"totals,freeSessions,1",
		"daily,",
		"byLicense,pro,1",
		"byLicense,free,1",
		"byVersion,0.5.0,1",
		"byOS,Windows,2",
		"byArch,x86_64,2",
		"byFeature,jpg,3",
		"byFeature,png,1",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("CSV 缺少 %q:\n%s", want, body)
		}
	}

	// 不存在的应用 → 404
	res = doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/analytics/export?app=no-such-app", token, nil)
	if res.Code != http.StatusNotFound {
		t.Fatalf("export missing app status=%d, want 404", res.Code)
	}
}

func TestCSVSafe(t *testing.T) {
	cases := []struct{ in, want string }{
		{"=SUM(1,1)", "'=SUM(1,1)"},
		{"+evil", "'+evil"},
		{"-2+3", "'-2+3"},
		{"@SUM(1)", "'@SUM(1)"},
		{"\tTAB", "'\tTAB"},
		{"\rCR", "'\rCR"},
		{"normal-key", "normal-key"},
		{"", ""},
	}
	for _, c := range cases {
		if got := csvSafe(c.in); got != c.want {
			t.Errorf("csvSafe(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestAdminAnalyticsExportSanitizesCells 覆盖：客户端可控字段（licenseStatus / version /
// os / arch / formats 键）以 =、+、-、@ 开头时，导出的 CSV 单元格必须被转义，
// 防止管理员在 Excel 中打开时执行公式。
func TestAdminAnalyticsExportSanitizesCells(t *testing.T) {
	st, router, token, _ := newAnalyticsFixture(t)
	ctx := context.Background()
	app, err := st.GetAppBySlug(ctx, "sujiya")
	if err != nil {
		t.Fatalf("GetAppBySlug: %v", err)
	}
	now := time.Now()
	ev := store.TrackingEvent{
		AppID: app.ID, EventType: "session", DeviceID: "dev-x",
		LicenseStatus: `=HYPERLINK("http://evil.example")`, Version: "+200",
		OS: "@SUM(1+1)", Arch: "-1",
		EventAt: now, ReceivedAt: now,
		Payload: []byte(`{"formats":{"=cmd":1}}`),
	}
	if err := st.RecordTrackingEvent(ctx, &ev); err != nil {
		t.Fatalf("RecordTrackingEvent: %v", err)
	}

	res := doAuthedJSON(t, router, http.MethodGet, "/api/v1/admin/analytics/export?app=sujiya", token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("export status=%d body=%s", res.Code, res.Body.String())
	}
	body := res.Body.String()
	for _, want := range []string{
		"'=HYPERLINK",
		"'+200",
		"'@SUM",
		"'-1",
		"'=cmd",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("导出 CSV 缺少转义内容 %q:\n%s", want, body)
		}
	}
}
