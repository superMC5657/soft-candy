# 邮件异步发信 + 埋点鉴权与限流 ✅

> 状态：已实现
> 更新日期：2026-08-25

## 需求

来自 `docs/project-status.md` §4 规划中工作的两项：

1. **邮件异步发信 + 失败重试**：支付成功/补发/退款邮件当前**同步** `Mail.Send`
   （`internal/api/api.go` settle、`admin.go` reissue/refund），SMTP 慢或失败会拖慢支付回调甚至丢信
2. **埋点鉴权 + 限流**：`docs/tracking-design.md` §6/§7 未做项——任何人知道 slug 即可伪造上报灌数据，
   无频率限制

## 设计决策

- **内存队列 + worker + 指数退避**：`mail.Queue` 包装底层 Sender，`Send` 只入队立即返回；
  单 worker 串行发送（SMTP 单连接最稳），失败按 1s→2s→4s… 指数退避重试，最多 5 次后丢弃记日志；
  `main.go` 统一接入，`console` / `smtp` 均生效；优雅关停先 drain 队列（5s 超时丢弃剩余）
- **队列丢弃语义**：队列满 / 进程退出时未发完的邮件丢弃——邮件只是辅助送达通道（页面展示为主），
  可接受；持久化队列（基于数据库）留作后续演进
- **埋点鉴权按产品开关**：`apps.analytics_token` 存 per-app token（空 = 不校验，兼容已接入客户端）；
  管理后台生成 32 字节随机 hex，旧 token 立即失效；公开接口返回前剥离 token
- **限流维度**：产品 + IP 复合键滑动窗口（复用 `ipLimiter` 加 `AllowKey`），单产品单 IP 每分钟 60 次，
  鉴权通过后才计数

## 已完成

- `internal/mail/queue.go`：`Queue`（Send 异步 / 指数退避重试 / 超限丢弃 / Close drain + 拒收）
- `internal/mail/queue_test.go`：异步送达参数完整、前 2 次失败第 3 次成功、超限只试 MaxAttempts 次、
  Close 排空 5 封并拒绝新邮件
- `main.go`：`mail.NewQueue` 接入 + 关停时 `q.Close(shutdownCtx)`
- `sql/schema.sql`：`apps.analytics_token` 幂等迁移
- Store：`App.AnalyticsToken`（`json:"analyticsToken,omitempty"`）+ `SetAnalyticsToken`（PG/Memory 双实现）
- `internal/api/api.go`：`receiveAnalytics` 鉴权（Bearer 匹配，401）+ 限流（429）；
  `listApps` / `getApp` 返回前剥离 token；`ipLimiter.AllowKey`
- `internal/api/admin.go`：`POST /admin/apps/{slug}/analytics-token` 生成 token（crypto/rand 32 字节 hex）
- `web/`：`admin.js` 封装 `generateAnalyticsToken`；`AdminApps.vue` 操作列「埋点 Token」+ 复制弹窗
- `internal/api/analytics_auth_test.go`：鉴权 401 三态、限流 429 与跨产品互不影响、生成 token 全链路
  （公开接口不暴露 → 客户端带新 token 上报）、未登录 401、404
- 文档：`docs/tracking-design.md` §6/§6.1/§7、`docs/api-for-app/client-analytics.md`、
  `docs/api.md`、`docs/project-status.md` §1/§2.14/§2.19/§4.5、`README.md`

## 验收

- [x] `go build ./...` / `go vet ./...` / `go test ./...` 全绿
- [x] `npm run build` 通过（前端 token 弹窗与按钮编译无错）
- [x] 邮件：队列满/关闭不阻塞调用方；失败自动重试；关停排空
- [x] 埋点：配置 token 后无/错 token → 401，正确 → 200；未配置 token 兼容；超限 → 429；公开接口不泄漏 token

## 未做（后续）

- 持久化邮件队列（进程崩溃不丢信）
- 埋点客户端本地队列 + 失败重试（image-viewer 退出上报丢数据问题）
- 埋点服务端字段校验细化（当前随组件解析实现）
