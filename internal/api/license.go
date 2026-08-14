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

type activateLicenseReq struct {
	Code     string `json:"code"`
	DeviceID string `json:"deviceId"`
	Level    string `json:"level,omitempty"`
}

type verifyLicenseReq struct {
	DeviceID string `json:"deviceId"`
	License  string `json:"license"`
}

// activateLicense 提交激活码与机器码，校验归属、等级与可用次数后签发 Ed25519 JWT。
// POST /api/v1/apps/:slug/activate
func (s *Server) activateLicense(c *gin.Context) {
	var req activateLicenseReq
	if err := c.ShouldBindJSON(&req); err != nil {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", "请求体格式错误")
		return
	}

	code := strings.ToUpper(strings.TrimSpace(req.Code))
	if !cdkRe.MatchString(code) {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_CDK", "激活码格式不正确")
		return
	}
	deviceID := strings.TrimSpace(req.DeviceID)
	if len(deviceID) < 8 || len(deviceID) > 128 {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_DEVICE_ID", "机器码长度应为 8-128 位")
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

	token, expiresAt, err := s.signLicense(cdkRecord, level, deviceID)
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
	deviceID := strings.TrimSpace(req.DeviceID)
	if len(deviceID) < 8 || len(deviceID) > 128 {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_DEVICE_ID", "机器码长度应为 8-128 位")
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
	if _, err := license.Verify(level.PublicKey, req.License); err != nil {
		s.apiError(c, http.StatusUnauthorized, "INVALID_SIGNATURE", "授权令牌签名无效")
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
	if _, err := s.Store.GetActivation(ctx, cdkRecord.ID, deviceID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.apiError(c, http.StatusUnauthorized, "DEVICE_NOT_ACTIVATED", "该设备未绑定此激活码")
			return
		}
		s.serverError(c, err)
		return
	}

	// 在线续验成功后签发新令牌，顺带延长离线宽限期。
	token, expiresAt, err := s.signLicense(cdkRecord, level, deviceID)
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

func (s *Server) signLicense(cdkRecord *store.CDK, level *store.LicenseLevel, deviceID string) (string, time.Time, error) {
	now := time.Now()
	expiresAt := now.Add(license.TokenTTL)
	claims := license.Claims{
		Issuer:     license.Issuer,
		Audience:   cdkRecord.AppSlug,
		Subject:    cdkRecord.Code,
		Code:       cdkRecord.Code,
		AppSlug:    cdkRecord.AppSlug,
		Level:      level.Name,
		LevelLabel: level.Label,
		DeviceID:   deviceID,
		Features:   append([]string(nil), level.Features...),
		IssuedAt:   now.Unix(),
		ExpiresAt:  expiresAt.Unix(),
	}
	token, err := license.Sign(level.PrivateKey, claims)
	return token, expiresAt, err
}
