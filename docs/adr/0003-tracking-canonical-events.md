# ADR-0003: 埋点统一入口与 canonical event

Status: Accepted
Date: 2026-08-26

## Context

多个桌面应用需要上报埋点，但各应用负载格式不同；直接为每个应用写专用路由会阻碍扩展，
也不能统一做鉴权、限流和看板聚合。

## Decision

- 所有应用共用 `POST /api/v1/apps/:slug/analytics`。
- 服务端按 slug 分发到 `analytics.Component`，组件把应用负载解析为 canonical `Event`。
- `tracking_events` 同时保存通用字段与原始 `payload JSONB`，管理端按统一字段聚合。
- 产品可配置 per-app token；单产品单 IP 限流 60 次/分钟。

## Consequences

- 新应用只需实现并注册一个组件，不改路由。
- 落库失败不阻塞客户端上报（尽力而为），看板只反映已接收数据。
- 原始负载保留便于后续扩展深度分析或导出。

## Amendment (2026-08-31): 全应用统一 Session 组件，slug 无关化

- 取消对"按 slug 分发专用组件"的依赖：`analytics.Session` 成为唯一内置组件并作为
  Registry 的 fallback（`main.go` 注入带 Sink 的实例），任意 slug 上报都解析公共字段落库
  `tracking_events`；按 slug 注册的专用组件删除。
- 动因：slug 是产品主键（管理接口不可改），运营中产品标识仍可能变更（如直接改库），
  届时按 slug 注册的组件会失配，上报退化为 Logger 只打印不落库、
  数据静默丢失；统一组件后产品改名不再影响埋点链路。
- 自有字段继续由 `payload JSONB` 保留（当时的 byFeature 聚合已于 2026-09-01 随
  功能分布下线整体移除，见 `docs/project-status.md` 2.45）；
  公共字段类型错误从"Logger 静默吞掉"变为 `502 ANALYTICS_PROCESSING_FAILED`。
- 本决策其余部分（统一入口、canonical event、per-app token、限流、尽力而为落库）不变；
  详见 `docs/tracking-design.md` §6.2。
