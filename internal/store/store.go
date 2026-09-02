package store

import (
	"context"
	"errors"
	"math"
	"regexp"
	"strings"
	"time"

	"soft-candy/internal/analytics"
	"soft-candy/internal/mail"
)

var (
	ErrNotFound          = errors.New("not found")
	ErrNotPending        = errors.New("order not pending")
	ErrNotPaid           = errors.New("order not paid")
	ErrDuplicate         = errors.New("duplicate entry")
	ErrDuplicateCDK      = errors.New("cdk already exists for order")
	ErrRevoked           = errors.New("cdk revoked")
	ErrLimitExceeded     = errors.New("activation limit exceeded")
	ErrAppHasReferences  = errors.New("app has orders or cdks, cannot delete")
	ErrOrderNotDeletable = errors.New("order status not deletable")
)

type Feature struct {
	Title    string `json:"title"`
	Text     string `json:"text"`
	ImageURL string `json:"imageUrl"`
}

const (
	DownloadSourceGitHub = "github"
	DownloadSourceOSSCDN = "oss_cdn"
)

type App struct {
	ID            int64   `json:"-"`
	Slug          string  `json:"slug"`
	Name          string  `json:"name"`
	Category      string  `json:"category"`
	Tagline       string  `json:"tagline"`
	Description   string  `json:"description"`
	Price         float64 `json:"price"`
	Accent        string  `json:"accent"`
	CoverImageURL string  `json:"coverImageUrl"`
	// DownloadURL 是前台「免费下载」入口地址，不再手填落库：
	// 公开接口（listApps/getApp）运行时由 app_versions 最新 stable(windows) 版本派生，
	// 无任何已发布版本时为空（前台隐藏下载按钮）。
	DownloadURL     string    `json:"downloadUrl"`
	OnSale          bool      `json:"onSale"`
	ActivationLimit int       `json:"activationLimit"`
	Features        []Feature `json:"features"`
	// LicenseLevels 是公开给前台的授权等级摘要（不含密钥，仅启用项），由公开
	// getApp 运行时填充，不落库；管理端与列表接口不填充。
	LicenseLevels []LicenseLevelPublic `json:"licenseLevels,omitempty"`
	// AnalyticsToken 是埋点上报鉴权 token（空 = 不校验，兼容已接入客户端）。
	// 仅管理端可见（ListAllApps）；公开 listApps/getApp 返回前会被剥离。
	AnalyticsToken string `json:"analyticsToken,omitempty"`
}

// LicenseLevelPublic 是公开接口输出的授权等级摘要（不含 Ed25519 密钥对）。
type LicenseLevelPublic struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

type Order struct {
	ID              int64      `json:"-"`
	OrderNo         string     `json:"orderNo"`
	AppID           int64      `json:"-"`
	AppSlug         string     `json:"appSlug"`
	AppName         string     `json:"appName"`
	Email           string     `json:"email"`
	Price           float64    `json:"price"`
	Status          string     `json:"status"` // pending | paid | expired | refunded
	CDK             string     `json:"cdk,omitempty"`
	ActivationLimit int        `json:"activationLimit"`
	LicenseLevel    string     `json:"licenseLevel"`
	CreatedAt       time.Time  `json:"createdAt"`
	PaidAt          *time.Time `json:"paidAt,omitempty"`
}

type LicenseLevel struct {
	ID           int64     `json:"id"`
	AppSlug      string    `json:"appSlug"`
	Name         string    `json:"name"`
	Label        string    `json:"label"`
	Description  string    `json:"description"`
	PublicKey    string    `json:"publicKey"`
	PrivateKey   string    `json:"privateKey"`
	Features     []string  `json:"features"`
	TokenTTLDays int       `json:"tokenTtlDays"` // 激活/续验签发的 JWT 有效期（天）
	Enabled      bool      `json:"enabled"`
	CreatedAt    time.Time `json:"createdAt"`
}

type CDK struct {
	ID           int64
	Code         string
	AppID        int64
	AppSlug      string
	LicenseLevel string
	MaxUses      int
	Revoked      bool
	RevokedAt    *time.Time // 拉黑时间（退款/补发作废时写入）
	RevokeReason string     // 拉黑原因：refund（退款）/ replace（补发换码）
	OrderStatus  string
	Email        string // 购买邮箱，来自所属订单，激活时用于双凭证校验
}

// RevokeReason 激活码拉黑原因，词汇表集中在两个命名常量上
type RevokeReason string

const (
	RevokeReasonRefund  RevokeReason = "refund"  // 退款拉黑
	RevokeReasonReplace RevokeReason = "replace" // 补发换码，原码作废
)

type Activation struct {
	ID           int64      `json:"id"`
	CDKID        int64      `json:"cdkId"`
	Code         string     `json:"code"`
	AppSlug      string     `json:"appSlug"`
	LicenseLevel string     `json:"licenseLevel"`
	DeviceID     string     `json:"deviceId"`
	ActivatedAt  time.Time  `json:"activatedAt"`
	LastSeenAt   *time.Time `json:"lastSeenAt,omitempty"`
}

type Version struct {
	AppSlug     string    `json:"appSlug"`
	Version     string    `json:"version"`
	Platform    string    `json:"platform"`
	Channel     string    `json:"channel"`
	SourceType  string    `json:"sourceType"`
	DownloadURL string    `json:"downloadUrl"`
	Notes       string    `json:"notes"`
	ForceUpdate bool      `json:"forceUpdate"`
	PublishedAt time.Time `json:"publishedAt"`
}

type OrderFilter struct {
	Status string
	Email  string
	Limit  int
	Offset int
}

// TrackingEvent 是规范化后的埋点事件（canonical event，设计见 docs/tracking-design.md）。
// 通用字段供看板聚合，Payload 保留应用原始负载 JSON 以便后续深入分析。
type TrackingEvent struct {
	AppID         int64
	EventType     string    // 事件类型，当前统一为 session
	DeviceID      string    // 设备标识
	LicenseStatus string    // pro | free
	Version       string    // 应用版本
	OS            string    // 系统描述
	Arch          string    // 架构
	EventAt       time.Time // 事件发生时间（客户端上报）
	ReceivedAt    time.Time // 服务端接收时间
	Payload       []byte    // 应用原始负载（JSON 对象）
}

// TrackingTotals 是看板顶部概览的聚合数字。
type TrackingTotals struct {
	Sessions      int64 `json:"sessions"`      // 事件总数（会话数）
	ActiveDevices int64 `json:"activeDevices"` // 去重设备数
	PaidSessions  int64 `json:"paidSessions"`  // licenseStatus=pro 的会话数
	FreeSessions  int64 `json:"freeSessions"`  // licenseStatus=free 的会话数
}

// DailyCount 是每日会话数（自然日，YYYY-MM-DD）。
type DailyCount struct {
	Date     string `json:"date"`
	Sessions int64  `json:"sessions"`
}

// CountBy 是按维度分组的计数（license / version / os）。
type CountBy struct {
	Key   string `json:"key"`
	Count int64  `json:"count"`
}

// TrackingSummary 是管理端看板的聚合结果。
type TrackingSummary struct {
	AppSlug   string         `json:"appSlug"`
	Days      int            `json:"days"`
	Totals    TrackingTotals `json:"totals"`
	Daily     []DailyCount   `json:"daily"`
	ByLicense []CountBy      `json:"byLicense"`
	ByVersion []CountBy      `json:"byVersion"`
	ByOS      []CountBy      `json:"byOS"`
}

var (
	// RE2 的 \b 与 PostgreSQL 的 \y 对非 ASCII 词字符判定不同，改用显式
	// ASCII 边界，让 Memory 与 PostgreSQL 聚合保持同一语义。
	reIOS     = regexp.MustCompile(`(?i)(^|[^A-Za-z0-9])(ios|ipados|iphone|ipad)`)
	reAndroid = regexp.MustCompile(`(?i)(^|[^A-Za-z0-9])android`)
	reApple   = regexp.MustCompile(`(?i)(^|[^A-Za-z0-9])(macos|darwin|apple|osx|macintosh)([^A-Za-z0-9]|$)|(^|[^A-Za-z0-9])os[ \t\n\f\r\-_]?x([^A-Za-z0-9]|$)|(^|[^A-Za-z0-9])mac[ \t\n\f\r\-_/]?os|(^|[^A-Za-z0-9])mac([^A-Za-z0-9]|$)`)
	reWindows = regexp.MustCompile(`(?i)(^|[^A-Za-z0-9])(windows|win32|win64|win10|win11|win7|win8|win)([^A-Za-z0-9]|$)|(^|[^A-Za-z0-9])win[ \t\n\f\r\-_]?(32|64|[0-9]+|x86|x64|arm64)`)
	reLinux   = regexp.MustCompile(`(?i)linux|(^|[^A-Za-z0-9])(ubuntu|debian|fedora|arch|centos|redhat|rhel|mint|gentoo|suse|opensuse|manjaro|alpine|deepin|kylin|uos|openeuler|rocky|alma|kali|nixos)([^A-Za-z0-9]|$)`)
)

// NormalizeOS 将客户端上报的具体操作系统描述归一化为各大系统分类：
// Windows / Linux / Apple / Android / IOS，未匹配或空白统一归入 Other。
func NormalizeOS(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "Other"
	}
	if reIOS.MatchString(s) {
		return "IOS"
	}
	if reAndroid.MatchString(s) {
		return "Android"
	}
	if reApple.MatchString(s) {
		return "Apple"
	}
	if reWindows.MatchString(s) {
		return "Windows"
	}
	if reLinux.MatchString(s) {
		return "Linux"
	}
	return "Other"
}

// retentionDays 是留存分析的观察点列表：设备首次活跃日（cohort 日）后第 N 天
// 仍活跃的设备数与留存率。Postgres / Memory 双实现与前端共用该口径。
var retentionDays = []int{1, 3, 7, 14, 30}

// retentionPoints 由 cohort 日与各观察点留存设备数组装留存点列表：
//   - 未到期（cohort 日 + N 在未来）的点不返回，前端显示 "—"；
//   - 留存率 = 留存设备数 / cohort 设备数 × 100，保留 1 位小数。
//
// 日期按本地时区自然日解析（"2006-01-02" 纯日期运算；进程时区由 main.go 固定为北京时间，与 Postgres 的 DATE_TRUNC
// 口径一致；Postgres 数据库与 Go 进程时区一致的部署下无偏差）。
func retentionPoints(cohortDay string, cohortSize int64, retained map[int]int64) []RetentionPoint {
	out := []RetentionPoint{}
	if cohortSize <= 0 {
		// 零 cohort 行不产出留存点。Memory / Postgres 共用该分支，避免前端对同
		// 一零 cohort 日期分别渲染 "0 / 0.0%" 与 "—"；零 cohort 行各列统一显示 "—"。
		return out
	}
	d, err := time.ParseInLocation("2006-01-02", cohortDay, time.Local)
	if err != nil {
		return out
	}
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	for _, n := range retentionDays {
		if d.AddDate(0, 0, n).After(today) {
			continue // 未到期
		}
		r := retained[n]
		rate := math.Round(float64(r)/float64(cohortSize)*1000) / 10
		out = append(out, RetentionPoint{Day: n, Devices: r, Rate: rate})
	}
	return out
}

// RetentionPoint 是某 cohort 在首次活跃后第 Day 天的留存结果。
// 未到期（cohort 日 + Day 在未来）的点不返回，前端显示 "—"。
type RetentionPoint struct {
	Day     int     `json:"day"`
	Devices int64   `json:"devices"` // 第 Day 天仍活跃的设备数
	Rate    float64 `json:"rate"`    // 留存率（%），1 位小数
}

// RetentionCohort 是一个设备首次活跃日（cohort 日）的留存数据。
type RetentionCohort struct {
	Date      string           `json:"date"`    // 首次活跃日 YYYY-MM-DD
	Devices   int64            `json:"devices"` // 该日首次活跃设备数（cohort 大小）
	Retention []RetentionPoint `json:"retention"`
}

// TrackingRetention 是管理端看板的留存分析结果。
type TrackingRetention struct {
	AppSlug string            `json:"appSlug"`
	Days    int               `json:"days"`
	Cohorts []RetentionCohort `json:"cohorts"`
}

// trackingWindowStart 返回看板聚合的统一起点：今天零点往前 days-1 天。
// 概览、趋势与分组共用该起点，避免滚动窗口把趋势首日之前的零散事件计入总数。
func trackingWindowStart(days int) time.Time {
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	return today.AddDate(0, 0, -(days - 1))
}

// Store 是持久化抽象：生产为 PostgreSQL（共识第 5 节），本地联调可用内存实现
type Store interface {
	ListApps(ctx context.Context) ([]App, error)
	GetAppBySlug(ctx context.Context, slug string) (*App, error)

	CreateOrder(ctx context.Context, o *Order) error
	GetOrderByNo(ctx context.Context, orderNo string) (*Order, error)
	// MarkOrderPaid 幂等：仅 pending 可转 paid，重复调用返回 ErrNotPending
	MarkOrderPaid(ctx context.Context, orderNo string) error
	MarkOrderExpired(ctx context.Context, orderNo string) error
	CountRecentOrdersByEmail(ctx context.Context, email string, since time.Duration) (int, error)

	CreateCDK(ctx context.Context, orderID, appID int64, code, licenseLevel string, maxUses int) error
	GetCDKByCode(ctx context.Context, code string) (*CDK, error)

	// 管理后台（共识第 6 节）
	ListAllApps(ctx context.Context) ([]App, error) // 含已下架
	CreateApp(ctx context.Context, app *App) error
	UpdateApp(ctx context.Context, app *App) error // 按 slug 更新（含上下架）并整体替换 features
	// SetAnalyticsToken 设置产品的埋点上报鉴权 token（空 = 不校验），不存在返回 ErrNotFound。
	SetAnalyticsToken(ctx context.Context, slug, token string) error
	// DeleteApp 物理删除产品（app_features/app_license_levels/app_versions/tracking_events 级联清理）。
	// 已有订单或激活码引用时返回 ErrAppHasReferences（保留交易审计）。
	DeleteApp(ctx context.Context, slug string) error
	ListOrders(ctx context.Context, f OrderFilter) ([]Order, int, error)
	// DeleteOrder 删除订单条目，pending / expired / refunded（未支付或已退款）可删，
	// 连带清理其激活码与设备绑定；已支付未退款订单返回 ErrOrderNotDeletable（保留售后审计）。
	DeleteOrder(ctx context.Context, orderNo string) error
	// RevokeCDKsByOrder 作废订单下所有激活码并记录原因，同时解绑其全部设备绑定
	// （共识第 6 节退款串联；replace 补发换码时旧码绑定一并清退）。
	RevokeCDKsByOrder(ctx context.Context, orderID int64, reason RevokeReason) error
	// UpdateCDKMaxDevices 调整单张激活码的可用设备数（管理端运营操作，已拉黑卡拒绝）。
	UpdateCDKMaxDevices(ctx context.Context, cdkID int64, maxDevices int) error
	// SyncCDKMaxDevicesByApp 将产品下所有未拉黑激活码的 max_devices 批量同步为
	// maxDevices（显式运营操作，非自动联动），返回受影响卡数。
	SyncCDKMaxDevicesByApp(ctx context.Context, appID int64, maxDevices int) (int64, error)
	MarkOrderRefunded(ctx context.Context, orderNo string) error

	// 版本分发（共识第 4 节）
	PublishVersion(ctx context.Context, v *Version) error
	LatestVersion(ctx context.Context, slug, platform, channel string) (*Version, error)
	ListVersions(ctx context.Context, slug string) ([]Version, error)
	// DeleteVersion 删除已发布的版本条目（按 app+platform+channel+version 定位），不存在返回 ErrNotFound
	DeleteVersion(ctx context.Context, slug, platform, channel, version string) error

	// Ed25519 授权（激活系统）
	ListLicenseLevels(ctx context.Context, appSlug string) ([]LicenseLevel, error)
	GetLicenseLevel(ctx context.Context, appSlug, name string) (*LicenseLevel, error)
	GetLicenseLevelByID(ctx context.Context, id int64) (*LicenseLevel, error)
	CreateLicenseLevel(ctx context.Context, level *LicenseLevel) error
	UpdateLicenseLevel(ctx context.Context, level *LicenseLevel) error
	DeleteLicenseLevel(ctx context.Context, id int64) error
	BindDevice(ctx context.Context, cdkID int64, deviceID string) (bool, error)
	GetActivation(ctx context.Context, cdkID int64, deviceID string) (*Activation, error)
	// TouchActivation 刷新设备最近在线时间（last_seen_at）；未绑定时返回 ErrNotFound。
	TouchActivation(ctx context.Context, cdkID int64, deviceID string) error
	ListActivationsByCDK(ctx context.Context, cdkID int64) ([]Activation, error)
	// ListRecentActivations 返回某应用最近的激活记录（按激活时间倒序，最多 limit 条）。
	ListRecentActivations(ctx context.Context, appSlug string, limit int) ([]Activation, error)
	UnbindActivation(ctx context.Context, id int64) error
	// UnbindDevice 按激活码+设备解绑（客户端 deactivate），不存在返回 ErrNotFound
	UnbindDevice(ctx context.Context, cdkID int64, deviceID string) error

	// 埋点（设计见 docs/tracking-design.md）
	// RecordTrackingEvent 落库一条 canonical 埋点事件。
	RecordTrackingEvent(ctx context.Context, e *TrackingEvent) error
	// TrackingSummary 聚合埋点看板数据；appSlug 为空统计全部应用，days 为自然日窗口。
	TrackingSummary(ctx context.Context, appSlug string, days int) (*TrackingSummary, error)
	// TrackingRetention 聚合埋点留存分析：按设备首次活跃日（cohort 日）分组，
	// 统计 cohort 大小为该日首次活跃的设备数，留存点为第 retentionDays 天仍活跃的
	// 设备数与留存率；appSlug 为空统计全部应用，days 为 cohort 日窗口（自然日）。
	TrackingRetention(ctx context.Context, appSlug string, days int) (*TrackingRetention, error)

	// 邮件持久化队列管理（管理端查看/重试，mail_outbox 已落库）。
	// ListMailOutbox 按状态分页返回邮件，status 为空表示全部。
	ListMailOutbox(ctx context.Context, status string, limit, offset int) ([]mail.QueuedMail, int, error)
	// RetryMail 手动重试 dropped 或尚未进入租约/退避的 pending 邮件；
	// 不存在、已发送或正在处理中返回 ErrNotFound。
	RetryMail(ctx context.Context, id int64) error

	// 埋点失败重试队列管理（管理端查看/重试，analytics_outbox 已落库，设计见
	// docs/tracking-design.md §6.1）。ListAnalyticsOutbox 按状态分页返回排队事件，
	// status 为空表示全部。
	ListAnalyticsOutbox(ctx context.Context, status string, limit, offset int) ([]analytics.QueuedEvent, int, error)
	// RetryAnalyticsEvent 手动重试 dropped 或尚未进入租约/退避的 pending 事件；
	// 不存在、已投递或正在处理中返回 ErrNotFound。
	RetryAnalyticsEvent(ctx context.Context, id int64) error
}
