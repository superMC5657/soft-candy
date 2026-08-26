package api

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

// 设备绑定页未查询状态：GET /admin/apps/:slug/recent-activations 返回该应用最近激活记录，
// 按激活时间倒序，最多 limit 条，且需后台鉴权。
func TestAdminListRecentActivations(t *testing.T) {
	f := setupLicenseFixture(t, "TESTORDER000005", "CDEF-GHJK-MNPQ-RSTU", 3)
	token := enableAdminAuth(t, f.srv)

	const cdkCode = "CDEF-GHJK-MNPQ-RSTU"
	const buyerEmail = "buyer@example.com"

	// 依次激活三台设备，激活时间递增，倒序后应为 device3 → device2 → device1。
	for _, dev := range []string{"machine-00000001", "machine-00000002", "machine-00000003"} {
		res := doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
			"code": cdkCode, "deviceId": dev, "email": buyerEmail,
		})
		if res.Code != http.StatusOK {
			t.Fatalf("activate %s status=%d body=%s", dev, res.Code, res.Body.String())
		}
		time.Sleep(time.Millisecond) // 保证 activated_at 严格递增
	}

	// 未查询状态接口：倒序返回全部激活记录。
	res := doAuthedJSON(t, f.router, http.MethodGet, "/api/v1/admin/apps/sujiya/recent-activations?limit=100", token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("recent-activations status=%d body=%s", res.Code, res.Body.String())
	}
	var resp struct {
		Activations []struct {
			Code     string `json:"code"`
			DeviceID string `json:"deviceId"`
		} `json:"activations"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode recent-activations: %v", err)
	}
	if len(resp.Activations) != 3 {
		t.Fatalf("expected 3 activations, got %d", len(resp.Activations))
	}
	if resp.Activations[0].DeviceID != "machine-00000003" || resp.Activations[2].DeviceID != "machine-00000001" {
		t.Fatalf("unexpected order: %+v", resp.Activations)
	}
	if resp.Activations[0].Code != cdkCode {
		t.Fatalf("expected code %q, got %q", cdkCode, resp.Activations[0].Code)
	}

	// limit=2 只返回最近两条。
	res = doAuthedJSON(t, f.router, http.MethodGet, "/api/v1/admin/apps/sujiya/recent-activations?limit=2", token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("recent-activations limit status=%d body=%s", res.Code, res.Body.String())
	}
	if err := json.Unmarshal(res.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode recent-activations limit: %v", err)
	}
	if len(resp.Activations) != 2 {
		t.Fatalf("expected 2 activations with limit=2, got %d", len(resp.Activations))
	}

	// 未登录 → 401。
	res = doAuthedJSON(t, f.router, http.MethodGet, "/api/v1/admin/apps/sujiya/recent-activations", "", nil)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", res.Code)
	}
}
