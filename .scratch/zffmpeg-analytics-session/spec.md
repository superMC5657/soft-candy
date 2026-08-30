# zffmpeg 埋点接入通用 Session 组件，看板可见 ✅

> 状态：已实现
> 更新日期：2026-08-31

## 需求

zffmpeg 客户端已按 `docs/api-for-app/soft-candy-integration-guide.md` 第 4 节埋点协议真实上报，
服务端日志能看到 `[analytics] app=zffmpeg payload=...`，但数据看板查不到 zffmpeg 的任何会话。

根因：`main.go` 只给 image-viewer 注册了解析组件，zffmpeg 走默认 Logger（只打印原始负载，
不落库 `tracking_events`），看板聚合查不到数据。

## 设计决策

- **通用 Session 组件**（`internal/analytics/session.go`）：只解析与 image-viewer 一致的
  公共字段（deviceId / licenseStatus / version / os / arch / sessionStart / sessionEnd），
  产出 canonical Event 走与 image-viewer 相同的 Sink 链路（directSink 失败 →
  `analytics_outbox` 排队重试）。协议相同的新应用今后只需在 main.go 注册一行。
- **自有字段只落库不聚合**：zffmpeg 的 `events` / `presets` / `ffmpegDownloaded` 等自有字段
  不在 `SessionPayload` 中声明，完整原始 payload 原样存 `tracking_events.payload`（JSONB），
  后续按需用 SQL 或新增 byFeature 维度分析；本次不改看板聚合 SQL（byFeature 仍只聚合 formats）。
- **数据库零改动**：公共字段进规范列，产品差异由 payload JSONB 承载（维持单表设计，
  见 `docs/tracking-design.md` §6.1）。

## 已完成

- `internal/analytics/session.go`：通用 Session 组件（解析公共字段、打印
  `[analytics][session]` 日志、产出 canonical Event）
- `main.go`：提取共享 sink 闭包（image-viewer / zffmpeg 共用），注册 `zffmpeg` → Session
- `internal/analytics/session_test.go`：日志字段、canonical Event 字段、未知字段容忍、
  非法 JSON 拒绝四组单测；`go test ./...` 全绿
- `docs/tracking-design.md`：新增 §4.1（zffmpeg 接入与通用组件设计），更新注册表示例、
  分发图与落库链路图
- 客户端（zffmpeg）、看板前端、数据库 schema 均零改动

## 未做 / 后续

- zffmpeg 自有字段（页面访问 events、presets、ffmpegDownloaded 等）进看板 byFeature：
  需求未到，暂不做；数据已在 payload JSONB 中，随时可加。
