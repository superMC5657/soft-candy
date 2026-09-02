package api

import (
	"errors"
	"io"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"soft-candy/internal/license"
	"soft-candy/internal/store"
)

var licenseLevelNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

type adminLicenseLevelReq struct {
	Name         string   `json:"name"`
	Label        string   `json:"label"`
	Description  string   `json:"description"`
	PublicKey    string   `json:"publicKey"`
	PrivateKey   string   `json:"privateKey"`
	Features     []string `json:"features"`
	TokenTTLDays *int     `json:"tokenTtlDays"` // nil 表示不修改，沿用数据库现有值
	Enabled      *bool    `json:"enabled"`
}

func (r *adminLicenseLevelReq) validate() (string, string) {
	if !licenseLevelNameRe.MatchString(r.Name) {
		return "INVALID_LEVEL_NAME", "等级标识仅支持小写字母、数字、连字符（1-32 位）"
	}
	if strings.TrimSpace(r.Label) == "" {
		r.Label = r.Name
	}
	if len([]rune(r.Label)) > 80 {
		return "INVALID_LEVEL_LABEL", "等级名称不能超过 80 个字符"
	}
	if len([]rune(r.Description)) > 500 {
		return "INVALID_LEVEL_DESCRIPTION", "等级说明不能超过 500 个字符"
	}
	if r.TokenTTLDays != nil && (*r.TokenTTLDays < 1 || *r.TokenTTLDays > 3650) {
		return "INVALID_TOKEN_TTL", "令牌有效期需在 1~3650 天之间"
	}
	return "", ""
}

func (r *adminLicenseLevelReq) validateKeyPair() (string, string) {
	if strings.TrimSpace(r.PublicKey) == "" || strings.TrimSpace(r.PrivateKey) == "" {
		return "INVALID_KEYPAIR", "公钥和私钥都需要填写"
	}
	if err := license.ValidateKeyPair(r.PublicKey, r.PrivateKey); err != nil {
		return "INVALID_KEYPAIR", err.Error()
	}
	return "", ""
}

func (r *adminLicenseLevelReq) toStoreLevel(appSlug string, enabled bool) *store.LicenseLevel {
	features := r.Features
	if features == nil {
		features = []string{}
	}
	tokenTTLDays := 30 // 默认 30 天，与 schema.sql 的 token_ttl_days DEFAULT 30 一致
	if r.TokenTTLDays != nil {
		tokenTTLDays = *r.TokenTTLDays
	}
	return &store.LicenseLevel{
		AppSlug:      appSlug,
		Name:         r.Name,
		Label:        r.Label,
		Description:  r.Description,
		PublicKey:    strings.TrimSpace(r.PublicKey),
		PrivateKey:   strings.TrimSpace(r.PrivateKey),
		Features:     features,
		TokenTTLDays: tokenTTLDays,
		Enabled:      enabled,
	}
}

func (s *Server) adminListLicenseLevels(c *gin.Context) {
	levels, err := s.Store.ListLicenseLevels(c.Request.Context(), c.Param("slug"))
	if err != nil {
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, levels)
}

func (s *Server) adminCreateLicenseLevel(c *gin.Context) {
	var req adminLicenseLevelReq
	if err := c.ShouldBindJSON(&req); err != nil {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", "请求体格式错误")
		return
	}
	if code, msg := req.validate(); code != "" {
		s.apiError(c, http.StatusUnprocessableEntity, code, msg)
		return
	}
	if code, msg := req.validateKeyPair(); code != "" {
		s.apiError(c, http.StatusUnprocessableEntity, code, msg)
		return
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	level := req.toStoreLevel(c.Param("slug"), enabled)
	if err := s.Store.CreateLicenseLevel(c.Request.Context(), level); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.apiError(c, http.StatusNotFound, "APP_NOT_FOUND", "产品不存在")
			return
		}
		if errors.Is(err, store.ErrDuplicate) {
			s.apiError(c, http.StatusConflict, "DUPLICATE_LEVEL", "该授权等级已存在")
			return
		}
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusCreated, level)
}

func (s *Server) adminGenerateLicenseLevel(c *gin.Context) {
	var req adminLicenseLevelReq
	if err := c.ShouldBindJSON(&req); err != nil {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", "请求体格式错误")
		return
	}
	if code, msg := req.validate(); code != "" {
		s.apiError(c, http.StatusUnprocessableEntity, code, msg)
		return
	}

	publicKey, privateKey, err := license.GenerateKeyPair()
	if err != nil {
		s.serverError(c, err)
		return
	}
	req.PublicKey = publicKey
	req.PrivateKey = privateKey

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	level := req.toStoreLevel(c.Param("slug"), enabled)
	if err := s.Store.CreateLicenseLevel(c.Request.Context(), level); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.apiError(c, http.StatusNotFound, "APP_NOT_FOUND", "产品不存在")
			return
		}
		if errors.Is(err, store.ErrDuplicate) {
			s.apiError(c, http.StatusConflict, "DUPLICATE_LEVEL", "该授权等级已存在")
			return
		}
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusCreated, level)
}

func (s *Server) adminUpdateLicenseLevel(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_LEVEL_ID", "等级 ID 不正确")
		return
	}
	var req adminLicenseLevelReq
	if err := c.ShouldBindJSON(&req); err != nil {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", "请求体格式错误")
		return
	}
	if code, msg := req.validate(); code != "" {
		s.apiError(c, http.StatusUnprocessableEntity, code, msg)
		return
	}

	ctx := c.Request.Context()
	existing, err := s.Store.GetLicenseLevelByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		s.apiError(c, http.StatusNotFound, "LEVEL_NOT_FOUND", "授权等级不存在")
		return
	}
	if err != nil {
		s.serverError(c, err)
		return
	}
	if strings.TrimSpace(req.PublicKey) == "" && strings.TrimSpace(req.PrivateKey) == "" {
		req.PublicKey = existing.PublicKey
		req.PrivateKey = existing.PrivateKey
	} else if code, msg := req.validateKeyPair(); code != "" {
		s.apiError(c, http.StatusUnprocessableEntity, code, msg)
		return
	}

	enabled := existing.Enabled
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	if req.TokenTTLDays == nil {
		req.TokenTTLDays = &existing.TokenTTLDays // PUT 未携带时保留现有有效期
	}
	level := req.toStoreLevel(existing.AppSlug, enabled)
	level.ID = id
	if err := s.Store.UpdateLicenseLevel(ctx, level); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.apiError(c, http.StatusNotFound, "LEVEL_NOT_FOUND", "授权等级不存在")
			return
		}
		if errors.Is(err, store.ErrDuplicate) {
			s.apiError(c, http.StatusConflict, "DUPLICATE_LEVEL", "该授权等级已存在")
			return
		}
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, level)
}

func (s *Server) adminDeleteLicenseLevel(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_LEVEL_ID", "等级 ID 不正确")
		return
	}
	if err := s.Store.DeleteLicenseLevel(c.Request.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.apiError(c, http.StatusNotFound, "LEVEL_NOT_FOUND", "授权等级不存在")
			return
		}
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

// adminGenerateKeypair 生成一对 Ed25519 密钥（PEM），仅返回不落库；
// 管理端表单「生成」按钮用，入库仍走等级创建/更新接口。
func (s *Server) adminGenerateKeypair(c *gin.Context) {
	publicKey, privateKey, err := license.GenerateKeyPair()
	if err != nil {
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"publicKey": publicKey, "privateKey": privateKey})
}

func (s *Server) adminValidateKeyPair(c *gin.Context) {
	var req struct {
		PublicKey  string `json:"publicKey"`
		PrivateKey string `json:"privateKey"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", "请求体格式错误")
		return
	}
	if err := license.ValidateKeyPair(req.PublicKey, req.PrivateKey); err != nil {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_KEYPAIR", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"valid": true})
}

func (s *Server) adminListActivations(c *gin.Context) {
	code := strings.ToUpper(strings.TrimSpace(c.Query("code")))
	if code == "" {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_CDK", "请填写激活码")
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
	activations, err := s.Store.ListActivationsByCDK(ctx, cdkRecord.ID)
	if err != nil {
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"cdk": gin.H{
			"code":         cdkRecord.Code,
			"licenseLevel": cdkRecord.LicenseLevel,
			"maxUses":      cdkRecord.MaxUses,
			"revoked":      cdkRecord.Revoked,
			"revokedAt":    cdkRecord.RevokedAt,
			"revokeReason": cdkRecord.RevokeReason, // refund=退款拉黑 / replace=补发换码
			"orderStatus":  cdkRecord.OrderStatus,
			"email":        cdkRecord.Email, // 购买邮箱，便于客服核对
			"used":         len(activations),
		},
		"activations": activations,
	})
}

// adminListRecentActivations 返回某应用最近的激活记录（设备绑定页未查询状态展示）。
// GET /api/v1/admin/apps/:slug/recent-activations?limit=100
func (s *Server) adminListRecentActivations(c *gin.Context) {
	limit := 100
	if v, err := strconv.Atoi(c.DefaultQuery("limit", "100")); err == nil && v > 0 && v <= 100 {
		limit = v
	}
	activations, err := s.Store.ListRecentActivations(c.Request.Context(), c.Param("slug"), limit)
	if err != nil {
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"activations": activations})
}

func (s *Server) adminUnbindActivation(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_ACTIVATION_ID", "绑定 ID 不正确")
		return
	}
	if err := s.Store.UnbindActivation(c.Request.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.apiError(c, http.StatusNotFound, "ACTIVATION_NOT_FOUND", "设备绑定不存在")
			return
		}
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"unbound": true})
}

// ---- 激活码可用设备数运营操作（显式发起，均 log 记审计前后值） ----

type adminCDKLimitReq struct {
	MaxDevices int `json:"maxDevices"`
}

// adminUpdateCDKMaxDevices 调整单张激活码的可用设备数。
// PUT /api/v1/admin/apps/:slug/cdks/:code/max-devices
func (s *Server) adminUpdateCDKMaxDevices(c *gin.Context) {
	slug := c.Param("slug")
	var req adminCDKLimitReq
	if err := c.ShouldBindJSON(&req); err != nil {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", "请求体格式错误")
		return
	}
	if req.MaxDevices <= 0 || req.MaxDevices > 100 {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_MAX_DEVICES", "单个激活码可用设备数应为 1-100")
		return
	}

	ctx := c.Request.Context()
	cdkRecord, err := s.Store.GetCDKByCode(ctx, c.Param("code"))
	if errors.Is(err, store.ErrNotFound) {
		s.apiError(c, http.StatusNotFound, "CDK_NOT_FOUND", "激活码不存在")
		return
	}
	if err != nil {
		s.serverError(c, err)
		return
	}
	if cdkRecord.AppSlug != slug {
		s.apiError(c, http.StatusUnprocessableEntity, "APP_MISMATCH", "该激活码不属于此应用")
		return
	}
	if err := s.Store.UpdateCDKMaxDevices(ctx, cdkRecord.ID, req.MaxDevices); err != nil {
		if errors.Is(err, store.ErrRevoked) {
			s.apiError(c, http.StatusUnprocessableEntity, "CDK_UNAVAILABLE", "该激活码已作废，无法调整")
			return
		}
		s.serverError(c, err)
		return
	}
	log.Printf("[admin] 调整激活码可用设备数（审计）: code=%s app=%s %d→%d",
		cdkRecord.Code, slug, cdkRecord.MaxUses, req.MaxDevices)
	c.JSON(http.StatusOK, gin.H{"code": cdkRecord.Code, "maxDevices": req.MaxDevices, "oldMaxDevices": cdkRecord.MaxUses})
}

// adminSyncCDKMaxDevices 将产品下全部未作废激活码的可用设备数显式同步为指定值；
// body 缺省时用产品当前 activation_limit。已购权益不被自动联动，仅管理员主动触发。
// POST /api/v1/admin/apps/:slug/cdks/sync-max-devices
func (s *Server) adminSyncCDKMaxDevices(c *gin.Context) {
	slug := c.Param("slug")
	var req adminCDKLimitReq
	// 只有空 body 视为未传 maxDevices；JSON 解析失败或字段类型错误必须拒绝。
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", "请求体格式错误")
		return
	}

	ctx := c.Request.Context()
	app, err := s.Store.GetAppBySlug(ctx, slug)
	if errors.Is(err, store.ErrNotFound) {
		s.apiError(c, http.StatusNotFound, "APP_NOT_FOUND", "产品不存在")
		return
	}
	if err != nil {
		s.serverError(c, err)
		return
	}

	maxDevices := req.MaxDevices
	if maxDevices == 0 {
		maxDevices = app.ActivationLimit
	}
	if maxDevices <= 0 || maxDevices > 100 {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_MAX_DEVICES", "单个激活码可用设备数应为 1-100")
		return
	}

	updated, err := s.Store.SyncCDKMaxDevicesByApp(ctx, app.ID, maxDevices)
	if err != nil {
		s.serverError(c, err)
		return
	}
	log.Printf("[admin] 批量同步激活码可用设备数（审计）: app=%s →%d updated=%d", slug, maxDevices, updated)
	c.JSON(http.StatusOK, gin.H{"slug": slug, "maxDevices": maxDevices, "updated": updated})
}
