package pay

import (
	"context"
	"net/http"
)

// Provider 是支付渠道抽象（共识第 5 节：预留接口抽象层，日后可切支付宝官方）。
// 实现：mock（本地联调）、hupijiao（虎皮椒聚合支付）。
type Provider interface {
	// Create 创建支付，返回用户跳转的收银台 URL
	Create(ctx context.Context, req CreateRequest) (*CreateResult, error)
	// ParseNotify 解析并校验异步回调（验签），返回业务订单号
	ParseNotify(r *http.Request) (*NotifyResult, error)
	// Refund 发起退款（共识第 6 节：一键退款链的第一步）
	Refund(ctx context.Context, req RefundRequest) error
	// Name 返回渠道名：mock | hupijiao
	Name() string
}

type CreateRequest struct {
	OrderNo   string
	Amount    float64
	Title     string
	ReturnURL string // 支付完成后浏览器回跳地址（前端订单结果页）
	NotifyURL string // 异步回调地址（服务端）
}

type RefundRequest struct {
	OrderNo string
	Amount  float64
}

type CreateResult struct {
	PayURL string
}

type NotifyResult struct {
	OrderNo string
	Paid    bool
}
