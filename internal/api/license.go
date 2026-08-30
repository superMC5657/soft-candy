package api

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"soft-candy/internal/license"
	"soft-candy/internal/store"
)

var cdkRe = regexp.MustCompile(`^[A-HJKMNP-Z2-9]{4}-[A-HJKMNP-Z2-9]{4}-[A-HJKMNP-Z2-9]{4}-[A-HJKMNP-Z2-9]{4}$`)

// licenseIdentity 双凭证 + 机器码，activate / deactivate 请求共有字段。
type licenseIdentity struct {
	Code     string `json:"code"`
	DeviceID string `json:"deviceId"`
	Email    string `json:"email"`
}

type activateLicenseReq struct {
	licenseIdentity
	Level string `json:"level,omitempty"`
}

type verifyLicenseReq struct {
	DeviceID string `json:"deviceId"`
	License  string `json:"license"`
	Email    string `json:"email"`
}

type deactivateLicenseReq struct {
	licenseIdentity
}

// requireCDKCode 规范化激活码并校验格式；失败时已写出 422 响应，调用方直接 return。
func (s *Server) requireCDKCode(c *gin.Context, raw string) (string, bool) {
	code := strings.ToUpper(strings.TrimSpace(raw))
	if !cdkRe.MatchString(code) {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_CDK", "激活码格式不正确")
		return "", false
	}
	return code, true
}

// requireDeviceID 规范化机器码并校验长度；失败时已写出 422 响应，调用方直接 return。
func (s *Server) requireDeviceID(c *gin.Context, raw string) (string, bool) {
	deviceID := strings.TrimSpace(raw)
	if len(deviceID) < 8 || len(deviceID) > 128 {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_DEVICE_ID", "机器码长度应为 8-128 位")
		return "", false
	}
	return deviceID, true
}

// requireEmail 规范化邮箱（小写 + 去空格）并校验格式；失败时已写出 422 响应，调用方直接 return。
func (s *Server) requireEmail(c *gin.Context, raw string) (string, bool) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if !emailRe.MatchString(email) {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_EMAIL", "邮箱格式不正确")
		return "", false
	}
	return email, true
}

// cdkOwnedBy 双凭证校验：请求邮箱（已规范化小写）须与订单购买邮箱大小写不敏感一致。
func cdkOwnedBy(cdkRecord *store.CDK, email string) bool {
	return strings.EqualFold(strings.TrimSpace(cdkRecord.Email), email)
}

// activateLicense 提交激活码与机器码，校验归属、等级与可用次数后签发 Ed25519 JWT。
// POST /api/v1/apps/:slug/activate
func (s *Server) activateLicense(c *gin.Context) {
	var req activateLicenseReq
	if err := c.ShouldBindJSON(&req); err != nil {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", "请求体格式错误")
		return
	}

	code, ok := s.requireCDKCode(c, req.Code)
	if !ok {
		return
	}
	deviceID, ok := s.requireDeviceID(c, req.DeviceID)
	if !ok {
		return
	}
	email, ok := s.requireEmail(c, req.Email)
	if !ok {
		return
	}

	ctx := c.Request.Context()
	cdkRecord, err := s.Store.GetCDKByCode(ctx, code)
	if errors.Is(err, store.ErrNotFound) {
		s.apiError(c, http.StatusNotFound, "CDK_NOT_FOUND", "激活码不存在")
		return
	}
	if err != nil {
		s.serverError(c, err)
		return
	}
	if cdkRecord.AppSlug != c.Param("slug") {
		s.apiError(c, http.StatusUnprocessableEntity, "APP_MISMATCH", "该激活码不属于此应用")
		return
	}
	if cdkRecord.Revoked || cdkRecord.OrderStatus != "paid" {
		s.apiError(c, http.StatusUnprocessableEntity, "CDK_UNAVAILABLE", "该激活码已失效，请联系支持")
		return
	}

	levelName := strings.TrimSpace(req.Level)
	if levelName == "" {
		levelName = cdkRecord.LicenseLevel
	}
	if levelName != cdkRecord.LicenseLevel {
		s.apiError(c, http.StatusUnprocessableEntity, "LEVEL_MISMATCH", "该激活码不支持此授权等级")
		return
	}
	level, err := s.Store.GetLicenseLevel(ctx, cdkRecord.AppSlug, levelName)
	if errors.Is(err, store.ErrNotFound) {
		s.apiError(c, http.StatusNotFound, "LEVEL_NOT_FOUND", "该应用尚未配置此授权等级")
		return
	}
	if err != nil {
		s.serverError(c, err)
		return
	}
	if !level.Enabled {
		s.apiError(c, http.StatusForbidden, "LEVEL_DISABLED", "该授权等级已停用")
		return
	}

	// 双凭证鉴权：激活码必须与订单购买邮箱匹配（所有激活一律强制）。
	if !cdkOwnedBy(cdkRecord, email) {
		s.apiError(c, http.StatusForbidden, "EMAIL_MISMATCH", "激活码与邮箱不匹配")
		return
	}

	_, err = s.Store.BindDevice(ctx, cdkRecord.ID, deviceID)
	if errors.Is(err, store.ErrLimitExceeded) {
		s.apiError(c, http.StatusForbidden, "LIMIT_EXCEEDED", "该激活码已达到可用次数上限")
		return
	}
	if errors.Is(err, store.ErrRevoked) {
		s.apiError(c, http.StatusUnprocessableEntity, "CDK_UNAVAILABLE", "该激活码已失效，请联系支持")
		return
	}
	if err != nil {
		s.serverError(c, err)
		return
	}

	token, expiresAt, err := s.signLicense(cdkRecord, level, deviceID, email)
	if err != nil {
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"license":    token,
		"expiresAt":  expiresAt,
		"appSlug":    cdkRecord.AppSlug,
		"level":      level.Name,
		"levelLabel": level.Label,
		"deviceId":   deviceID,
	})
}

// verifyLicense 校验客户端回传的 JWT，并确认该设备仍绑定在有效激活码上。
// POST /api/v1/apps/:slug/verify
func (s *Server) verifyLicense(c *gin.Context) {
	var req verifyLicenseReq
	if err := c.ShouldBindJSON(&req); err != nil {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", "请求体格式错误")
		return
	}
	deviceID, ok := s.requireDeviceID(c, req.DeviceID)
	if !ok {
		return
	}
	email, ok := s.requireEmail(c, req.Email)
	if !ok {
		return
	}

	claims, err := license.Parse(req.License)
	if err != nil {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_LICENSE", "授权令牌格式不正确")
		return
	}
	if claims.AppSlug != c.Param("slug") || claims.DeviceID != deviceID {
		s.apiError(c, http.StatusUnprocessableEntity, "LICENSE_MISMATCH", "授权令牌与当前设备或应用不匹配")
		return
	}

	ctx := c.Request.Context()
	level, err := s.Store.GetLicenseLevel(ctx, claims.AppSlug, claims.Level)
	if errors.Is(err, store.ErrNotFound) {
		s.apiError(c, http.StatusNotFound, "LEVEL_NOT_FOUND", "该应用尚未配置此授权等级")
		return
	}
	if err != nil {
		s.serverError(c, err)
		return
	}
	// 先验签再消费 claims 内容做判定，避免凭 403/401 差异探测伪造令牌的 claim。
	if _, err := license.Verify(level.PublicKey, req.License); err != nil {
		s.apiError(c, http.StatusUnauthorized, "INVALID_SIGNATURE", "授权令牌签名无效")
		return
	}
	// 双凭证鉴权：令牌内邮箱必须与请求邮箱一致；旧令牌（无邮箱）一律拒绝。
	if claims.Email == "" || !strings.EqualFold(claims.Email, email) {
		s.apiError(c, http.StatusForbidden, "EMAIL_MISMATCH", "授权令牌未绑定邮箱或与邮箱不匹配，请重新激活")
		return
	}

	cdkRecord, err := s.Store.GetCDKByCode(ctx, claims.Code)
	if errors.Is(err, store.ErrNotFound) {
		s.apiError(c, http.StatusUnauthorized, "CDK_REVOKED", "该激活码已失效，请联系支持")
		return
	}
	if err != nil {
		s.serverError(c, err)
		return
	}
	if cdkRecord.Revoked || cdkRecord.OrderStatus != "paid" {
		s.apiError(c, http.StatusUnauthorized, "CDK_REVOKED", "该激活码已失效，请联系支持")
		return
	}
	// 校验设备绑定并刷新最近在线时间；未绑定视为未激活。
	if err := s.Store.TouchActivation(ctx, cdkRecord.ID, deviceID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.apiError(c, http.StatusUnauthorized, "DEVICE_NOT_ACTIVATED", "该设备未绑定此激活码")
			return
		}
		s.serverError(c, err)
		return
	}

	// 在线续验成功后签发新令牌，顺带延长离线宽限期。
	token, expiresAt, err := s.signLicense(cdkRecord, level, deviceID, email)
	if err != nil {
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"valid":     true,
		"license":   token,
		"expiresAt": expiresAt,
	})
}

// deactivateLicense 客户端主动注销激活：双凭证校验（激活码 + 购买邮箱）后解绑设备，释放一个可用次数。
// 幂等：该设备已解绑时同样返回成功，便于客户端网络重试。
// POST /api/v1/apps/:slug/deactivate
func (s *Server) deactivateLicense(c *gin.Context) {
	var req deactivateLicenseReq
	if err := c.ShouldBindJSON(&req); err != nil {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", "请求体格式错误")
		return
	}
	code, ok := s.requireCDKCode(c, req.Code)
	if !ok {
		return
	}
	deviceID, ok := s.requireDeviceID(c, req.DeviceID)
	if !ok {
		return
	}
	email, ok := s.requireEmail(c, req.Email)
	if !ok {
		return
	}

	ctx := c.Request.Context()
	cdkRecord, err := s.Store.GetCDKByCode(ctx, code)
	if errors.Is(err, store.ErrNotFound) {
		s.apiError(c, http.StatusNotFound, "CDK_NOT_FOUND", "激活码不存在")
		return
	}
	if err != nil {
		s.serverError(c, err)
		return
	}
	if cdkRecord.AppSlug != c.Param("slug") {
		s.apiError(c, http.StatusUnprocessableEntity, "APP_MISMATCH", "该激活码不属于此应用")
		return
	}
	// 黑名单不可解除：已拉黑 / 非已支付订单的激活码拒绝解绑。
	if cdkRecord.Revoked || cdkRecord.OrderStatus != "paid" {
		s.apiError(c, http.StatusUnprocessableEntity, "CDK_UNAVAILABLE", "该激活码已失效，请联系支持")
		return
	}
	// 双凭证鉴权：与激活对称，解绑必须由购买邮箱持有人发起。
	if !cdkOwnedBy(cdkRecord, email) {
		s.apiError(c, http.StatusForbidden, "EMAIL_MISMATCH", "激活码与邮箱不匹配")
		return
	}

	err = s.Store.UnbindDevice(ctx, cdkRecord.ID, deviceID)
	if errors.Is(err, store.ErrNotFound) {
		// 幂等：设备未绑定视为已解绑，避免客户端重试报错。
		c.JSON(http.StatusOK, gin.H{"unbound": true})
		return
	}
	if err != nil {
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"unbound": true})
}

func (s *Server) signLicense(cdkRecord *store.CDK, level *store.LicenseLevel, deviceID, email string) (string, time.Time, error) {
	now := time.Now()
	// 有效期由授权等级配置；脏数据（0/负值）兜底回全局默认。
	ttl := time.Duration(level.TokenTTLDays) * 24 * time.Hour
	if ttl <= 0 {
		ttl = license.TokenTTL
	}
	expiresAt := now.Add(ttl)
	claims := license.Claims{
		Issuer:     license.Issuer,
		Audience:   cdkRecord.AppSlug,
		Subject:    cdkRecord.Code,
		Code:       cdkRecord.Code,
		AppSlug:    cdkRecord.AppSlug,
		Level:      level.Name,
		LevelLabel: level.Label,
		DeviceID:   deviceID,
		Email:      email,
		Features:   append([]string(nil), level.Features...),
		IssuedAt:   now.Unix(),
		ExpiresAt:  expiresAt.Unix(),
	}
	token, err := license.Sign(level.PrivateKey, claims)
	return token, expiresAt, err
}
