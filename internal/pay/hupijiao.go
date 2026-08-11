package pay

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// HupijiaoProvider 是虎皮椒（讯虎）聚合支付实现。
// 注意：本实现按虎皮椒公开接口文档编写，首次接入真实商户号时
// 必须用小额订单实测校验请求参数与验签逻辑。
type HupijiaoProvider struct {
	AppID     string
	Secret    string
	APIURL    string // 默认 https://api.xunhupay.com/payment/do.html
	RefundURL string // 默认 https://api.xunhupay.com/payment/refund.html
	HTTP      *http.Client
	Lang      string // zh
	WXAppID   string // 微信公众号支付场景才需要，MVP 用 H5/扫码，可留空
}

func (h *HupijiaoProvider) Name() string { return "hupijiao" }

func (h *HupijiaoProvider) httpClient() *http.Client {
	if h.HTTP != nil {
		return h.HTTP
	}
	return &http.Client{Timeout: 10 * time.Second}
}

func (h *HupijiaoProvider) Create(ctx context.Context, req CreateRequest) (*CreateResult, error) {
	params := map[string]string{
		"version":        "1.1",
		"appid":          h.AppID,
		"trade_order_id": req.OrderNo,
		"total_fee":      fmt.Sprintf("%.2f", req.Amount),
		"title":          req.Title,
		"return_url":     req.ReturnURL,
		"notify_url":     req.NotifyURL,
		"nonce_str":      req.OrderNo, // 订单号本身随机，直接复用
		"type":           "3",         // 3 = 支付宝（共识：虎皮椒个人身份走支付宝）
		"lang":           "zh",
	}
	params["sign"] = sign(params, h.Secret)

	form := url.Values{}
	for k, v := range params {
		form.Set(k, v)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, h.APIURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := h.httpClient().Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("请求虎皮椒失败: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var result struct {
		OpenID  string `json:"openid"`
		URL     string `json:"url"`
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
		Hash    string `json:"hash"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("解析虎皮椒响应失败: %w", err)
	}
	if result.ErrCode != 0 || result.URL == "" {
		return nil, fmt.Errorf("虎皮椒下单失败: %s", result.ErrMsg)
	}
	return &CreateResult{PayURL: result.URL}, nil
}

// Refund 发起全额退款。虎皮椒退款接口文档口径不一，
// 首次接入真实商户号时必须实测本方法（参数与响应字段）。
func (h *HupijiaoProvider) Refund(ctx context.Context, req RefundRequest) error {
	refundURL := h.RefundURL
	if refundURL == "" {
		refundURL = "https://api.xunhupay.com/payment/refund.html"
	}

	params := map[string]string{
		"version":        "1.1",
		"appid":          h.AppID,
		"trade_order_id": req.OrderNo,
		"refund_amount":  fmt.Sprintf("%.2f", req.Amount),
		"nonce_str":      req.OrderNo,
		"lang":           h.Lang,
	}
	params["sign"] = sign(params, h.Secret)

	form := url.Values{}
	for k, v := range params {
		form.Set(k, v)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, refundURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := h.httpClient().Do(httpReq)
	if err != nil {
		return fmt.Errorf("请求虎皮椒退款失败: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}

	var result struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return fmt.Errorf("解析虎皮椒退款响应失败: %w", err)
	}
	if result.ErrCode != 0 {
		return fmt.Errorf("虎皮椒退款失败: %s", result.ErrMsg)
	}
	return nil
}

// ParseNotify 校验异步回调签名。虎皮椒回调为 application/x-www-form-urlencoded，
// 验签规则：除 sign/hash 外的非空参数按 key 字典序拼接 a=b&… + appsecret 后取 md5。
func (h *HupijiaoProvider) ParseNotify(r *http.Request) (*NotifyResult, error) {
	if err := r.ParseForm(); err != nil {
		return nil, fmt.Errorf("解析回调参数失败: %w", err)
	}
	params := map[string]string{}
	for k := range r.PostForm {
		params[k] = r.PostFormValue(k)
	}

	callbackSign, ok := params["sign"]
	if !ok {
		return nil, fmt.Errorf("回调缺少 sign")
	}
	delete(params, "sign")
	delete(params, "hash")

	if callbackSign != sign(params, h.Secret) {
		return nil, fmt.Errorf("回调验签失败")
	}

	orderNo := params["trade_order_id"]
	if orderNo == "" {
		return nil, fmt.Errorf("回调缺少 trade_order_id")
	}
	return &NotifyResult{
		OrderNo: orderNo,
		Paid:    params["trade_status"] == "complete",
	}, nil
}

// sign 计算签名：非空参数按 key 字典序拼接为 a=b&c=d，追加 appsecret 后 md5
func sign(params map[string]string, secret string) string {
	keys := make([]string, 0, len(params))
	for k, v := range params {
		if v == "" || k == "sign" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var sb strings.Builder
	for i, k := range keys {
		if i > 0 {
			sb.WriteByte('&')
		}
		sb.WriteString(k)
		sb.WriteByte('=')
		sb.WriteString(params[k])
	}
	sb.WriteString(secret)

	sum := md5.Sum([]byte(sb.String()))
	return hex.EncodeToString(sum[:])
}
