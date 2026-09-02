// Package analytics 提供应用埋点接收的扩展点。
//
// 所有应用统一走通用会话组件（Session 作为 Registry 的 fallback）解析公共字段落库；
// 协议差异较大的应用才需要新增专用 Component 并按 slug 注册。
package analytics

import (
	"context"
	"sync"
)

// MaxBodyBytes 是单个埋点请求的最大体积。
const MaxBodyBytes = 1 << 20

// Request 是传给埋点组件的数据。
type Request struct {
	AppSlug string
	AppID   int64 // 应用 ID，handler 校验产品存在后注入，供落库关联
	Payload []byte
}

// Component 是按应用扩展的埋点解析组件。
type Component interface {
	Name() string
	Handle(ctx context.Context, req Request) error
}

// Registry 按 appSlug 分发埋点请求；未注册的应用使用默认 logger。
type Registry struct {
	mu       sync.RWMutex
	byApp    map[string]Component
	fallback Component
}

func NewRegistry(fallback Component) *Registry {
	if fallback == nil {
		fallback = NewLogger()
	}
	return &Registry{
		byApp:    map[string]Component{},
		fallback: fallback,
	}
}

func (r *Registry) Register(appSlug string, c Component) {
	if r == nil || c == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.byApp[appSlug] = c
}

func (r *Registry) Handle(ctx context.Context, req Request) error {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	c, ok := r.byApp[req.AppSlug]
	r.mu.RUnlock()
	if !ok {
		c = r.fallback
	}
	return c.Handle(ctx, req)
}
