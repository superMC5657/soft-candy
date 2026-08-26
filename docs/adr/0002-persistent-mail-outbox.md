# ADR-0002: 持久化邮件队列（mail outbox）

Status: Accepted
Date: 2026-08-26

## Context

支付回调、补发和退款路径需要发信；SMTP 慢或进程崩溃不应导致已入队的邮件丢失，也不应阻塞 HTTP 调用。

## Decision

- `Send` 先把邮件写入 `mail_outbox` 并立即返回。
- 后台 worker 通过 `FOR UPDATE SKIP LOCKED` 原子认领到期邮件，并把 `next_at` 推进为租约。
- 失败按指数退避重试，超过上限置 `dropped`；重启后遗留 `pending` 邮件可继续发送。
- 管理端提供查看和手动重试能力。
- 手动重试只对 `dropped`，或尚未进入租约/退避的 `pending` 生效；不会重置在途租约。

## Consequences

- 多 worker 不会重复认领同一封邮件；崩溃后租约到期可恢复。
- 手动重试不会让已认领邮件立即可被再次认领，避免同一封邮件被并发发送两次。
- 邮件状态、尝试次数和最近错误可审计。
- 邮件仍是辅助送达通道，页面展示为主；队列落库失败会反馈给调用方。
