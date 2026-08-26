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
