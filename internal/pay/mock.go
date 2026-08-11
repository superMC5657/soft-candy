package pay

import (
	"context"
	"errors"
	"net/http"
)

// MockProvider 本地联调用：payUrl 指向站内模拟收银台（前端 /mock-pay 页面），
// "支付成功"由前端调用 POST /api/v1/mock/pay/{orderNo} 模拟回调。
type MockProvider struct {
	SiteBaseURL string
}

func (m *MockProvider) Name() string { return "mock" }

func (m *MockProvider) Create(_ context.Context, req CreateRequest) (*CreateResult, error) {
	return &CreateResult{PayURL: m.SiteBaseURL + "/mock-pay/" + req.OrderNo}, nil
}

// ParseNotify 不适用：mock 模式下不存在第三方回调
func (m *MockProvider) ParseNotify(_ *http.Request) (*NotifyResult, error) {
	return nil, errors.New("mock 渠道不支持异步回调")
}

// Refund 不适用：mock 模式下没有真实资金流，直接返回成功
func (m *MockProvider) Refund(_ context.Context, _ RefundRequest) error {
	return nil
}
