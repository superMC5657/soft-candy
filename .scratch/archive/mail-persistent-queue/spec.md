# 邮件持久化队列（outbox）✅

> 状态：已实现
> 更新日期：2026-08-26
> 需求来源：`docs/project-status.md` 2.14 / 2.19 的「失败重试的持久化队列」未完成项

## 需求

现有邮件异步队列（`internal/mail/queue.go`）的队列在内存中，进程退出/崩溃时未发送、未重试完的邮件会丢失。将其升级为数据库持久化队列：Send 先落库，worker 领取发送，失败退避重试，进程重启后未发邮件继续送达；邮件状态与重试历史可查。memory 模式（本地联调）保持内存队列不变。

## 已完成

- **数据表**：`sql/schema.sql` 新增 `mail_outbox`（`to_addr` / `subject` / `body` / `attempts` / `status` / `next_at` / `last_error` / `sent_at`），索引 `(status, next_at)`；状态机 `pending → sent / dropped`
- **抽象**：`internal/mail/outbox.go` 定义 `mail.Outbox` 接口（`Enqueue` / `ClaimDue` / `MarkSent` / `MarkFailed`）与 `QueuedMail`；`internal/store/postgres_outbox.go` 用 `FOR UPDATE SKIP LOCKED` 原子认领并把 `next_at` 推进为租约——多 worker 不重复发、崩溃后租约到期可被重新认领，既不丢也不卡死
- **队列**：`internal/mail/persistent.go` 新增 `PersistentQueue`（实现 `Sender`）：`Send` 先 `Enqueue` 落库立即返回并非阻塞唤醒 worker；后台周期性 `ClaimDue` → 发送 → `MarkSent` / `MarkFailed`（指数退避，超限置 `dropped` 并回调 `OnDropped`）；`Close` 停止接收、等待 worker 退出，未发邮件留库下次续发；退避/丢弃参数复用 `QueueConfig`（新增 `Lease` 默认 1 分钟、`PollInterval` 默认 1 秒，仅持久化队列使用）
- **装配**：`main.go` postgres 模式用 `NewPersistentQueue`（`PostgresStore` 作为 Outbox），memory 模式沿用内存 `NewQueue`；优雅关停 switch 处理两种队列
- **测试**：
  - `internal/mail/persistent_test.go`：内存 Outbox 驱动送达/退避重试成功/超限丢弃/关闭拒收/重启续发
  - `internal/store/postgres_outbox_test.go`：PG 集成（落库→认领→置 sent、租约防重复认领、失败退避与 dropped 终态）

## 顺带修复（既有缺陷，与本次功能无直接关联）

- `TestPGTrackingSummaryWindowStartsAtLocalDay`：漏设 `Payload` 触发 `tracking_events.payload` 非空约束；按空 `appSlug` 聚合受其它用例残留影响；自建产品未 `OnSale` 导致 `TrackingSummary` 按 slug 校验返回 `ErrNotFound`——补 `Payload`、改按 `app.Slug` 过滤、产品设 `OnSale: true`
- `TestQueueDropsAfterMaxAttempts` 与新增持久化队列丢弃用例：`OnDropped` 回写 `dropped` slice 与主 goroutine 读存在数据竞争（`-race` 检出），加 `sync.Mutex` 保护

## 补充（后续均闭环）

- 管理端查看/重放界面已随 2.22 A1 落地（`/admin/mail` 邮件队列列表/重试页面，2026-08-26，见 `docs/project-status.md` 2.22）
- 真实 SMTP 授权码实测已于 2026-08-25 前用户侧完成（成功送达收件箱，见 `.scratch/smtp-mail/spec.md`）
