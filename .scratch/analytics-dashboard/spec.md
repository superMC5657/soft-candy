# 应用埋点落库 + 管理端数据看板 ✅

> 状态：已实现（后续仍会改版，见「后续规划」）
> 更新日期：2026-08-27

## 需求

埋点接收接口已上线（首个接入方看图王 image-viewer 已真实上报），但事件只打印日志、不持久化，
无法做任何统计。需要补上数据闭环：canonical event 落库 + 管理端看板（简单统计）。

对应 `docs/tracking-design.md` 第 6 节「能力演进路径」：
- 把不同应用的事件统一映射为 canonical event
- 增加 `tracking_events` 表落库
- 管理端展示聚合统计

## 设计决策

- **canonical event + 原始负载并存**：`tracking_events` 表用通用字段（app / device / license /
  version / os / arch / event_at / received_at）支撑看板聚合，`payload JSONB` 完整保留应用原始负载，
  后续深入分析不丢数据
- **落库尽力而为**：组件解析失败仍返回 502；落库失败只记日志、不阻塞客户端上报——
  存储故障不应拖累客户端，埋点数据可接受少量丢失
- **看板零依赖**：前端不引入图表库，每日趋势用纯 CSS 柱状图
- **聚合窗口**：`now() - days 天` 滚动窗口，每日趋势按本地时区自然日分组并补齐零值日期

## 已完成

- `sql/schema.sql` 新增 `tracking_events` 表 + 索引（`app_id` 外键 `ON DELETE CASCADE`，
  删除产品时埋点级联清理）
- Store 接口新增：
  - `RecordTrackingEvent(ctx, *TrackingEvent)`：落库 canonical 事件
  - `TrackingSummary(ctx, appSlug, days)`：看板聚合（概览数字 / 每日趋势 / 按授权状态、版本、系统分组）；
    appSlug 为空统计全部，`days` 缺省 14（1..365），Postgres + Memory 双实现语义一致
- `internal/analytics` 新增 canonical `Event` + `EventSink`，`Request` 增加 `AppID`：
  - `receiveAnalytics` handler 校验产品存在后注入 `AppID`
  - image-viewer 组件解析后：打印日志 → 产出 canonical Event → 调用注入的 Sink 落库
  - `main.go` 将 image-viewer 的 Sink 接到 `store.RecordTrackingEvent`
- 管理后台 API：`GET /api/v1/admin/analytics/summary?app=<slug>&days=<1..365>`
  - 未认证 `401`；app 不存在 `404 APP_NOT_FOUND`；非法 days 回退默认 14
- 管理后台前端：新增「数据看板」页 `/admin/analytics`
  - 筛选器（产品下拉含「全部应用」+ 时间范围 7/14/30 天）
  - 概览卡片：会话总数 / 活跃设备 / Pro 会话 / Free 会话
  - 每日会话趋势：纯 CSS 柱状图（按最大会话数归一化，全 0 占位）
  - 分布表：按授权状态 / 版本 / 系统
- 测试：
  - `TestMemoryTrackingSummary`：聚合正确性、按 app 过滤、404、days 归一、窗口过滤
  - `TestPGTrackingEvents`：落库、全量/按 app 聚合、404、删除产品级联清理埋点
  - `TestAnalyticsPostRecordsEvent` / `TestAnalyticsPostUnknownApp` / `TestAdminAnalyticsSummary`：
    上报 → sink → 落库 → 聚合全链路；404；401；非法 days 回退
  - PG 集成测试在 Docker 上全量通过（8 用例）

## 未完成

- 留存分析已随 2.30 落地（cohort = 设备首次活跃日的每日留存表，2026-08-28）；
  ~~Web/Wails SDK 封装、外部平台导出~~已明确不做（见 `docs/project-status.md` §4.7）

## 后续规划（2026-08-28）

> 数据看板（`/admin/analytics`）**未来还会大改**，上文「已完成」只是当前快照，不代表最终形态。

已定的方向与已知会动的地方：

- **功能维度按产品隔离（已落地，2.29）**：功能使用分布（`byFeature`）仅在选定具体产品时展示
  该产品自己的功能字段（image-viewer 为图片格式浏览），全部应用视图隐藏不混排；API 全量口径
  按 `appSlug/格式` 拆桶防同名键相加。
- **留存分析（已落地，2.30）**：cohort = 设备首次活跃日的每日留存表（第 1/3/7/14/30 天设备数与留存率），
  未到期观察点不返回、前端显示 "—"；详见 `docs/tracking-design.md` §6.1。
- **新客户端接入**：速记鸭等接入后各自 payload 的功能字段（如创建消息数）语义不同，需要各自的
  服务端解析组件规范化，看板随之按产品扩展展示。
- **维度演进**：功能使用分布 / 按渠道等，待真实产品数据积累后按需增加。
