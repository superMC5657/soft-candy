# CONTEXT: 软糖铺（soft-candy）

单上下文仓库：自营软件商店后端与前台/管理后台，商业模式是“免费下载 + 应用内解锁”。
首个真实接入客户端为看图王（产品标识 z-viewer；Tauri 2），但接口层与框架无关。

## 术语

| 术语 | 定义 |
|---|---|
| 产品（app） | 在商店上架、可下载并可通过激活码解锁的桌面软件；价格可为 0（免费软件，前台直接免费下载，无购买流程）。 |
| 订单（order） | 一次购买流程，状态为 `pending / paid / expired / refunded`；下单时快照产品激活设备数（`activation_limit`）。 |
| 激活码（CDK） | 支付成功后生成、随订单绑定、用于激活授权等级的一串随机码；发卡时快照产品设备数（`max_devices`），管理员可单卡调整或按产品批量同步。 |
| 授权等级（license level） | 每个产品下的 Ed25519 密钥对与功能/设备数配置；激活令牌由对应等级私钥签发。 |
| 激活（activation） | 设备使用 CDK + 购买邮箱向服务端换取 Ed25519 JWT 并记录设备绑定的过程；请求可带 `level`，为空时回落激活码所属等级。 |
| 埋点事件（tracking event） | 客户端上报、服务端归一化并落库 `tracking_events` 的会话/行为数据；落库失败走 `analytics_outbox` 持久化重试。 |
| 邮件队列（mail outbox） | 先落库 `mail_outbox`、再由 worker 异步发送的持久化邮件队列。 |
| 版本（version） | 某产品在平台/通道下的安装包发布条目，客户端通过 `latest` 接口检查更新。 |

## 核心流

- 前台免费下载 → 应用内跳转 `/buy/:slug` → 下单支付 → 服务端结算生成 CDK（设备数按下单快照）→ 页面展示 + 邮件送达。
- 客户端激活 `code + deviceId + email`（可选 `level`，空则回落激活码等级）→ Ed25519 JWT → 启动时在线续验；退款/补发会拉黑旧 CDK 并解绑设备。
- 客户端会话结束时上报埋点 → 服务端校验产品/token/限流 → canonical event 落库（失败进埋点 outbox）→ 管理端看板聚合。

## 权威依据

- 需求共识：`docs/consensus.md`
- 项目状态：`docs/project-status.md`
- API 契约：`docs/api.md` 与 `docs/api-for-app/soft-candy-integration-guide.md`
- 架构决策：`docs/adr/`
