# 埋点上报设计（tracking-design）

> 状态：基础版 + 落库/看板/鉴权限流/导出/失败重试队列/留存分析已实现
> 更新日期：2026-08-31
> 适用范围：soft-candy 后端接收各桌面应用埋点。已接入：image-viewer（看图王，第一个接入方，
> 客户端已按本文档协议实现并正常退出时真实上报，接入记录见 `docs/project-status.md` 2.16）、
> zffmpeg（第二个接入方，走通用 Session 组件，见 §4.1）。
> canonical event 已落库 `tracking_events`，管理后台提供数据看板（见 `.scratch/analytics-dashboard/spec.md`）。

## 1. 设计目标

- 所有应用共用同一个埋点入口，不按应用重复开接口。
- 不同应用使用自己的解析组件，服务端按 `appSlug` 分发。
- 新增应用不需要改路由，只需要实现并注册一个 `Component`。
- 当前阶段先打印日志，后续可以平滑替换为落库、看板或第三方分析平台。

## 2. 设计模式：统一入口 + 组件注册表

核心模式是“适配器 + 注册表”：

```text
image-viewer ──┐
zffmpeg ───────┼─→ POST /api/v1/apps/{slug}/analytics
app-c ─────────┘
                     │
                     ▼
           API Handler：app 校验 / JSON 校验 / 1MB 限制
                     │
                     ▼
           analytics.Registry（按 appSlug 分发）
                     │
       ┌─────────────┼─────────────┐
       ▼             ▼             ▼
  image-viewer    Session       默认 Logger
  Component    （zffmpeg 等
       │        公共协议应用）        │
       ▼             ▼             ▼
   解析并打印日志  解析公共字段     打印原始负载
                  并落库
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
registry.Register("zffmpeg", analytics.NewSession()) // 通用会话组件，见 §4.1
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

这个组件解析公共字段与自有字段、打印日志并落库 canonical Event（Sink 链路见 §6.1）；image-viewer 客户端协议不需要改动。

## 4.1 已有应用 zffmpeg 的处理方式（2026-08-31 已接入 ✅）

zffmpeg 与 image-viewer 使用相同的公共会话协议（`deviceId` / `licenseStatus` / `version` /
`os` / `arch` / `sessionStart` / `sessionEnd`），另带应用自有字段（`events` 页面访问、
`presets`、`jobsAdded`、`ffmpegDownloaded` 等）。上报路径：

```text
POST /api/v1/apps/zffmpeg/analytics
```

服务端处理链路：

1. 校验 `zffmpeg` 应用存在（配置了 `analytics_token` 则校验 Bearer token）。
2. 限制请求体不超过 1MB，并要求是 JSON 对象。
3. `Registry` 分发到通用 `analytics.Session` 组件（`internal/analytics/session.go`）。
4. 组件按 `SessionPayload` 解析公共字段并打印日志，产出 canonical Event 落库
   `tracking_events`（与 image-viewer 共用 main.go 注入的 Sink：落库失败入
   `analytics_outbox` 排队重试）。
5. 返回 `{ "ok": true }`。

日志示例：

```text
[analytics][session] app=zffmpeg deviceId=0b8522fa-… licenseStatus=pro version=0.3.0 os=Windows 10 (19045) arch=x86_64 sessionStart=1788114825 sessionEnd=1788114825 duration=0s
```

**自有字段的处理**：`SessionPayload` 只声明公共字段，应用自有字段由 `encoding/json`
自然忽略、不参与看板聚合，但完整原始 payload 原样存入 `tracking_events.payload`
（JSONB），后续需要页面访问等统计时随时可用 SQL（`payload->'events'`）或新增
`byFeature` 维度分析，不丢数据。**数据库零改动**——公共字段进规范列，差异由 JSONB 承载。

**为什么抽通用组件**：zffmpeg 是第二个接入方，公共字段与 image-viewer 完全一致；
再照抄一份专用组件只会重复解析代码。今后协议相同的新应用接入只需在 `main.go`
注册一行 `Register("<slug>", analytics.NewSession())`；协议差异较大的应用仍应编写
专用 Component（见 §5）。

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
- image-viewer 解析并落库；zffmpeg 走通用 Session 组件解析公共字段并落库（见 §4.1）。
- 默认 Logger 兜底。
- **image-viewer 客户端已真实接入**（`src-tauri/src/analytics.rs`，Tauri 2）：正常退出时
  `ExitRequested` 阻塞上报、3s 超时、只上报聚合统计不上报路径（隐私单测兜底），
  负载与 `internal/analytics` 的 `ImageViewerPayload` 字段一致。

后续演进（部分已落地，见 6.1）：

- ✅ 把不同应用的事件统一映射为 canonical event（`internal/analytics.Event` + `EventSink`）
- ✅ 增加 `tracking_events` 表落库（通用字段 + payload JSONB 保留原始负载）
- ✅ 管理端数据看板（`GET /api/v1/admin/analytics/summary` + `/admin/analytics` 页面，
  `.scratch/analytics-dashboard/spec.md`）
- ✅ per-app token 埋点鉴权与频率限制（见 §6.1；服务端字段校验随组件解析实现）
- ✅ 本地队列和失败重试（analytics_outbox，见 §6.1；落库失败入队、worker 退避重试、管理端查看/重试）
- ✅ 按日留存分析（`GET /admin/analytics/retention`，cohort = 设备首次活跃日的每日留存表格，见 §6.1）
- ~~增加 Sink 层，投递到 PostgreSQL、外部分析平台或 Webhook~~（明确不做，见本仓库
  `docs/project-status.md` §4.7：埋点仅服务本店管理看板，不向第三方分析平台投递）

> 已确认不再纳入的演进项：**Web/Wails 埋点 SDK**（客户端按 `docs/api-for-app/soft-candy-integration-guide.md`
> 第 4 节埋点协议直接 HTTP 上报即可，image-viewer 已按此接入，见 §2.16）与**外部 Sink 投递**
> （外部分析平台 / Webhook）。看板侧维度增强（留存分析，见 §6.1）已落地；
> 后续埋点演进只剩新客户端接入各自的解析组件与按需新增维度。

## 6.1 落库/看板与失败重试队列（2026-08-27 已实现 ✅）

canonical event 落库链路：

```text
POST /api/v1/apps/{slug}/analytics
        │
        ▼
API Handler：校验 app（注入 AppID）/ JSON 校验 / 1MB 限制
        │
        ▼
analytics.Registry（按 appSlug 分发）
        │
        ▼
组件：解析 → 打印日志 → 产出 canonical Event
（image-viewer Component；Session Component——zffmpeg 等公共协议应用，见 §4.1）
        │
        ▼
EventSink（main 注入）→ store.RecordTrackingEvent → tracking_events 表
```

- `tracking_events` 表：`app_id`（外键级联）/ `event_type` / `device_id` / `license_status` /
  `version` / `os` / `arch` / `event_at` / `received_at` / `payload`（JSONB 原始负载）
- **存储设计（维持单表）**：所有产品共用一张 `tracking_events`，按 `app_id` + 索引
  `(app_id, received_at)` 区分与查询，**不按产品分表**——canonical 字段对所有产品统一，
  全量聚合（看板/导出）直接 `GROUP BY` 无需 `UNION ALL`，新产品接入与迁移零成本；
  各产品差异由 `payload JSONB` 承载。数据量达到千万级后再演进为 PostgreSQL 分区表
  （按 `app_id` 或 `received_at` 分区，逻辑查询不变、物理分块存储）。
- **落库尽力而为**：解析失败返回 502；落库失败只记日志不阻塞客户端（存储故障不应拖累上报）
- **管理端看板**：`GET /api/v1/admin/analytics/summary?app=&days=`，返回
  概览数字（会话/活跃设备/Pro/Free）、每日趋势（北京时间自然日、零值补齐）、
  按授权状态/版本/系统/架构分组（通用字段，全部产品可一起比较）；功能使用分布
  （`byFeature`，来自各产品自定义 payload 字段，当前仅 image-viewer 上报 `formats`）
  **仅在选定具体产品时展示**——各产品自定义功能维度语义不同（如图片格式 vs 创建消息数），
  不可跨产品混排，全量视图隐藏该卡片；API 在未指定 `app` 时仍按 `appSlug/格式` 拆桶，
  防止同名键被相加。前端 `/admin/analytics` 页面展示概览卡片 + 纯 CSS 柱状图 + 分布表。
- **导出（2026-08-26 补齐）**：`GET /api/v1/admin/analytics/export?app=&days=` 按看板同口径导出 CSV，
  前端「导出 CSV」按钮直接下载。
- **留存分析（2026-08-28 补齐）**：`GET /api/v1/admin/analytics/retention?app=&days=`，
  cohort 口径 = **设备首次活跃日**（该设备在 `tracking_events` 中最早的 `received_at` 自然日），
  非"首次会话/注册"——image-viewer 只在退出时上报会话统计，没有独立注册事件，首次活跃日即新增设备日；
  `days` 控制 cohort 日窗口（今天零点往前 `days-1` 天，与看板一致），窗口内每天一行（零 cohort 日期补齐），
  列为 cohort 设备数 + 第 1/3/7/14/30 天仍活跃的设备数与留存率（百分比，1 位小数，四舍五入；
  留存率 = 留存设备数 / cohort 设备数 × 100）。未到期（cohort 日 + N 在未来）的观察点不返回，
  前端显示 "—"；零 cohort 日期行返回空 `retention`，各留存列同样显示 "—"；
  空 device_id 的事件不参与 cohort（与活跃设备口径一致）。
- **看板契约与窗口**：API 返回 camelCase JSON（`appSlug` / `days` / `totals` / `daily` /
  `byLicense` / `byVersion` / `byOS` / `byArch` / `byFeature`，数组元素为 `date`+`sessions` 或 `key`+`count`，
  `byFeature` 键为 `appSlug/格式`（未指定 `app` 时，防跨产品同名键相加）或纯格式名（指定 `app` 时）；
  管理端仅在选定具体 `app` 时展示 `byFeature`，全量视图隐藏）；
  概览、趋势与分组统一从北京时间自然日窗口（今天零点往前 `days-1` 天）起算，避免滚动窗口口径不一致。
  **时间口径（2026-08-31 起）**：全项目统一北京时间 `Asia/Shanghai`——Go 进程在 main.go 固定
  `time.Local`（内嵌 tzdata，不随宿主机漂移），postgres 容器设置 `TZ=Asia/Shanghai`（生产系统
  PostgreSQL 需配置 `timezone='Asia/Shanghai'`）；`timestamptz` 存绝对时刻，该口径只影响展示与
  `DATE_TRUNC` 按日切分
- **埋点鉴权与限流（2026-08-25 随邮件队列一起补齐）**：管理后台产品列表「埋点 Token」按钮
  生成 32 字节随机 hex token（`POST /admin/apps/{slug}/analytics-token`），存储于
  `apps.analytics_token`；产品配置 token 后上报必须携带 `Authorization: Bearer <token>`，
  缺失/错误返回 `401 UNAUTHORIZED`，旧 token 生成即失效；token 为空的产品不校验（兼容已接入客户端）。
  管理端交互（2026-08-31）：无 token 的产品点击按钮直接生成；已有 token 的产品点击后先弹确认框
  （提示旧 token 立即失效、客户端上报 401），须手动点击「重新生成」才真正重置，防误触。
  限流：单产品单 IP 滑动窗口每分钟最多 60 次，超出 `429 RATE_LIMITED`（内存实现，单机部署足够）。
  公开接口（`GET /apps` / `GET /apps/{slug}`）返回前剥离 token，仅管理端可见。
- **失败重试队列（2026-08-27 补齐）**：`tracking_events` 落库失败不再只是忽略——事件先写入
  `analytics_outbox`（`app_id` 外键级联 / canonical 字段 / `attempts` / `status` / `next_at` /
  `last_error` / `created_at` / `sent_at`），后台 worker 用 `FOR UPDATE SKIP LOCKED` 原子认领
  到期事件重新投递 `tracking_events`，失败按指数退避重试（1s → 2s → 4s …，上限 5 分钟，
  `MaxAttempts` 默认 5，超出置 `dropped`），进程重启/崩溃不丢排队中事件（模式对齐邮件 outbox，
  见 `docs/adr/0002-persistent-mail-outbox.md` 与 `docs/adr/0005-analytics-outbox.md`）；
  `MemoryStore` / `PostgresStore` 双实现，管理端「埋点队列」页面
  （`GET /api/v1/admin/analytics/outbox?status=&limit=&offset=` + `POST /admin/analytics/outbox/{id}/retry`）
  可查看 pending / sent / dropped、失败原因并手动重试；手动重试仅对 `dropped` 或尚未进入
  租约/退避的 `pending` 生效（不重置在途租约，避免并发重复投递）。
  重放投递沿用首次入队的 `received_at`（不把重试成功时间写入 `tracking_events`），避免看板
  自然日聚合被重试时间污染；管理端列表不回传 `payload` 大字段（Postgres / Memory 同语义）。
  边界：落库与入队同故障面（如数据库整体不可用）时数据仍会丢，埋点保持尽力而为语义，
  不阻塞客户端上报。

## 7. 当前边界

- 应用不存在或已下架时返回 `404 APP_NOT_FOUND`。
- 请求体不是 JSON 对象或读取失败时返回 `400 INVALID_ANALYTICS`。
- 单次埋点超过 1MB 时返回 `413 PAYLOAD_TOO_LARGE`。
- 产品配置了 `analytics_token` 后，缺失或错误 token 返回 `401 UNAUTHORIZED`（见 §6.1）。
- 单产品单 IP 每分钟超过 60 次上报返回 `429 RATE_LIMITED`（见 §6.1）。
- 组件处理失败时返回 `502 ANALYTICS_PROCESSING_FAILED`。
- 已落库 `tracking_events`（canonical event）；落库失败自动进入 `analytics_outbox` 排队重试
  （worker 退避重试、管理端可查看/手动重试，见 §6.1），落库与入队同故障面时仍只记日志不阻塞上报。
