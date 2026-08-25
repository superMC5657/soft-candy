package store

import (
	"context"
	"errors"
	"time"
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
	ID                  int64     `json:"-"`
	Slug                string    `json:"slug"`
	Name                string    `json:"name"`
	Category            string    `json:"category"`
	Tagline             string    `json:"tagline"`
	Description         string    `json:"description"`
	Price               float64   `json:"price"`
	Accent              string    `json:"accent"`
	CoverImageURL       string    `json:"coverImageUrl"`
	DownloadURL         string    `json:"downloadUrl"`
	OnSale              bool      `json:"onSale"`
	ActivationLimit     int       `json:"activationLimit"`
	DefaultLicenseLevel string    `json:"defaultLicenseLevel"`
	Features            []Feature `json:"features"`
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
	ID          int64     `json:"id"`
	AppSlug     string    `json:"appSlug"`
	Name        string    `json:"name"`
	Label       string    `json:"label"`
	Description string    `json:"description"`
	PublicKey   string    `json:"publicKey"`
	PrivateKey  string    `json:"privateKey"`
	Features    []string  `json:"features"`
	Enabled     bool      `json:"enabled"`
	CreatedAt   time.Time `json:"createdAt"`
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
	// DeleteApp 物理删除产品（app_features/app_license_levels/app_versions 级联清理）。
	// 已有订单或激活码引用时返回 ErrAppHasReferences（保留交易审计）。
	DeleteApp(ctx context.Context, slug string) error
	ListOrders(ctx context.Context, f OrderFilter) ([]Order, int, error)
	// DeleteOrder 删除订单条目，pending / expired / refunded（未支付或已退款）可删，
	// 连带清理其激活码与设备绑定；已支付未退款订单返回 ErrOrderNotDeletable（保留售后审计）。
	DeleteOrder(ctx context.Context, orderNo string) error
	// RevokeCDKsByOrder 作废订单下所有激活码并记录原因，同时解绑其全部设备绑定
	// （共识第 6 节退款串联；replace 补发换码时旧码绑定一并清退）。
	RevokeCDKsByOrder(ctx context.Context, orderID int64, reason RevokeReason) error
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
	ListActivationsByCDK(ctx context.Context, cdkID int64) ([]Activation, error)
	UnbindActivation(ctx context.Context, id int64) error
	// UnbindDevice 按激活码+设备解绑（客户端 deactivate），不存在返回 ErrNotFound
	UnbindDevice(ctx context.Context, cdkID int64, deviceID string) error
}
