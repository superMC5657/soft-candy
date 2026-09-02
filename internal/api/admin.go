package api

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"soft-candy/internal/cdk"
	"soft-candy/internal/pay"
	"soft-candy/internal/store"
)

// 管理后台 API（共识第 6 节：上架、发卡、订单、退款、版本发布）。
// 认证：单管理员 + 密码 + 可选 TOTP 登录，换 JWT 短令牌，后续请求 Bearer 携带。

// RegisterAdmin 挂载 /api/v1/admin 路由。login 公开，其余经 authMiddleware。
func (s *Server) RegisterAdmin(r *gin.Engine) {
	admin := r.Group("/api/v1/admin")
	{
		admin.GET("/auth-config", s.adminAuthConfig)
		admin.POST("/login", s.adminLogin)

		authed := admin.Group("", s.adminAuth)
		{
			authed.POST("/media", s.adminUploadMedia)
			authed.POST("/binaries", s.adminUploadBinary)
			authed.GET("/apps", s.adminListApps)
			authed.POST("/apps", s.adminCreateApp)
			authed.PUT("/apps/:slug", s.adminUpdateApp)
			authed.DELETE("/apps/:slug", s.adminDeleteApp)
			// 生成/重置产品的埋点上报鉴权 token（生成后客户端须带 Bearer 上报，见 tracking-design.md）
			authed.POST("/apps/:slug/analytics-token", s.adminGenerateAnalyticsToken)

			authed.GET("/orders", s.adminListOrders)
			authed.POST("/orders/:orderNo/reissue-cdk", s.adminReissueCDK)
			authed.POST("/orders/:orderNo/refund", s.adminRefund)
			authed.DELETE("/orders/:orderNo", s.adminDeleteOrder)

			authed.GET("/apps/:slug/versions", s.adminListVersions)
			authed.POST("/apps/:slug/versions", s.adminPublishVersion)
			authed.DELETE("/apps/:slug/versions/:platform/:channel/:version", s.adminDeleteVersion)

			authed.GET("/apps/:slug/license-levels", s.adminListLicenseLevels)
			authed.POST("/apps/:slug/license-levels", s.adminCreateLicenseLevel)
			authed.POST("/apps/:slug/license-levels/generate", s.adminGenerateLicenseLevel)
			authed.PUT("/license-levels/:id", s.adminUpdateLicenseLevel)
			authed.DELETE("/license-levels/:id", s.adminDeleteLicenseLevel)
			authed.POST("/license-keypairs/generate", s.adminGenerateKeypair)
			authed.POST("/license-keypairs/validate", s.adminValidateKeyPair)
			authed.GET("/apps/:slug/activations", s.adminListActivations)
			authed.GET("/apps/:slug/recent-activations", s.adminListRecentActivations)
			authed.POST("/apps/:slug/activations/:id/unbind", s.adminUnbindActivation)
			// 激活码可用设备数运营操作（显式发起，不改自动联动语义）：
			// 单卡调整 + 产品下批量同步；均 log 记审计（操作前后值）
			authed.PUT("/apps/:slug/cdks/:code/max-devices", s.adminUpdateCDKMaxDevices)
			authed.POST("/apps/:slug/cdks/sync-max-devices", s.adminSyncCDKMaxDevices)

			// 埋点看板（设计见 docs/tracking-design.md）
			authed.GET("/analytics/summary", s.adminAnalyticsSummary)
			authed.GET("/analytics/retention", s.adminAnalyticsRetention)
			authed.GET("/analytics/export", s.adminAnalyticsExport)

			// 邮件持久化队列管理（mail_outbox 管理端查看/重试）
			authed.GET("/mail/outbox", s.adminListMailOutbox)
			authed.POST("/mail/outbox/:id/retry", s.adminRetryMail)

			// 埋点失败重试队列管理（analytics_outbox 管理端查看/重试）
			authed.GET("/analytics/outbox", s.adminListAnalyticsOutbox)
			authed.POST("/analytics/outbox/:id/retry", s.adminRetryAnalyticsEvent)
		}
	}
}

func (s *Server) adminAuthConfig(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"totpEnabled": s.Auth != nil && s.Auth.TOTPEnabled()})
}

func (s *Server) adminAuth(c *gin.Context) {
	if s.Auth == nil {
		s.apiError(c, http.StatusServiceUnavailable, "ADMIN_DISABLED", "管理后台未启用")
		c.Abort()
		return
	}
	token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	if !ok || token == "" || !s.Auth.VerifyToken(token) {
		s.apiError(c, http.StatusUnauthorized, "UNAUTHORIZED", "未登录或会话已过期，请重新登录")
		c.Abort()
	}
}

type adminLoginReq struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

func (s *Server) adminLogin(c *gin.Context) {
	if s.Auth == nil {
		s.apiError(c, http.StatusServiceUnavailable, "ADMIN_DISABLED", "管理后台未启用")
		return
	}
	var req adminLoginReq
	if err := c.ShouldBindJSON(&req); err != nil {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", "请求体格式错误")
		return
	}
	token, ok := s.Auth.Login(req.Password, req.Code)
	if !ok {
		message := "密码不正确"
		if s.Auth.TOTPEnabled() {
			message = "密码或动态码不正确"
		}
		s.apiError(c, http.StatusUnauthorized, "INVALID_CREDENTIALS", message)
		return
	}
	c.JSON(http.StatusOK, gin.H{"token": token})
}

// ---------- 产品上架 ----------

func (s *Server) adminListApps(c *gin.Context) {
	apps, err := s.Store.ListAllApps(c.Request.Context())
	if err != nil {
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, apps)
}

var slugRe = regexp.MustCompile(`^[a-z0-9-]{2,32}$`)

type adminAppReq struct {
	Slug            string          `json:"slug"`
	Name            string          `json:"name"`
	Category        string          `json:"category"`
	Tagline         string          `json:"tagline"`
	Description     string          `json:"description"`
	Price           float64         `json:"price"`
	Accent          string          `json:"accent"`
	CoverImageURL   string          `json:"coverImageUrl"`
	OnSale          bool            `json:"onSale"`
	ActivationLimit int             `json:"activationLimit"`
	Features        []store.Feature `json:"features"`
}

// validImageURL 图片地址为空（用自动生成占位/纯文字）、或为站内 /uploads 与 http(s) 外链
func validImageURL(u string) bool {
	if u == "" {
		return true
	}
	if len(u) > 2048 {
		return false
	}
	return strings.HasPrefix(u, "/uploads/") || strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")
}

func (a *adminAppReq) validate() (code, message string) {
	if !slugRe.MatchString(a.Slug) {
		return "INVALID_SLUG", "标识仅支持小写字母、数字、连字符（2-32 位）"
	}
	if strings.TrimSpace(a.Name) == "" {
		return "INVALID_APP", "产品名称不能为空"
	}
	if a.Price < 0 {
		return "INVALID_APP", "价格不能小于 0"
	}
	if a.ActivationLimit == 0 {
		a.ActivationLimit = 3
	}
	if a.ActivationLimit <= 0 || a.ActivationLimit > 100 {
		return "INVALID_ACTIVATION_LIMIT", "单个激活码可用次数应为 1-100"
	}
	if !validImageURL(a.CoverImageURL) {
		return "INVALID_IMAGE_URL", "封面图地址不合法"
	}
	for _, f := range a.Features {
		if !validImageURL(f.ImageURL) {
			return "INVALID_IMAGE_URL", "功能点配图地址不合法"
		}
	}
	return "", ""
}

func (a *adminAppReq) toStoreApp() *store.App {
	app := &store.App{
		Slug: a.Slug, Name: a.Name, Category: a.Category, Tagline: a.Tagline,
		Description: a.Description, Price: a.Price, Accent: a.Accent,
		CoverImageURL: a.CoverImageURL, OnSale: a.OnSale,
		ActivationLimit: a.ActivationLimit,
		Features:        a.Features,
	}
	if app.Accent == "" {
		app.Accent = "#0071E3"
	}
	if app.Features == nil {
		app.Features = []store.Feature{}
	}
	if app.ActivationLimit <= 0 {
		app.ActivationLimit = 3
	}
	return app
}

func (s *Server) adminCreateApp(c *gin.Context) {
	var req adminAppReq
	if err := c.ShouldBindJSON(&req); err != nil {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", "请求体格式错误")
		return
	}
	if code, msg := req.validate(); code != "" {
		s.apiError(c, http.StatusUnprocessableEntity, code, msg)
		return
	}
	if err := s.Store.CreateApp(c.Request.Context(), req.toStoreApp()); err != nil {
		if errors.Is(err, store.ErrDuplicate) {
			s.apiError(c, http.StatusConflict, "DUPLICATE_SLUG", "该标识已存在")
			return
		}
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"slug": req.Slug})
}

func (s *Server) adminUpdateApp(c *gin.Context) {
	var req adminAppReq
	if err := c.ShouldBindJSON(&req); err != nil {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", "请求体格式错误")
		return
	}
	req.Slug = c.Param("slug") // 标识即主键，不允许修改
	if code, msg := req.validate(); code != "" {
		s.apiError(c, http.StatusUnprocessableEntity, code, msg)
		return
	}
	if err := s.Store.UpdateApp(c.Request.Context(), req.toStoreApp()); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.apiError(c, http.StatusNotFound, "APP_NOT_FOUND", "产品不存在")
			return
		}
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"slug": req.Slug})
}

// adminDeleteApp 物理删除产品：已有订单或激活码时拒绝（保留交易审计），提示改用下架。
func (s *Server) adminDeleteApp(c *gin.Context) {
	err := s.Store.DeleteApp(c.Request.Context(), c.Param("slug"))
	if errors.Is(err, store.ErrNotFound) {
		s.apiError(c, http.StatusNotFound, "APP_NOT_FOUND", "产品不存在")
		return
	}
	if errors.Is(err, store.ErrAppHasReferences) {
		s.apiError(c, http.StatusConflict, "APP_HAS_ORDERS", "该产品已有交易记录，无法删除，可改为下架")
		return
	}
	if err != nil {
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": c.Param("slug")})
}

// adminGenerateAnalyticsToken 生成并保存产品的埋点上报鉴权 token（32 字节随机 hex）。
// 生成后旧 token 立即失效，客户端须携带 Authorization: Bearer <新 token> 上报，
// 否则 401（见 docs/tracking-design.md §7 边界）。
func (s *Server) adminGenerateAnalyticsToken(c *gin.Context) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		s.serverError(c, err)
		return
	}
	token := hex.EncodeToString(buf)
	if err := s.Store.SetAnalyticsToken(c.Request.Context(), c.Param("slug"), token); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.apiError(c, http.StatusNotFound, "APP_NOT_FOUND", "产品不存在")
			return
		}
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"slug": c.Param("slug"), "analyticsToken": token})
}

// ---------- 订单 ----------

func (s *Server) adminListOrders(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))

	orders, total, err := s.Store.ListOrders(c.Request.Context(), store.OrderFilter{
		Status: c.Query("status"),
		Email:  c.Query("email"),
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"orders": orders, "total": total})
}

// adminReissueCDK 补发卡密（共识第 6 节：漏单手动补发）：
// 作废旧码 → 生成新码 → 邮件补发。仅 paid 订单可用。
func (s *Server) adminReissueCDK(c *gin.Context) {
	ctx := c.Request.Context()
	orderNo := c.Param("orderNo")

	order, err := s.Store.GetOrderByNo(ctx, orderNo)
	if errors.Is(err, store.ErrNotFound) {
		s.apiError(c, http.StatusNotFound, "ORDER_NOT_FOUND", "订单不存在")
		return
	}
	if err != nil {
		s.serverError(c, err)
		return
	}
	if order.Status != "paid" {
		s.apiError(c, http.StatusUnprocessableEntity, "NOT_PAID", "仅已支付订单可补发卡密")
		return
	}

	code, err := cdk.Generate()
	if err != nil {
		s.serverError(c, err)
		return
	}
	if err := s.Store.RevokeCDKsByOrder(ctx, order.ID, store.RevokeReasonReplace); err != nil { // 补发：原码作废换新码
		s.serverError(c, err)
		return
	}
	maxUses := order.ActivationLimit
	if maxUses <= 0 {
		maxUses = 3
	}
	// 订单等级由下单请求指定并落库；空值只可能是异常数据，拒绝补发而不是兜底默认等级。
	if order.LicenseLevel == "" {
		s.apiError(c, http.StatusUnprocessableEntity, "LEVEL_MISSING", "该订单未绑定授权等级，无法补发")
		return
	}
	level := order.LicenseLevel
	if err := s.Store.CreateCDK(ctx, order.ID, order.AppID, code, level, maxUses); err != nil {
		s.serverError(c, err)
		return
	}

	subject := "【软糖铺】" + order.AppName + " 补发激活码"
	body := fmt.Sprintf("为你补发 %s 的激活码（原激活码已作废）：\n\n激活码：%s\n授权等级：%s\n订单号：%s\n\n每个激活码最多可激活 %d 台设备。",
		order.AppName, code, level, order.OrderNo, maxUses)
	if err := s.Mail.Send(ctx, order.Email, subject, body); err != nil {
		log.Printf("[admin] 补发邮件发送失败 orderNo=%s: %v", orderNo, err)
	}

	c.JSON(http.StatusOK, gin.H{"orderNo": orderNo, "cdk": code})
}

// adminRefund 一键退款链（共识第 6 节）：
// 渠道退款 → 作废 CDK 并解绑全部设备 → 订单置 refunded。
func (s *Server) adminRefund(c *gin.Context) {
	ctx := c.Request.Context()
	orderNo := c.Param("orderNo")

	order, err := s.Store.GetOrderByNo(ctx, orderNo)
	if errors.Is(err, store.ErrNotFound) {
		s.apiError(c, http.StatusNotFound, "ORDER_NOT_FOUND", "订单不存在")
		return
	}
	if err != nil {
		s.serverError(c, err)
		return
	}
	if order.Status != "paid" {
		s.apiError(c, http.StatusUnprocessableEntity, "NOT_PAID", "仅已支付订单可退款")
		return
	}

	if err := s.Pay.Refund(ctx, pay.RefundRequest{OrderNo: order.OrderNo, Amount: order.Price}); err != nil {
		s.apiError(c, http.StatusBadGateway, "REFUND_FAILED", "渠道退款失败，未变更订单状态："+err.Error())
		return
	}
	if err := s.Store.RevokeCDKsByOrder(ctx, order.ID, store.RevokeReasonRefund); err != nil { // 退款：激活码拉黑并解绑设备
		s.serverError(c, err)
		return
	}
	if err := s.Store.MarkOrderRefunded(ctx, orderNo); err != nil {
		s.serverError(c, err)
		return
	}

	subject := "【软糖铺】" + order.AppName + " 订单已退款"
	body := "你的订单 " + orderNo + "（" + order.AppName + "）已完成退款，原激活码已作废。\n如有疑问请回复本邮件。"
	if err := s.Mail.Send(ctx, order.Email, subject, body); err != nil {
		log.Printf("[admin] 退款邮件发送失败 orderNo=%s: %v", orderNo, err)
	}

	c.JSON(http.StatusOK, gin.H{"orderNo": orderNo, "status": "refunded"})
}

// adminDeleteOrder 删除订单条目：pending / expired / refunded（未支付或已退款）可删，
// 已支付未退款订单保留用于售后审计。
func (s *Server) adminDeleteOrder(c *gin.Context) {
	orderNo := c.Param("orderNo")
	err := s.Store.DeleteOrder(c.Request.Context(), orderNo)
	if errors.Is(err, store.ErrNotFound) {
		s.apiError(c, http.StatusNotFound, "ORDER_NOT_FOUND", "订单不存在")
		return
	}
	if errors.Is(err, store.ErrOrderNotDeletable) {
		s.apiError(c, http.StatusConflict, "ORDER_NOT_DELETABLE", "仅待支付、已过期或已退款订单可删除")
		return
	}
	if err != nil {
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": orderNo})
}

// ---------- 版本发布 ----------

func (s *Server) adminListVersions(c *gin.Context) {
	versions, err := s.Store.ListVersions(c.Request.Context(), c.Param("slug"))
	if err != nil {
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, versions)
}

type adminVersionReq struct {
	Version     string `json:"version"`
	Platform    string `json:"platform"`
	Channel     string `json:"channel"`
	SourceType  string `json:"sourceType"`
	DownloadURL string `json:"downloadUrl"`
	Notes       string `json:"notes"`
	ForceUpdate bool   `json:"forceUpdate"`
}

var versionRe = regexp.MustCompile(`^\d+(\.\d+){0,3}$`)

func (s *Server) adminPublishVersion(c *gin.Context) {
	var req adminVersionReq
	if err := c.ShouldBindJSON(&req); err != nil {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", "请求体格式错误")
		return
	}
	if !versionRe.MatchString(req.Version) {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_VERSION", "版本号格式不正确（如 1.2.10）")
		return
	}
	if req.DownloadURL == "" {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_VERSION", "下载地址不能为空")
		return
	}
	if req.SourceType == "" {
		req.SourceType = store.DownloadSourceOSSCDN
	}
	if req.SourceType != store.DownloadSourceGitHub && req.SourceType != store.DownloadSourceOSSCDN {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_DOWNLOAD_SOURCE", "下载源仅支持 github 或 oss_cdn")
		return
	}
	if req.Platform == "" {
		req.Platform = "windows"
	}
	if req.Channel == "" {
		req.Channel = "stable"
	}

	v := &store.Version{
		AppSlug: c.Param("slug"), Version: req.Version, Platform: req.Platform,
		Channel: req.Channel, SourceType: req.SourceType, DownloadURL: req.DownloadURL, Notes: req.Notes,
		ForceUpdate: req.ForceUpdate,
	}
	if err := s.Store.PublishVersion(c.Request.Context(), v); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.apiError(c, http.StatusNotFound, "APP_NOT_FOUND", "产品不存在")
			return
		}
		if errors.Is(err, store.ErrDuplicate) {
			s.apiError(c, http.StatusConflict, "DUPLICATE_VERSION", "该版本已发布过")
			return
		}
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusCreated, v)
}

// adminDeleteVersion 删除已发布的版本条目（管理后台"已发布版本"列表操作）。
// 版本唯一键为 app+platform+channel+version，三者均取自 URL 路径。
func (s *Server) adminDeleteVersion(c *gin.Context) {
	err := s.Store.DeleteVersion(c.Request.Context(), c.Param("slug"), c.Param("platform"), c.Param("channel"), c.Param("version"))
	if errors.Is(err, store.ErrNotFound) {
		s.apiError(c, http.StatusNotFound, "VERSION_NOT_FOUND", "版本不存在")
		return
	}
	if err != nil {
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": c.Param("version")})
}

// getLatestVersion 公开端点：客户端检查更新（共识第 4 节）
// GET /api/v1/apps/:slug/latest?platform=windows&channel=stable
func (s *Server) getLatestVersion(c *gin.Context) {
	v, err := s.Store.LatestVersion(c.Request.Context(), c.Param("slug"),
		c.DefaultQuery("platform", "windows"), c.DefaultQuery("channel", "stable"))
	if errors.Is(err, store.ErrNotFound) {
		s.apiError(c, http.StatusNotFound, "VERSION_NOT_FOUND", "暂无已发布版本")
		return
	}
	if err != nil {
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, v)
}

// adminAnalyticsSummary 返回埋点看板聚合数据（设计见 docs/tracking-design.md）。
// GET /api/v1/admin/analytics/summary?app=<slug>&days=<1..365>，app 缺省统计全部应用，days 缺省 14。
func (s *Server) adminAnalyticsSummary(c *gin.Context) {
	app := c.Query("app")
	days := 14
	if d, err := strconv.Atoi(c.DefaultQuery("days", "14")); err == nil && d > 0 && d <= 365 {
		days = d
	}
	summary, err := s.Store.TrackingSummary(c.Request.Context(), app, days)
	if errors.Is(err, store.ErrNotFound) {
		s.apiError(c, http.StatusNotFound, "APP_NOT_FOUND", "产品不存在")
		return
	}
	if err != nil {
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, summary)
}

// adminAnalyticsRetention 返回埋点留存分析（设计见 docs/tracking-design.md）。
// GET /api/v1/admin/analytics/retention?app=<slug>&days=<1..365>，app 缺省统计全部应用，days 缺省 14。
// 语义：cohort 日 = 设备首次活跃日，cohort 大小为该日新增设备数，留存点为
// cohort 日 + 1/3/7/14/30 天仍活跃（有事件）的设备数与留存率。
func (s *Server) adminAnalyticsRetention(c *gin.Context) {
	app := c.Query("app")
	days := 14
	if d, err := strconv.Atoi(c.DefaultQuery("days", "14")); err == nil && d > 0 && d <= 365 {
		days = d
	}
	retention, err := s.Store.TrackingRetention(c.Request.Context(), app, days)
	if errors.Is(err, store.ErrNotFound) {
		s.apiError(c, http.StatusNotFound, "APP_NOT_FOUND", "产品不存在")
		return
	}
	if err != nil {
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, retention)
}

// adminListMailOutbox 返回邮件持久化队列分页列表（管理端查看 pending / sent / dropped 与失败原因）。
func (s *Server) adminListMailOutbox(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	items, total, err := s.Store.ListMailOutbox(c.Request.Context(), c.Query("status"), limit, offset)
	if err != nil {
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
}

// adminRetryMail 手动重试 dropped 或尚未进入租约/退避的 pending 邮件：重置为待发送，清空失败历史。
func (s *Server) adminRetryMail(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", "邮件 ID 不正确")
		return
	}
	if err := s.Store.RetryMail(c.Request.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.apiError(c, http.StatusNotFound, "MAIL_NOT_FOUND", "邮件不存在、已发送或正在处理/退避中，无法重试")
			return
		}
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"retried": id})
}

// adminListAnalyticsOutbox 返回埋点失败重试队列分页列表（管理端查看 pending / sent / dropped 与失败原因）。
func (s *Server) adminListAnalyticsOutbox(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	items, total, err := s.Store.ListAnalyticsOutbox(c.Request.Context(), c.Query("status"), limit, offset)
	if err != nil {
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
}

// adminRetryAnalyticsEvent 手动重试 dropped 或尚未进入租约/退避的 pending 事件：重置为待投递，清空失败历史。
func (s *Server) adminRetryAnalyticsEvent(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", "事件 ID 不正确")
		return
	}
	if err := s.Store.RetryAnalyticsEvent(c.Request.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.apiError(c, http.StatusNotFound, "ANALYTICS_EVENT_NOT_FOUND", "事件不存在、已落库或正在处理/退避中，无法重试")
			return
		}
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"retried": id})
}
