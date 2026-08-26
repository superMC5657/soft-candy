# ADR-0005: 埋点失败重试队列（analytics outbox）

Status: Accepted
Date: 2026-08-27

## Context

`POST /api/v1/apps/{slug}/analytics` 的 canonical 事件落库 `tracking_events` 失败时
原实现只记日志忽略（尽力而为），没有本地队列与失败重试：瞬时数据库故障、网络抖动
或部署切换都会静默丢埋点，且无任何审计痕迹。需要补齐与邮件 outbox（ADR-0002）
对称的持久化重试能力。

## Decision

- 正常路径不变：送入 `directSink` 直接写 `tracking_events`，成功即结束（避免每个事件
  都先写 outbox 再写目标表的两倍写放大——埋点量远大于邮件）。
- 落库失败才把事件写入 `analytics_outbox`（`app_id` 外键级联、canonical 字段 +
  `attempts` / `status` / `next_at` / `last_error` / `created_at` / `sent_at`），立即返回
  不阻塞上报。
- 后台 worker 通过 `FOR UPDATE SKIP LOCKED` 原子认领到期事件，并把 `next_at` 推进为租约；
  失败按指数退避重试，超过上限置 `dropped`；重启后遗留 `pending` 事件继续投递。
- 落库与入队同故障面（如数据库整体不可用）时入队也失败，退化为旧行为：只记日志。
- 管理端提供查看和手动重试能力；手动重试只对 `dropped`，或尚未进入租约/退避的 `pending`
  生效，不重置在途租约。
- `MemoryStore` / `PostgresStore` 双实现（Memory 便于本地联调与管理端页面开发，重启即丢）。

## Consequences

- 瞬时故障不丢埋点：事件排队重试直至成功或超限丢弃，状态/尝试次数/最近错误可审计。
- 多 worker 不会重复认领同一事件；崩溃后租约到期可恢复；手动重试不会让在途事件被并发投递两次。
- 管理端「埋点队列」页面可查看 pending / sent / dropped 并按需手动重试。
- 埋点仍是尽力而为：落库与入队同时失败时数据必然丢失，不阻塞客户端上报（客户端协议不变）。
- 列表接口不返回 payload 大字段（避免管理端流量放大），投递/认领路径才携带原始负载。