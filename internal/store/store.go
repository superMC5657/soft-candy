package store

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotFound     = errors.New("not found")
	ErrNotPending   = errors.New("order not pending")
	ErrNotPaid      = errors.New("order not paid")
	ErrDuplicate    = errors.New("duplicate entry")
	ErrDuplicateCDK = errors.New("cdk already exists for order")
)

type Feature struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

type App struct {
	ID          int64     `json:"-"`
	Slug        string    `json:"slug"`
	Name        string    `json:"name"`
	Category    string    `json:"category"`
	Tagline     string    `json:"tagline"`
	Description string    `json:"description"`
	Price       float64   `json:"price"`
	Accent      string    `json:"accent"`
	DownloadURL string    `json:"downloadUrl"`
	OnSale      bool      `json:"onSale"`
	Features    []Feature `json:"features"`
}

type Order struct {
	ID        int64      `json:"-"`
	OrderNo   string     `json:"orderNo"`
	AppID     int64      `json:"-"`
	AppSlug   string     `json:"appSlug"`
	AppName   string     `json:"appName"`
	Email     string     `json:"email"`
	Price     float64    `json:"price"`
	Status    string     `json:"status"` // pending | paid | expired | refunded
	CDK       string     `json:"cdk,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
	PaidAt    *time.Time `json:"paidAt,omitempty"`
}

type Version struct {
	AppSlug     string    `json:"appSlug"`
	Version     string    `json:"version"`
	Platform    string    `json:"platform"`
	Channel     string    `json:"channel"`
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

	CreateCDK(ctx context.Context, orderID, appID int64, code string) error
	GetCDKByOrder(ctx context.Context, orderID int64) (string, error)

	// 管理后台（共识第 6 节）
	ListAllApps(ctx context.Context) ([]App, error) // 含已下架
	CreateApp(ctx context.Context, app *App) error
	UpdateApp(ctx context.Context, app *App) error // 按 slug 更新（含上下架）并整体替换 features
	ListOrders(ctx context.Context, f OrderFilter) ([]Order, int, error)
	RevokeCDKsByOrder(ctx context.Context, orderID int64) error
	MarkOrderRefunded(ctx context.Context, orderNo string) error

	// 版本分发（共识第 4 节）
	PublishVersion(ctx context.Context, v *Version) error
	LatestVersion(ctx context.Context, slug, platform, channel string) (*Version, error)
	ListVersions(ctx context.Context, slug string) ([]Version, error)
}
