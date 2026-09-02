package api

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"soft-candy/internal/analytics"
	"soft-candy/internal/auth"
	"soft-candy/internal/cdk"
	"soft-candy/internal/config"
	"soft-candy/internal/mail"
	"soft-candy/internal/pay"
	"soft-candy/internal/storage"
	"soft-candy/internal/store"
)

var emailRe = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)

type Server struct {
	Cfg       *config.Config
	Store     store.Store
	Pay       pay.Provider
	Mail      mail.Sender
	Auth      *auth.Authenticator // 管理后台认证器（nil 时管理端不可用）
	Analytics *analytics.Registry // 埋点组件注册表（默认 fallback 为通用会话组件；nil 时日志兜底）
	Storage   storage.Uploader    // 安装包上传存储（local / oss）
	ipLimiter *ipLimiter
	// analyticsLimiter 是埋点上报限流器（按 产品+IP 维度）；nil 时关闭限流
	analyticsLimiter *ipLimiter
}

// analyticsRateLimitPerMin 是单个产品单个 IP 每分钟允许的埋点上报次数上限。
// 会话统计上报是低频请求（如会话结束时一次），60/min 足够宽松。
const analyticsRateLimitPerMin = 60

func NewServer(cfg *config.Config, st store.Store, provider pay.Provider, sender mail.Sender) *Server {
	return &Server{
		Cfg:              cfg,
		Store:            st,
		Pay:              provider,
		Mail:             sender,
		// 埋点统一走通用会话组件：任何 slug 上报都解析公共字段落库（生产由 main 注入带 Sink 的实例）
		Analytics:        analytics.NewRegistry(analytics.NewSession()),
		Storage:          storage.NewUploader(cfg),
		ipLimiter:        NewIPLimiter(10*time.Minute, 10),
		analyticsLimiter: NewIPLimiter(time.Minute, analyticsRateLimitPerMin),
	}
}

// Register 挂载 /api/v1 路由，契约见 docs/api.md
func (s *Server) Register(r *gin.Engine) {
	v1 := r.Group("/api/v1")
	{
		v1.GET("/apps", s.listApps)
		v1.GET("/apps/:slug", s.getApp)
		v1.GET("/apps/:slug/latest", s.getLatestVersion) // 客户端检查更新（共识第 4 节）
		v1.POST("/apps/:slug/activate", s.activateLicense)
		v1.POST("/apps/:slug/verify", s.verifyLicense)
		v1.POST("/apps/:slug/deactivate", s.deactivateLicense)
		v1.POST("/apps/:slug/analytics", s.receiveAnalytics)
		v1.POST("/orders", s.createOrder)
		v1.GET("/orders/:orderNo", s.getOrder)
		v1.POST("/pay/notify", s.payNotify)
		if s.Pay.Name() == "mock" {
			// 仅 mock 渠道：模拟收银台"支付成功"回调
			v1.POST("/mock/pay/:orderNo", s.mockPay)
		}
	}
	s.RegisterAdmin(r)
}

func (s *Server) listApps(c *gin.Context) {
	apps, err := s.Store.ListApps(c.Request.Context())
	if err != nil {
		s.serverError(c, err)
		return
	}
	// 公开接口不暴露埋点 token（仅管理端可见）；下载入口由版本表最新 stable 派生
	for i := range apps {
		apps[i].AnalyticsToken = ""
		s.fillLatestDownloadURL(c.Request.Context(), &apps[i])
	}
	c.JSON(http.StatusOK, apps)
}

func (s *Server) getApp(c *gin.Context) {
	app, err := s.Store.GetAppBySlug(c.Request.Context(), c.Param("slug"))
	if errors.Is(err, store.ErrNotFound) {
		s.apiError(c, http.StatusNotFound, "APP_NOT_FOUND", "产品不存在或已下架")
		return
	}
	if err != nil {
		s.serverError(c, err)
		return
	}
	app.AnalyticsToken = "" // 公开接口不暴露埋点 token
	s.fillLatestDownloadURL(c.Request.Context(), app)
	s.fillPublicLicenseLevels(c.Request.Context(), app)
	c.JSON(http.StatusOK, app)
}

// fillPublicLicenseLevels 填充前台可购的授权等级摘要（仅启用项，不含密钥），
// 下单页据此渲染等级选择；无启用等级时保持为空（前端禁用下单）。
func (s *Server) fillPublicLicenseLevels(ctx context.Context, app *store.App) {
	levels, err := s.Store.ListLicenseLevels(ctx, app.Slug)
	if err != nil {
		return // 含 ErrNotFound：产品尚未配置等级，前台展示为不可购买
	}
	for _, l := range levels {
		if !l.Enabled {
			continue
		}
		app.LicenseLevels = append(app.LicenseLevels, store.LicenseLevelPublic{
			Name:        l.Name,
			Label:       l.Label,
			Description: l.Description,
		})
	}
}

// 前台「免费下载」入口固定指向 windows + stable 的最新版本下载地址：
// 官网当前一个产品只有一个按钮位（需求 2.26 起不再手填产品级地址）。
const (
	storefrontDownloadPlatform = "windows"
	storefrontDownloadChannel  = "stable"
)

// fillLatestDownloadURL 用版本表最新 stable 安装包地址填充 App.DownloadURL；
// 尚无任何发布版本时保持为空（前台隐藏下载按钮）。
func (s *Server) fillLatestDownloadURL(ctx context.Context, app *store.App) {
	v, err := s.Store.LatestVersion(ctx, app.Slug, storefrontDownloadPlatform, storefrontDownloadChannel)
	if err != nil {
		return // 含 ErrNotFound：该产品尚未发布任何版本
	}
	app.DownloadURL = v.DownloadURL
}

// receiveAnalytics 接收应用会话/行为埋点，并按 appSlug 交给对应的解析组件处理。
// 校验产品存在后注入 AppID，组件解析出 canonical Event 后由 Sink 落库（见 tracking-design.md）。
// 鉴权：产品配置了 analytics_token（管理后台生成）后必须携带 Authorization: Bearer <token>，
// 否则 401；限流：单产品单 IP 每分钟最多 analyticsRateLimitPerMin 次，超出 429。
func (s *Server) receiveAnalytics(c *gin.Context) {
	appSlug := c.Param("slug")
	app, err := s.Store.GetAppBySlug(c.Request.Context(), appSlug)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.apiError(c, http.StatusNotFound, "APP_NOT_FOUND", "产品不存在或已下架")
			return
		}
		s.serverError(c, err)
		return
	}

	// 埋点鉴权：token 为空时不校验（兼容已接入客户端）；非空时必须匹配
	if app.AnalyticsToken != "" {
		got, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if !ok || got != app.AnalyticsToken {
			s.apiError(c, http.StatusUnauthorized, "UNAUTHORIZED", "埋点 token 缺失或不正确")
			return
		}
	}

	// 埋点限流：按 产品+IP 维度滑动窗口，鉴权通过后计数
	if s.analyticsLimiter != nil && !s.analyticsLimiter.AllowKey(appSlug+"|"+c.ClientIP()) {
		s.apiError(c, http.StatusTooManyRequests, "RATE_LIMITED", "上报过于频繁，请稍后再试")
		return
	}

	body, err := io.ReadAll(io.LimitReader(c.Request.Body, analytics.MaxBodyBytes+1))
	if err != nil {
		s.apiError(c, http.StatusBadRequest, "INVALID_ANALYTICS", "读取埋点数据失败")
		return
	}
	if len(body) > analytics.MaxBodyBytes {
		s.apiError(c, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "埋点数据过大")
		return
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil || payload == nil {
		s.apiError(c, http.StatusBadRequest, "INVALID_ANALYTICS", "埋点数据必须是 JSON 对象")
		return
	}

	if s.Analytics == nil {
		s.Analytics = analytics.NewRegistry(analytics.NewSession())
	}
	if err := s.Analytics.Handle(c.Request.Context(), analytics.Request{
		AppSlug: appSlug,
		AppID:   app.ID,
		Payload: body,
	}); err != nil {
		log.Printf("[analytics] app=%s 处理失败: %v", appSlug, err)
		s.apiError(c, http.StatusBadGateway, "ANALYTICS_PROCESSING_FAILED", "埋点处理失败")
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

type createOrderReq struct {
	AppSlug string `json:"appSlug"`
	Email   string `json:"email"`
	Level   string `json:"level"` // 授权等级（如 pro / ultra），下单时用户指定
}

func (s *Server) createOrder(c *gin.Context) {
	var req createOrderReq
	if err := c.ShouldBindJSON(&req); err != nil {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", "请求体格式错误")
		return
	}
	if !emailRe.MatchString(req.Email) {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_EMAIL", "邮箱格式不正确")
		return
	}

	app, err := s.Store.GetAppBySlug(c.Request.Context(), req.AppSlug)
	if errors.Is(err, store.ErrNotFound) {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_APP", "产品不存在或已下架")
		return
	}
	if err != nil {
		s.serverError(c, err)
		return
	}

	if app.Price <= 0 {
		s.apiError(c, http.StatusUnprocessableEntity, "FREE_APP", "该产品为免费软件，无需下单购买")
		return
	}

	// 订单等级由下单请求指定：必须存在且启用，服务端不设默认等级。
	level := strings.TrimSpace(req.Level)
	if level == "" {
		s.apiError(c, http.StatusUnprocessableEntity, "INVALID_LEVEL", "请选择授权等级")
		return
	}
	lv, err := s.Store.GetLicenseLevel(c.Request.Context(), app.Slug, level)
	if errors.Is(err, store.ErrNotFound) {
		s.apiError(c, http.StatusUnprocessableEntity, "LEVEL_NOT_FOUND", "该应用不存在此授权等级")
		return
	}
	if err != nil {
		s.serverError(c, err)
		return
	}
	if !lv.Enabled {
		s.apiError(c, http.StatusUnprocessableEntity, "LEVEL_DISABLED", "该授权等级已停用")
		return
	}

	// 风控：同邮箱 / IP 下单频率限制（共识第 3 节）
	if n, _ := s.Store.CountRecentOrdersByEmail(c.Request.Context(), req.Email, 10*time.Minute); n >= 5 {
		s.apiError(c, http.StatusTooManyRequests, "RATE_LIMITED", "下单过于频繁，请稍后再试")
		return
	}
	if s.ipLimiter != nil && !s.ipLimiter.Allow(c.ClientIP()) {
		s.apiError(c, http.StatusTooManyRequests, "RATE_LIMITED", "下单过于频繁，请稍后再试")
		return
	}

	order := &store.Order{
		OrderNo:         genOrderNo(),
		AppID:           app.ID,
		AppSlug:         app.Slug,
		AppName:         app.Name,
		Email:           req.Email,
		Price:           app.Price,
		Status:          "pending",
		ActivationLimit: app.ActivationLimit,
		LicenseLevel:    level,
	}
	if err := s.Store.CreateOrder(c.Request.Context(), order); err != nil {
		s.serverError(c, err)
		return
	}

	result, err := s.Pay.Create(c.Request.Context(), pay.CreateRequest{
		OrderNo:   order.OrderNo,
		Amount:    app.Price,
		Title:     app.Name + " · 一次买断",
		ReturnURL: s.Cfg.SiteBaseURL + "/order/" + order.OrderNo,
		NotifyURL: s.Cfg.SiteBaseURL + "/api/v1/pay/notify",
	})
	if err != nil {
		s.serverError(c, fmt.Errorf("创建支付失败: %w", err))
		return
	}

	c.JSON(http.StatusCreated, gin.H{"orderNo": order.OrderNo, "payUrl": result.PayURL})
}

func (s *Server) getOrder(c *gin.Context) {
	order, err := s.Store.GetOrderByNo(c.Request.Context(), c.Param("orderNo"))
	if errors.Is(err, store.ErrNotFound) {
		s.apiError(c, http.StatusNotFound, "ORDER_NOT_FOUND", "订单不存在")
		return
	}
	if err != nil {
		s.serverError(c, err)
		return
	}

	// 惰性过期：pending 超过配置时长视为 expired
	if order.Status == "pending" && time.Since(order.CreatedAt) > s.Cfg.OrderExpiry {
		if err := s.Store.MarkOrderExpired(c.Request.Context(), order.OrderNo); err == nil {
			order.Status = "expired"
		}
	}

	c.JSON(http.StatusOK, order)
}

// payNotify 处理虎皮椒异步回调（mock 渠道不启用）
func (s *Server) payNotify(c *gin.Context) {
	notify, err := s.Pay.ParseNotify(c.Request)
	if err != nil {
		log.Printf("[notify] 解析失败: %v", err)
		c.String(http.StatusBadRequest, "fail")
		return
	}
	if notify.Paid {
		if _, err := s.settle(c, notify.OrderNo); err != nil {
			log.Printf("[notify] 结算失败 orderNo=%s: %v", notify.OrderNo, err)
			// 返回 fail 让渠道重试
			c.String(http.StatusOK, "fail")
			return
		}
	}
	// 应答 success 停止渠道重试
	c.String(http.StatusOK, "success")
}

// mockPay 模拟收银台的支付成功回调（仅 mock 渠道注册）
func (s *Server) mockPay(c *gin.Context) {
	order, err := s.settle(c, c.Param("orderNo"))
	if errors.Is(err, store.ErrNotFound) {
		s.apiError(c, http.StatusNotFound, "ORDER_NOT_FOUND", "订单不存在")
		return
	}
	if errors.Is(err, store.ErrNotPending) {
		// 幂等：已结算的订单直接返回当前状态
		if order != nil {
			c.JSON(http.StatusOK, order)
			return
		}
	}
	if err != nil {
		s.serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, order)
}

// settle 是支付成功后的统一结算流程：置 paid → 生成 CDK → 邮件送达。
// 幂等：重复结算返回 ErrNotPending 与当前订单快照。
func (s *Server) settle(c *gin.Context, orderNo string) (*store.Order, error) {
	ctx := c.Request.Context()

	err := s.Store.MarkOrderPaid(ctx, orderNo)
	if err != nil && !errors.Is(err, store.ErrNotPending) {
		return nil, err
	}

	order, gerr := s.Store.GetOrderByNo(ctx, orderNo)
	if gerr != nil {
		return nil, gerr
	}
	if errors.Is(err, store.ErrNotPending) {
		return order, store.ErrNotPending
	}

	// 支付成功自动生成 CDK（共识第 2 节）
	code, err := cdk.Generate()
	if err != nil {
		return nil, fmt.Errorf("生成 CDK 失败: %w", err)
	}
	maxUses := order.ActivationLimit
	if maxUses <= 0 {
		// 存量单无设备数快照时的兜底，与产品默认激活设备数一致（2.52 起 3）
		maxUses = 3
	}
	// 订单等级由下单请求指定并落库；空值只可能是异常数据，拒绝签发而不是兜底默认等级。
	if order.LicenseLevel == "" {
		return nil, fmt.Errorf("订单 %s 缺少有效授权等级", orderNo)
	}
	level := order.LicenseLevel
	if err := s.Store.CreateCDK(ctx, order.ID, order.AppID, code, level, maxUses); err != nil {
		return nil, fmt.Errorf("写入 CDK 失败: %w", err)
	}
	order.CDK = code

	// 邮件送达：失败仅记录日志，页面展示为主送达通道
	subject := fmt.Sprintf("【软糖铺】%s 激活码", order.AppName)
	body := fmt.Sprintf("感谢购买 %s！\n\n你的激活码：%s\n授权等级：%s\n订单号：%s\n\n每个激活码最多可激活 %d 台设备。\n如遗失激活码，可凭本邮箱与订单号联系支持找回。\n激活后不支持退款。",
		order.AppName, code, level, order.OrderNo, maxUses)
	if err := s.Mail.Send(ctx, order.Email, subject, body); err != nil {
		log.Printf("[mail] 发送失败 orderNo=%s to=%s: %v", orderNo, order.Email, err)
	}

	return order, nil
}

func (s *Server) apiError(c *gin.Context, status int, code, message string) {
	c.JSON(status, gin.H{"error": code, "message": message})
}

func (s *Server) serverError(c *gin.Context, err error) {
	log.Printf("[api] 内部错误: %v", err)
	c.JSON(http.StatusInternalServerError, gin.H{"error": "INTERNAL", "message": "服务器内部错误，请稍后重试"})
}

// genOrderNo 生成 ≥18 位订单号：SC + 毫秒时间戳 + 6 位随机数
func genOrderNo() string {
	buf := make([]byte, 4)
	_, _ = rand.Read(buf)
	r := int64(0)
	for _, b := range buf {
		r = r<<8 | int64(b)
	}
	return "SC" + strconv.FormatInt(time.Now().UnixMilli(), 10) + fmt.Sprintf("%06d", r%1000000)
}

// ipLimiter 是简易内存限流：滑动窗口内最多 max 次。
// 单机部署足够；多实例部署时换 Redis 实现。
// Allow(ip) 与 AllowKey(key) 共用：订单用 Allow（纯 IP），埋点用 AllowKey（产品+IP 复合键）。
type ipLimiter struct {
	mu     sync.Mutex
	hits   map[string][]time.Time
	window time.Duration
	max    int
}

func NewIPLimiter(window time.Duration, max int) *ipLimiter {
	return &ipLimiter{hits: map[string][]time.Time{}, window: window, max: max}
}

func (l *ipLimiter) Allow(ip string) bool {
	return l.AllowKey(ip)
}

func (l *ipLimiter) AllowKey(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := time.Now().Add(-l.window)
	recent := l.hits[key][:0:0]
	for _, t := range l.hits[key] {
		if t.After(cutoff) {
			recent = append(recent, t)
		}
	}
	if len(recent) >= l.max {
		l.hits[key] = recent
		return false
	}
	l.hits[key] = append(recent, time.Now())
	return true
}
