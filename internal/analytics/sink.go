package analytics

import (
	"context"
	"time"
)

// Event 是规范化后的 canonical 埋点事件（设计见 docs/tracking-design.md 第 6 节演进路径）。
// 各应用组件解析自身 payload 后产出统一的 Event，再由注入的 EventSink 持久化；
// 通用字段供看板聚合，Payload 保留应用原始负载 JSON。
type Event struct {
	AppID         int64
	EventType     string    // 事件类型，当前统一为 session
	DeviceID      string    // 设备标识
	LicenseStatus string    // pro | free
	Version       string    // 应用版本
	OS            string    // 系统描述
	Arch          string    // 架构
	EventAt       time.Time // 事件发生时间（客户端上报）
	ReceivedAt    time.Time // 服务端接收时间；排队重放时保留首次接收时间
	Payload       []byte    // 应用原始负载（JSON 对象）
}

// EventSink 接收 canonical 事件并持久化（如写入 tracking_events 表），由 main 注入。
// sink 失败只记日志、不阻塞客户端上报：埋点是尽力而为，存储故障不应拖累客户端。
type EventSink func(ctx context.Context, e Event) error
