# API 契约：订单与支付

> 前端（`web/`）与后端（Go + Gin）共同遵守的契约。前端 mock 层 `web/src/api/orders.js` 按此实现，
> 后端就绪后将 mock 函数替换为真实 HTTP 调用，页面代码零改动。
> 依据：`docs/consensus.md` 第 2 节（商业模式）、第 3 节（风控）。

## 通用约定

- 前缀：`/api/v1`
- 请求/响应均为 JSON，UTF-8
- 错误响应统一结构：`{ "error": "ERROR_CODE", "message": "给用户看的中文说明" }`
- **订单号即访问凭证**：`orderNo` 足够长且随机（≥18 位），持有订单号即可查询该订单；
  不引入登录态（MVP 无账号体系，共识第 6 节）

## 1. 创建订单

`POST /api/v1/orders`

请求：

```json
{ "appSlug": "sujiya", "email": "user@example.com", "level": "pro" }
```

`level` 为授权等级名（如 `pro` / `ultra`，可选值见 `GET /apps/{slug}` 返回的
`licenseLevels`），**必填**：订单等级由下单请求指定，服务端不设默认等级。

成功 `201`：

```json
{ "orderNo": "SC20260811123456789", "payUrl": "https://api.hupijiao.com/..." }
```

| 错误 | 状态码 | 场景 |
|---|---|---|
| `INVALID_APP` | 422 | slug 不存在或已下架 |
| `INVALID_EMAIL` | 422 | 邮箱格式非法 |
| `INVALID_LEVEL` | 422 | 未传 `level` |
| `LEVEL_NOT_FOUND` | 422 | 该产品不存在此授权等级 |
| `LEVEL_DISABLED` | 422 | 该授权等级已停用 |
| `FREE_APP` | 422 | 该产品为免费软件，无需下单购买 |
| `RATE_LIMITED` | 429 | 同邮箱 / IP 下单频率超限（共识第 3 节风控） |

服务端行为：校验 `level` 存在且启用 → 创建 `pending` 订单（`license_level` 落库）→
调虎皮椒下单接口获取 `payUrl` → 将回跳地址 `return_url` 设为 `https://站点/order/{orderNo}`。
前端拿到响应后直接 `location.href = payUrl` 跳转收银台。

## 2. 查询订单

`GET /api/v1/orders/{orderNo}`

响应 `200`：

```json
{
  "orderNo": "SC20260811123456789",
  "status": "paid",
  "appSlug": "sujiya",
  "appName": "速记鸭",
  "price": 68,
  "email": "user@example.com",
  "cdk": "SDX4-K9TP-2M7Q-W3HZ",
  "activationLimit": 3,
  "licenseLevel": "pro",
  "createdAt": "2026-08-11T12:34:56+08:00",
  "paidAt": "2026-08-11T12:36:02+08:00"
}
```

状态机：

```
pending ──虎皮椒异步回调验签成功──▶ paid ──管理后台特殊退款──▶ refunded
   │
   └──超时未支付（建议 30 分钟）──▶ expired
```

| status | 含义 | 前端行为 |
|---|---|---|
| `pending` | 等待支付 / 回调未达 | 轮询中展示"确认支付结果…" |
| `paid` | 支付成功 | 展示 CDK（页面送达，邮件由服务端另发） |
| `expired` | 超时未支付 | 展示"未完成支付"，引导重新下单 |
| `refunded` | 已退款（CDK 已作废） | 展示"订单已退款" |

字段规则：
- `cdk` 仅在 `paid` / `refunded` 时返回（`refunded` 时 CDK 已作废，前端只展示退款态）
- `activationLimit` 为单个激活码的最大可用次数；`licenseLevel` 为该码绑定的授权等级
- 订单不存在返回 `404 { "error": "ORDER_NOT_FOUND" }`
- 前端轮询策略：每 2 秒一次，最多 90 次（3 分钟）；终态（`paid`/`expired`/`refunded`）停止轮询

## 3. 服务端回调流程（后端实现备忘，前端不感知）

1. 虎皮椒异步通知 → 验签 → 幂等处理
2. 订单置 `paid`，自动生成 CDK（可用次数取自该应用的 `activationLimit`）
3. 邮件发送 CDK 至订单邮箱（SMTP 抽象层）
4. 防掉单：管理后台可按订单号手动补发卡密（共识第 3 节）

## 4. 产品 API

`GET /api/v1/apps` → 在售产品数组；`GET /api/v1/apps/{slug}` → 单个产品（404 `APP_NOT_FOUND`）。

产品对象字段（与前端渲染字段一一对应）：

```json
{
  "slug": "sujiya",
  "name": "速记鸭",
  "category": "效率工具",
  "tagline": "把灵感一秒变成笔记。",
  "description": "…",
  "price": 68,
  "accent": "#FF9F0A",
  "coverImageUrl": "",
  "downloadUrl": "https://cdn.example.com/sujiya/1.2.10/setup.exe",
  "onSale": true,
  "activationLimit": 3,
  "licenseLevels": [ { "name": "pro", "label": "专业版", "description": "…" } ],
  "features": [ { "title": "…", "text": "…", "imageUrl": "" } ]
}
```

`onSale` 为上下架标记（`GET /apps` 仅返回在售产品）；`activationLimit` 为单个激活码
最大可用设备数（下单页展示，默认 3）；`licenseLevels` 为可购授权等级摘要
（仅启用项，不含密钥，仅 `GET /apps/{slug}` 返回；`GET /apps` 列表接口不填充），
下单页据此渲染等级选择，订单等级由下单请求 `level` 指定
（2026-08-27 起产品级 `defaultLicenseLevel` 字段已移除）。

`downloadUrl` 是前台「免费下载」入口地址，**不再手填落库**（2026-08-26 起产品级字段已移除）：
公开接口运行时由 `app_versions` 最新 `stable` + `windows` 版本派生（同
`GET /apps/{slug}/latest?platform=windows&channel=stable` 的下载地址），随版本发布自动更新；
产品尚未发布任何版本时返回空字符串，前台隐藏下载按钮。

`coverImageUrl` 为空时前台用 CSS 自动生成示意窗口占位；`imageUrl` 为空的功能点纯文字展示。
图片由管理端 `POST /admin/media` 上传（存本地 `UPLOAD_DIR`，经 `/uploads` 静态服务）。

种子数据仅首次建库时写入，此后产品由管理后台维护（见第 7 节）。

## 4.1 客户端接口（检查更新 / 授权 / 埋点）

以下端点供上架到软糖铺的桌面应用（框架不限，如 Tauri / wails）调用，**完整请求 / 响应 / 错误码与客户端
行为约定已移至 `docs/api-for-app/soft-candy-integration-guide.md`**（应用接入指南，单文件自包含，可直接发给接入方）：

| 端点 | 说明 | 接入文档 |
|---|---|---|
| `GET /api/v1/apps/{slug}/latest?platform=&channel=` | 检查更新：返回该平台+通道下号最大版本（纯数字分段版本号），无版本 `404 VERSION_NOT_FOUND` | `docs/api-for-app/soft-candy-integration-guide.md`（第 5 节） |
| `POST /api/v1/apps/{slug}/activate` | 激活：激活码 + 购买邮箱双凭证，返回 Ed25519 签名 JWT | `docs/api-for-app/soft-candy-integration-guide.md`（第 3 节） |
| `POST /api/v1/apps/{slug}/verify` | 在线续验：验签旧令牌并签发新令牌延长离线宽限期；成功续验会刷新该设备的 `last_seen_at`（最近在线时间） | `docs/api-for-app/soft-candy-integration-guide.md`（第 3 节） |
| `POST /api/v1/apps/{slug}/deactivate` | 注销激活：解绑设备并释放可用次数，幂等 | `docs/api-for-app/soft-candy-integration-guide.md`（第 3 节） |
| `POST /api/v1/apps/{slug}/analytics` | 埋点上报：统一 Session 组件解析公共字段落库 `tracking_events`（fallback，不依赖 slug，slug 改名免疫，见 tracking-design.md §6.2）；产品配置 token 后须带 `Authorization: Bearer <token>`（401），单产品单 IP 每分钟限 60 次（429） | `docs/api-for-app/soft-candy-integration-guide.md`（第 4 节） |

JWT payload 含 `iss/aud/sub/code/app/level/levelLabel/deviceId/email/features/iat/exp`，
由对应应用对应等级的 Ed25519 私钥签名；`email` 为购买邮箱（规范化小写），激活与续验的双凭证之一。
`exp` 有效期由授权等级的 `tokenTtlDays` 配置（默认 30 天），激活与在线续验签发时按所属等级计算。

埋点侧公共会话协议的应用不需要改路由也不需要服务端改动，直接上报即可（统一 Session
组件解析公共字段落库）；协议差异较大的应用才需要实现 `internal/analytics.Component`
并在 `main.go` 调用 `server.Analytics.Register("app-slug", component)` 覆盖 fallback。

## 5. 模拟回调端点（仅 mock 渠道）

`POST /api/v1/mock/pay/{orderNo}` —— 模拟收银台"支付成功"，执行与真实回调相同的结算流程
（置 paid → 生成 CDK → 邮件送达），幂等。仅当 `PAYMENT_PROVIDER=mock` 时注册，
接入虎皮椒后自动消失，前端 `MockPayPage` 届时一并删除。

## 6. 后端配置与运行

后端为 Go + Gin 单二进制（`web/dist` 经 `go:embed` 打包），全部配置走环境变量：

| 变量 | 默认值 | 说明 |
|---|---|---|
| `APP_ENV` | — | 环境标识；启动时会按该值加载 `.env.<APP_ENV>`，如 `dev` / `release` |
| `PORT` | `8080` | 监听端口 |
| `SITE_BASE_URL` | `http://localhost:8080` | 回跳/回调拼接基址；前端 dev 联调时设为 `http://localhost:5173` |
| `STORE_DRIVER` | `memory` | `postgres` 生产 / `memory` 本地联调（重启丢数据） |
| `DATABASE_URL` | — | PostgreSQL 连接串，schema 启动时自动迁移 |
| `UPLOAD_DIR` | `uploads` | 管理端上传图片的本地目录，经 `/uploads` 静态服务（immutable 缓存）；备份需包含 |
| `STORAGE_DRIVER` | `local` | 安装包上传：`local` 写 `UPLOAD_DIR/binaries`；`oss` 使用阿里云 OSS REST 签名 |
| `STORAGE_OSS_BUCKET` | — | OSS bucket（`STORAGE_DRIVER=oss` 时必填） |
| `STORAGE_OSS_ENDPOINT` | `https://oss-cn-hangzhou.aliyuncs.com` | OSS endpoint，不含 bucket |
| `STORAGE_OSS_ACCESS_KEY_ID` / `STORAGE_OSS_ACCESS_KEY_SECRET` | — | OSS AccessKey 凭据 |
| `STORAGE_OSS_CDN_BASE_URL` | — | 公开/CDN 前缀；为空时返回 endpoint+bucket URL |
| `PAYMENT_PROVIDER` | `mock` | `hupijiao` 需配 `HUPIJIAO_APPID`、`HUPIJIAO_APPSECRET` |
| `HUPIJIAO_API_URL` | `https://api.xunhupay.com/payment/do.html` | 虎皮椒下单接口地址（按公开文档默认值） |
| `MAIL_PROVIDER` | `console` | `smtp` 需配 `SMTP_USER`、`SMTP_PASS`（QQ 邮箱授权码） |
| `SMTP_HOST` | `smtp.qq.com` | SMTP 服务器地址 |
| `SMTP_PORT` | `587` | SMTP 端口（QQ 邮箱 STARTTLS） |
| `SMTP_FROM` | 默认同 `SMTP_USER` | 发件人地址，可单独指定 |
| `ADMIN_PASSWORD` | 启动时生成并打印 | 单管理员密码，生产必须固化 |
| `ADMIN_TOTP_SECRET` | 启动时生成并打印 otpauth 地址 | TOTP 密钥（Base32），用绑定器 App 录入 |
| `ADMIN_TOTP_ENABLED` | `true` | 设为 `false` 时管理后台登录只校验密码，不要求动态码 |
| `ADMIN_JWT_SECRET` | 启动时随机 | 管理端令牌签名密钥，未设置则重启后登录失效 |
| `HUPIJIAO_REFUND_URL` | `https://api.xunhupay.com/payment/refund.html` | 退款接口地址（需实测确认） |

启动时会先加载项目根目录的 `.env`，再按 `APP_ENV` 加载 `.env.dev` / `.env.release`；
已存在的系统环境变量优先，不会被 `.env` 覆盖。
`.env.example` 是 release 模板，复制为 `.env.release` 后填写；`.env.dev` 不入库，
本地开发值见 `docs/project-status.md` 的“手动启动”段落。
本地 Docker Compose 也通过 `--env-file` 读取同一份环境文件：
dev 使用 `docker compose --env-file .env.dev up -d`，release 使用 `.env.release`。

本地开发数据库（Docker）：`docker compose --env-file .env.dev up -d` 启动 PostgreSQL 16（账号 `softcandy`，
见 `docker-compose.yml`），配合 `STORE_DRIVER=postgres`、
`DATABASE_URL=postgres://softcandy:softcandy_dev_password@localhost:5432/softcandy?sslmode=disable`。

本地联调启动顺序：`$env:APP_ENV='dev'`，先 `go build -o .dev/backend.exe .` 再运行 `.\.dev\backend.exe`（:8080）→
`cd web && npm run dev`（:5173，已配 `/api` 与 `/uploads` 代理，后者供 dev 前端直读管理端上传图片）。
release 手动启动同理：先 `Copy-Item .env.example .env.release` 并填写，再 `$env:APP_ENV='release'` 构建并运行后端。

> 虎皮椒实现按公开接口文档编写（`internal/pay/hupijiao.go`），首次接入真实商户号时
> 必须用小额订单实测校验下单参数、回调验签与退款接口。

## 7. 管理后台 API（共识第 6 节）

认证：单管理员，`POST /api/v1/admin/login` 提交 `{ "password", "code" }`
（`code` 为 6 位 TOTP 动态码，仅在 `ADMIN_TOTP_ENABLED=true` 时必填），
成功返回 `{ "token" }`（HS256 JWT，2 小时有效）；其余管理端点需 `Authorization: Bearer {token}`，
校验失败返回 `401 UNAUTHORIZED`。前端令牌存 localStorage，401 自动踢回登录页。
登录页通过 `GET /api/v1/admin/auth-config` 获取 `{ "totpEnabled": true }`，
按该开关决定是否展示动态码输入。

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/admin/apps` | 全部产品（含下架，带 `onSale`） |
| `POST` | `/admin/apps` | 新增产品（slug 小写字母数字连字符 2-32 位；价格 ≥ 0，0 为免费软件；重复 `409 DUPLICATE_SLUG`） |
| `PUT` | `/admin/apps/{slug}` | 整体更新产品并替换功能点（含上下架、激活次数与默认授权等级；slug 不可改） |
| `DELETE` | `/admin/apps/{slug}` | 物理删除产品（功能点/授权等级/版本级联清理）；已有订单或激活码引用时 `409 APP_HAS_ORDERS`，保留交易审计 |
| `POST` | `/admin/apps/{slug}/analytics-token` | 生成/重置产品的埋点上报鉴权 token（32 字节随机 hex，旧 token 立即失效），返回 `{ slug, analyticsToken }`；客户端上报须带 `Authorization: Bearer <token>`（见 `docs/api-for-app/soft-candy-integration-guide.md` 第 4 节） |
| `POST` | `/admin/media` | 上传图片（multipart 字段 `file`）：嗅探限 PNG/JPEG/WebP/GIF，≤5MB，返回 `201 { "url": "/uploads/apps/<随机名>" }`；封面与功能点配图先上传拿 URL 再随产品提交 |
| `POST` | `/admin/binaries` | 上传安装包（multipart 字段 `file`，≤2GB），按 `STORAGE_DRIVER` 写本地 `/uploads/binaries/` 或 OSS，返回 `201 { "url": "<downloadUrl>" }`；供版本发布表单先上传再发布 |
| `GET` | `/admin/orders?status=&email=&limit=&offset=` | 订单分页列表，返回 `{ orders, total }` |
| `POST` | `/admin/orders/{orderNo}/reissue-cdk` | 补发卡密：作废旧码 → 生成新码 → 邮件补发（仅 `paid`） |
| `POST` | `/admin/orders/{orderNo}/refund` | 一键退款：渠道退款 → 作废 CDK 并解绑全部设备 → 置 `refunded` → 邮件通知（仅 `paid`） |
| `DELETE` | `/admin/orders/{orderNo}` | 删除订单条目，`pending` / `expired` / `refunded`（未支付或已退款）可删；删除时连带清理该订单激活码与设备绑定记录；已支付未退款订单 `409 ORDER_NOT_DELETABLE`，保留售后审计 |
| `GET` | `/admin/apps/{slug}/versions` | 版本发布历史 |
| `POST` | `/admin/apps/{slug}/versions` | 发布版本：`{ version, platform?, channel?, sourceType?, downloadUrl, notes?, forceUpdate? }`；`sourceType` 支持 `github` / `oss_cdn`，默认 `oss_cdn`（重复 `409 DUPLICATE_VERSION`） |
| `DELETE` | `/admin/apps/{slug}/versions/{platform}/{channel}/{version}` | 删除已发布版本条目（不存在 `404 VERSION_NOT_FOUND`）；删除后 `latest` 自动回退到次新版本 |
| `GET` | `/admin/apps/{slug}/license-levels` | 该产品的 Ed25519 授权等级（含公私钥 PEM） |
| `POST` | `/admin/apps/{slug}/license-levels` | 手动录入授权等级：`{ name, label?, description?, publicKey, privateKey, features?, tokenTtlDays?, enabled? }`，`tokenTtlDays` 为激活令牌有效期（天，1~3650，默认 30） |
| `POST` | `/admin/apps/{slug}/license-levels/generate` | 生成并保存一对 Ed25519 密钥：`{ name, label?, description?, features?, tokenTtlDays?, enabled? }` |
| `PUT` | `/admin/license-levels/{id}` | 更新授权等级；留空公钥/私钥表示沿用原密钥，缺省 `tokenTtlDays` 表示沿用原有效期 |
| `DELETE` | `/admin/license-levels/{id}` | 删除授权等级 |
| `POST` | `/admin/license-keypairs/generate` | 生成一对 Ed25519 密钥（PEM）仅返回不落库，供管理端表单「生成」按钮使用 |
| `POST` | `/admin/license-keypairs/validate` | 校验 `{ publicKey, privateKey }` 是否为匹配的 Ed25519 密钥对 |
| `GET` | `/admin/apps/{slug}/activations?code=` | 查询激活码的设备绑定与已用次数 |
| `GET` | `/admin/apps/{slug}/recent-activations?limit=100` | 该应用最近激活记录（按激活时间倒序，默认/上限 100 条，`limit` 1..100），供设备绑定页未查询状态展示 |
| `POST` | `/admin/apps/{slug}/activations/{id}/unbind` | 人工解绑设备，释放一个可用次数 |
| `PUT` | `/admin/apps/{slug}/cdks/{code}/max-devices` | 调整单张激活码可用设备数 `{ maxDevices }`（1-100）；已作废卡 `422 CDK_UNAVAILABLE`，不属于该应用 `422 APP_MISMATCH`；服务端 log 记审计前后值 |
| `POST` | `/admin/apps/{slug}/cdks/sync-max-devices` | 将产品下全部未作废激活码的设备数显式同步为 `{ maxDevices }`（body 缺省用产品当前 `activationLimit`；非空请求体非法时 `422 INVALID_REQUEST`），返回 `{ slug, maxDevices, updated }`；显式运营操作，非自动联动 |
| `GET` | `/admin/analytics/summary?app=&days=` | 埋点看板聚合（设计见 `docs/tracking-design.md`）：`app` 缺省统计全部应用，`days` 1..365 默认 14；返回 `{ appSlug, days, totals, daily, byLicense, byVersion, byOS }`，字段均为 camelCase：`totals` 为 `{ sessions, activeDevices, paidSessions, freeSessions }`，`daily` 为 `[{ date, sessions }]` 且近 N 天含零值，分组为 `[{ key, count }]` 按计数降序（`byOS` 通过正则归一化为 Windows/Linux/Apple/Android/IOS/Other，未知与空白统一归入 Other）；窗口按本地自然日从今天零点往前 `days-1` 天起算，概览/趋势/分组同口径；app 不存在 `404 APP_NOT_FOUND`） |
| `GET` | `/admin/analytics/retention?app=&days=` | 埋点留存分析（设计见 `docs/tracking-design.md` §6.1）：cohort 日 = 设备首次活跃日（最早的 `received_at` 自然日），`app`/`days` 参数与 summary 一致；返回 `{ appSlug, days, cohorts }`，`cohorts` 为窗口内每天一行 `{ date, devices, retention }`（零 cohort 日期补齐）：`devices` 为该日首次活跃设备数，`retention` 为 `[{ day, devices, rate }]`（`day` ∈ 1/3/7/14/30，留存率百分数 1 位小数）；未到期（cohort 日 + day 在未来）的观察点不返回；app 不存在 `404 APP_NOT_FOUND` |
| `GET` | `/admin/analytics/export?app=&days=` | 导出看板同口径 CSV（totals / daily / byLicense / byVersion / byOS），返回 `text/csv` 附件；未认证 `401`，app 不存在 `404 APP_NOT_FOUND` |
| `GET` | `/admin/mail/outbox?status=&limit=&offset=` | 邮件持久化队列分页列表，返回 `{ items, total }`；`status` 支持 `pending` / `sent` / `dropped`，空为全部 |
| `POST` | `/admin/mail/outbox/{id}/retry` | 手动重试 `dropped`，或尚未进入租约/退避的 `pending` 邮件（重置为待发送并清空失败历史）；不存在、已发送或正在处理/退避中 `404 MAIL_NOT_FOUND` |
| `GET` | `/admin/analytics/outbox?status=&limit=&offset=` | 埋点失败重试队列分页列表（设计见 `docs/tracking-design.md` §6.1），返回 `{ items, total }`；`items` 含 `id` / `appSlug` / `deviceId` / `version` / `status` / `attempts` / `nextAt` / `lastError` 等（不返回 payload 大字段）；`status` 支持 `pending` / `sent` / `dropped`，空为全部 |
| `POST` | `/admin/analytics/outbox/{id}/retry` | 手动重试 `dropped`，或尚未进入租约/退避的 `pending` 埋点事件（重置为待投递并清空失败历史）；不存在、已落库或正在处理/退避中 `404 ANALYTICS_EVENT_NOT_FOUND` |

退款链说明：渠道退款失败（`502 REFUND_FAILED`）时订单保持原状态不变，可重试；
mock 渠道下退款为本地状态变更（无真实资金流）。退款会作废 CDK、拉黑激活码并解绑其全部设备
（记录拉黑时间与原因，后台激活授权页不再显示这些绑定）；补发换码同样作废旧码并清退其绑定。

黑名单说明：`/admin/apps/{slug}/activations` 的 `cdk` 信息含 `revoked` / `revokedAt`（拉黑时间）/
`revokeReason`（`refund`=退款拉黑 / `replace`=补发换码）。被拉黑的激活码无法激活（`422 CDK_UNAVAILABLE`），
已激活设备的在线续验被拒（`401 CDK_REVOKED`），注销激活同样被拒（`422 CDK_UNAVAILABLE`）；黑名单不可解除。

错误码补充：`INVALID_CREDENTIALS`（401 登录失败）、`INVALID_SLUG` / `INVALID_APP` / `INVALID_VERSION` / `INVALID_DOWNLOAD_SOURCE` / `FREE_APP`（422）、
`NOT_PAID`（422 补发/退款状态不符）、`APP_NOT_FOUND` / `VERSION_NOT_FOUND`（404）、
`INVALID_IMAGE_URL`（422 封面/配图地址不合法：须为空或 `/uploads/`、`http(s)://` 前缀且 ≤2048 字符）、
`INVALID_FILE`（422 安装包为空）、`UNSUPPORTED_MEDIA_TYPE`（415 上传非图片）、`PAYLOAD_TOO_LARGE`（413 上传超 5MB / 2GB）、
`MAIL_NOT_FOUND`（404 邮件不存在、已发送、正在发送或处于退避中）。

产品对象新增字段：`coverImageUrl`（封面，空=前台自动生成示意窗口）与 `features[].imageUrl`
（功能点配图，空=纯文字）；均由 `/admin/media` 上传后随 `POST/PUT /admin/apps` 提交。

开发辅助：`go run ./scripts/totcp <BASE32_SECRET>` 打印当前 TOTP 动态码（curl 登录用）；
`scripts/e2e-admin.ps1` 为管理端全链路验证脚本。
