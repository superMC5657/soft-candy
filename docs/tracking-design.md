# 埋点上报设计（tracking-design）

> 状态：已实现基础版（首个接入方已真实上报）
> 更新日期：2026-08-25
> 适用范围：soft-candy 后端接收各桌面应用埋点，当前以 image-viewer（看图王）为第一个接入方——
> 客户端已按本文档协议实现并正常退出时真实上报（接入记录见 `docs/project-status.md` 2.16）。

## 1. 设计目标

- 所有应用共用同一个埋点入口，不按应用重复开接口。
- 不同应用使用自己的解析组件，服务端按 `appSlug` 分发。
- 新增应用不需要改路由，只需要实现并注册一个 `Component`。
- 当前阶段先打印日志，后续可以平滑替换为落库、看板或第三方分析平台。

## 2. 设计模式：统一入口 + 组件注册表

核心模式是“适配器 + 注册表”：

```text
image-viewer ──┐
app-b ────────┼─→ POST /api/v1/apps/{slug}/analytics
app-c ────────┘
                     │
                     ▼
           API Handler：app 校验 / JSON 校验 / 1MB 限制
                     │
                     ▼
           analytics.Registry（按 appSlug 分发）
                     │
       ┌─────────────┴─────────────┐
       ▼                           ▼
  image-viewer Component      默认 Logger
       │                           │
       ▼                           ▼
   解析并打印日志              打印原始负载
```

为什么这样设计：

- 客户端只依赖一个稳定的 REST 接口，不依赖服务端内部实现。
- 服务端不把某个应用的 payload 结构散落到 handler 或 store 中。
- 每个应用可以独立扩展自己的解析、校验、日志格式或后续落库逻辑。
- 未注册应用仍然可用，默认组件会打印原始负载，方便联调。

## 3. 核心代码契约

组件接口位于 `internal/analytics`：

```go
type Request struct {
	AppSlug string
	Payload []byte
}

type Component interface {
	Name() string
	Handle(ctx context.Context, req Request) error
}
```

`Registry` 负责按应用分发：

```go
registry := analytics.NewRegistry(analytics.NewLogger())
registry.Register("image-viewer", analytics.NewImageViewer())
```

- `Register(appSlug, component)`：为指定应用注册解析组件。
- `Handle(ctx, req)`：按 `req.AppSlug` 找到组件并调用。
- 找不到组件时回退到默认 `Logger`，只打印原始负载。

## 4. 已有应用 image-viewer 的处理方式

image-viewer 当前在正常退出时上报一次会话统计，路径为：

```text
POST /api/v1/apps/image-viewer/analytics
```

服务端处理链路：

1. 校验 `image-viewer` 应用存在。
2. 限制请求体不超过 1MB，并要求是 JSON 对象。
3. `Registry` 分发到 `analytics.ImageViewer` 组件。
4. 组件按 `ImageViewerPayload` 解析并打印日志。
5. 返回 `{ "ok": true }`。

image-viewer 当前负载字段：

| 字段 | 说明 |
|---|---|
| `deviceId` | 设备标识 |
| `licenseStatus` | `pro` / `free` |
| `version` | 应用版本 |
| `os` / `arch` | 系统与架构 |
| `sessionStart` / `sessionEnd` | 会话起止时间 |
| `imagesViewed` | 读图总次数 |
| `uniqueImages` | 去重图片数 |
| `formats` | 格式分布 |
| `foldersViewed` | 浏览文件夹数 |
| `cacheLevel` | 缓存等级 |

当前日志示例：

```text
[analytics][image-viewer] app=image-viewer deviceId=dev-1 licenseStatus=free version=0.3.3 os=Windows 11 Pro (build 26100) arch=x86_64 sessionStart=100 sessionEnd=160 duration=60s imagesViewed=2 uniqueImages=1 foldersViewed=1 cacheLevel=0 formats=map[jpg:2]
```

这个组件目前只解析和打印，不做持久化；image-viewer 客户端协议不需要改动。

## 5. 不同应用如何扩展能力

新增一个应用只需要四步：

1. 确定应用的 `slug` 和埋点 payload schema。
2. 实现一个 `Component`。
3. 在 `main.go` 中注册。
4. 客户端向 `/api/v1/apps/{slug}/analytics` 上报。

示例：

```go
type MyAppPayload struct {
	UserAction string `json:"userAction"`
	Count      int    `json:"count"`
}

type MyAppComponent struct{}

func (c *MyAppComponent) Name() string {
	return "my-app"
}

func (c *MyAppComponent) Handle(ctx context.Context, req analytics.Request) error {
	var p MyAppPayload
	if err := json.Unmarshal(req.Payload, &p); err != nil {
		return fmt.Errorf("解析 my-app 埋点失败: %w", err)
	}
	log.Printf("[analytics][my-app] action=%s count=%d", p.UserAction, p.Count)
	return nil
}
```

注册：

```go
server.Analytics.Register("my-app", &MyAppComponent{})
```

同一路由会继续接收新应用，不需要修改 API 层。

## 6. 能力演进路径

当前能力：

- 接收 `/api/v1/apps/:slug/analytics`。
- 按应用分发到组件。
- image-viewer 解析并打印日志。
- 默认 Logger 兜底。
- **image-viewer 客户端已真实接入**（`src-tauri/src/analytics.rs`，Tauri 2）：正常退出时
  `ExitRequested` 阻塞上报、3s 超时、只上报聚合统计不上报路径（隐私单测兜底），
  负载与 `internal/analytics` 的 `ImageViewerPayload` 字段一致。

后续演进：

- 把不同应用的事件统一映射为 canonical event。
- 增加 `tracking_events` 表或按应用独立落库。
- 增加 Sink 层，投递到 PostgreSQL、外部分析平台或 Webhook。
- 增加本地队列和失败重试，避免退出上报或瞬时网络问题丢数据。
- 增加 per-app token、频率限制和服务端字段校验。

## 7. 当前边界

- 应用不存在或已下架时返回 `404 APP_NOT_FOUND`。
- 请求体不是 JSON 对象或读取失败时返回 `400 INVALID_ANALYTICS`。
- 单次埋点超过 1MB 时返回 `413 PAYLOAD_TOO_LARGE`。
- 组件处理失败时返回 `502 ANALYTICS_PROCESSING_FAILED`。
- 尚未落库、尚未重试、尚未做埋点鉴权。
