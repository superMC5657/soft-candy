package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
)

// 退款后激活码进入黑名单：revoked=true + 原因 refund + 时间戳；
// 作废同时解绑全部设备（退款串联）；激活/续验/注销激活均被拒。
func TestRefundBlacklistsCDK(t *testing.T) {
	f := setupLicenseFixture(t, "TESTORDER000003", "MVNP-QRST-UVWX-YZAB", 2)
	token := enableAdminAuth(t, f.srv)

	const buyerEmail = "buyer@example.com"
	const cdkCode = "MVNP-QRST-UVWX-YZAB"
	const deviceID = "machine-00000001"

	// 1. 正常激活成功。
	res := doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
		"code":     cdkCode,
		"deviceId": deviceID,
		"email":    buyerEmail,
	})
	if res.Code != http.StatusOK {
		t.Fatalf("activate status=%d body=%s", res.Code, res.Body.String())
	}
	var activated struct {
		License string `json:"license"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &activated); err != nil {
		t.Fatalf("decode activate: %v", err)
	}

	// 2. 管理后台退款 → 激活码拉黑（原因 refund）。
	res = doAuthedJSON(t, f.router, http.MethodPost, "/api/v1/admin/orders/TESTORDER000003/refund", token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("refund status=%d body=%s", res.Code, res.Body.String())
	}
	cdkRec, err := f.st.GetCDKByCode(t.Context(), cdkCode)
	if err != nil {
		t.Fatalf("GetCDKByCode: %v", err)
	}
	if !cdkRec.Revoked || cdkRec.RevokeReason != "refund" || cdkRec.RevokedAt == nil {
		t.Fatalf("expected blacklisted(refund) but got revoked=%v reason=%q at=%v",
			cdkRec.Revoked, cdkRec.RevokeReason, cdkRec.RevokedAt)
	}

	// 3. 退款串联解绑：订单下设备绑定全部清空，后台不再显示绑定设备。
	acts, err := f.st.ListActivationsByCDK(t.Context(), cdkRec.ID)
	if err != nil {
		t.Fatalf("ListActivationsByCDK: %v", err)
	}
	if len(acts) != 0 {
		t.Fatalf("expected no activations after refund, got %d", len(acts))
	}

	// 4. 拉黑后激活被拒。
	res = doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
		"code":     cdkCode,
		"deviceId": "machine-00000002",
		"email":    buyerEmail,
	})
	if res.Code != http.StatusUnprocessableEntity || !bytes.Contains(res.Body.Bytes(), []byte("CDK_UNAVAILABLE")) {
		t.Fatalf("activate after refund status=%d body=%s", res.Code, res.Body.String())
	}

	// 5. 拉黑后在线续验被拒。
	res = doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/verify", map[string]any{
		"deviceId": deviceID,
		"license":  activated.License,
		"email":    buyerEmail,
	})
	if res.Code != http.StatusUnauthorized || !bytes.Contains(res.Body.Bytes(), []byte("CDK_REVOKED")) {
		t.Fatalf("verify after refund status=%d body=%s", res.Code, res.Body.String())
	}

	// 6. 拉黑后注销激活被拒（黑名单不可解除）。
	res = doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/deactivate", map[string]any{
		"code":     cdkCode,
		"deviceId": deviceID,
		"email":    buyerEmail,
	})
	if res.Code != http.StatusUnprocessableEntity || !bytes.Contains(res.Body.Bytes(), []byte("CDK_UNAVAILABLE")) {
		t.Fatalf("deactivate after refund status=%d body=%s", res.Code, res.Body.String())
	}

	// 7. 管理后台 activations 查询带出黑名单信息。
	res = doAuthedJSON(t, f.router, http.MethodGet, "/api/v1/admin/apps/sujiya/activations?code="+cdkCode, token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("list activations status=%d body=%s", res.Code, res.Body.String())
	}
	var actResp struct {
		Cdk struct {
			Revoked      bool   `json:"revoked"`
			RevokeReason string `json:"revokeReason"`
			RevokedAt    string `json:"revokedAt"`
		} `json:"cdk"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &actResp); err != nil {
		t.Fatalf("decode activations: %v", err)
	}
	if !actResp.Cdk.Revoked || actResp.Cdk.RevokeReason != "refund" || actResp.Cdk.RevokedAt == "" {
		t.Fatalf("unexpected activations cdk info: %+v", actResp.Cdk)
	}
}

// 补发卡密时原码作废，原因标记为 replace（与退款拉黑语义区分），
// 且旧码下设备绑定一并清退，新码可正常激活。
func TestReissueCDKMarksOldAsReplace(t *testing.T) {
	f := setupLicenseFixture(t, "TESTORDER000004", "BCDE-FGHJ-KMNP-QRST", 2)
	token := enableAdminAuth(t, f.srv)

	const oldCode = "BCDE-FGHJ-KMNP-QRST"
	const deviceID = "machine-00000001"

	// 旧码先激活一台设备。
	res := doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
		"code":     oldCode,
		"deviceId": deviceID,
		"email":    f.order.Email,
	})
	if res.Code != http.StatusOK {
		t.Fatalf("pre-activate status=%d body=%s", res.Code, res.Body.String())
	}

	res = doAuthedJSON(t, f.router, http.MethodPost, "/api/v1/admin/orders/TESTORDER000004/reissue-cdk", token, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("reissue status=%d body=%s", res.Code, res.Body.String())
	}
	var reissued struct {
		Cdk string `json:"cdk"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &reissued); err != nil {
		t.Fatalf("decode reissue: %v", err)
	}
	if reissued.Cdk == "" || reissued.Cdk == oldCode {
		t.Fatalf("expected a new code, got %q", reissued.Cdk)
	}

	old, err := f.st.GetCDKByCode(t.Context(), oldCode)
	if err != nil {
		t.Fatalf("GetCDKByCode(old): %v", err)
	}
	if !old.Revoked || old.RevokeReason != "replace" || old.RevokedAt == nil {
		t.Fatalf("expected old code marked replace, got revoked=%v reason=%q at=%v",
			old.Revoked, old.RevokeReason, old.RevokedAt)
	}
	// 作废即解绑：旧码绑定清空。
	if acts, err := f.st.ListActivationsByCDK(t.Context(), old.ID); err != nil || len(acts) != 0 {
		t.Fatalf("expected no activations on replaced code, got %d (err=%v)", len(acts), err)
	}
	neu, err := f.st.GetCDKByCode(t.Context(), reissued.Cdk)
	if err != nil {
		t.Fatalf("GetCDKByCode(new): %v", err)
	}
	if neu.Revoked {
		t.Fatalf("new code must not be revoked: %+v", neu)
	}

	// 新码可正常激活。
	res = doJSON(t, f.router, http.MethodPost, "/api/v1/apps/sujiya/activate", map[string]any{
		"code":     reissued.Cdk,
		"deviceId": deviceID,
		"email":    f.order.Email,
	})
	if res.Code != http.StatusOK {
		t.Fatalf("activate new code status=%d body=%s", res.Code, res.Body.String())
	}
}
