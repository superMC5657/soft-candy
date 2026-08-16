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
{ "appSlug": "sujiya", "email": "user@example.com" }
```

成功 `201`：

```json
{ "orderNo": "SC20260811123456789", "payUrl": "https://api.hupijiao.com/..." }
```

| 错误 | 状态码 | 场景 |
|---|---|---|
| `INVALID_APP` | 422 | slug 不存在或已下架 |
| `INVALID_EMAIL` | 422 | 邮箱格式非法 |
| `RATE_LIMITED` | 429 | 同邮箱 / IP 下单频率超限（共识第 3 节风控） |

服务端行为：创建 `pending` 订单 → 调虎皮椒下单接口获取 `payUrl` →
将回跳地址 `return_url` 设为 `https://站点/order/{orderNo}`。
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
  "activationLimit": 2,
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
  "downloadUrl": "https://cdn.example.com/apps/sujiya/latest/windows",
  "features": [ { "title": "…", "text": "…" } ]
}
```

种子数据仅首次建库时写入，此后产品由管理后台维护（见第 7 节）。

## 4.1 检查更新（客户端用）

`GET /api/v1/apps/{slug}/latest?platform=windows&channel=stable`（参数缺省 windows / stable）

响应 `200`：

```json
{
  "appSlug": "sujiya",
  "version": "1.2.10",
  "platform": "windows",
  "channel": "stable",
  "sourceType": "oss_cdn",
  "downloadUrl": "https://cdn.example.com/sujiya/1.2.10/setup.exe",
  "notes": "修复若干问题",
  "forceUpdate": false,
  "publishedAt": "2026-08-11T12:00:00+08:00"
}
```

`sourceType` 是下载源策略：`github` 或 `oss_cdn`，未指定时默认 `oss_cdn`。
客户端只消费 `downloadUrl`，不需要理解下载源策略；管理后台用 `sourceType` 区分
GitHub Release 外链与 OSS+CDN 下载地址。

无已发布版本返回 `404 VERSION_NOT_FOUND`。版本取该 slug+平台+通道下号最大者（约定纯数字版本号，如 `1.2.10`）。

## 4.2 客户端激活（Ed25519 授权）

`POST /api/v1/apps/{slug}/activate`

请求：

```json
{ "code": "SDX4-K9TP-2M7Q-W3HZ", "deviceId": "machine-hash-00000001", "level": "pro", "email": "buyer@example.com" }
```

`level` 可省略，省略时使用激活码所属等级。`email` 必填，须与激活码所属订单的购买邮箱一致
（大小写不敏感）；不匹配返回 `403 EMAIL_MISMATCH`。成功 `200` 返回 Ed25519 签名的 JWT：

```json
{
  "license": "eyJhbGciOiJFZERTQSIsInR5cCI6IkpXVCJ9...",
  "expiresAt": "2026-09-14T12:00:00+08:00",
  "appSlug": "sujiya",
  "level": "pro",
  "levelLabel": "专业版",
  "deviceId": "machine-hash-00000001"
}
```

JWT payload 含 `iss/aud/sub/code/app/level/levelLabel/deviceId/email/features/iat/exp`，由对应应用对应等级的 Ed25519 私钥签名。`email` 为购买邮箱（规范化小写），激活与续验的双凭证之一。

## 4.3 客户端在线续验

`POST /api/v1/apps/{slug}/verify`

请求：

```json
{ "deviceId": "machine-hash-00000001", "license": "eyJhbGciOiJFZERTQSIsInR5cCI6IkpXVCJ9...", "email": "buyer@example.com" }
```

`email` 必填，须与令牌内 `email` claim 一致（大小写不敏感）；令牌未绑定邮箱或邮箱不匹配返回 `403 EMAIL_MISMATCH`（旧版无邮箱令牌需重新激活）。成功 `200`：

```json
{ "valid": true, "license": "新令牌", "expiresAt": "2026-09-14T12:00:00+08:00" }
```

服务端会用应用公钥验签，并确认激活码有效且该设备仍绑定；通过后签发新令牌延长离线宽限期。

## 4.4 客户端注销激活

`POST /api/v1/apps/{slug}/deactivate`

请求：

```json
{ "code": "SDX4-K9TP-2M7Q-W3HZ", "deviceId": "machine-hash-00000001", "email": "buyer@example.com" }
```

`email` 必填，须与激活码所属订单的购买邮箱一致（大小写不敏感），不匹配返回 `403 EMAIL_MISMATCH`。
成功 `200`：

```json
{ "unbound": true }
```

服务端解绑该设备并释放一个可用次数，之后该设备的旧令牌在线续验将被拒绝（`401 DEVICE_NOT_ACTIVATED`）。
接口幂等：设备已解绑时同样返回 `200 { "unbound": true }`，便于客户端网络重试。
激活码已拉黑（退款/补发）或订单非 `paid` 时返回 `422 CDK_UNAVAILABLE`（黑名单不可解除）。

## 4.5 应用埋点上报（预留）

`POST /api/v1/apps/{slug}/analytics`

客户端按各应用自己的协议上报埋点。路由只负责把请求按 `appSlug` 分发给
`internal/analytics` 中注册的组件；当前内置 image-viewer 会话统计组件，
暂时只解析并打印日志，不落库。

image-viewer 当前负载：

```json
{
  "deviceId": "b8bb5843-a257-4519-8860-2e4dfe0801fe",
  "licenseStatus": "pro",
  "version": "0.3.3",
  "os": "Windows 11 Pro (build 26100)",
  "arch": "x86_64",
  "sessionStart": 1750000000,
  "sessionEnd": 1750003600,
  "imagesViewed": 128,
  "uniqueImages": 42,
  "formats": { "jpg": 90, "png": 30, "gif": 5, "cr2": 3 },
  "foldersViewed": 2,
  "cacheLevel": 2
}
```

成功 `200`：

```json
{ "ok": true }
```

| 错误 | 状态码 | 场景 |
|---|---|---|
| `APP_NOT_FOUND` | 404 | slug 不存在或已下架 |
| `INVALID_ANALYTICS` | 400 | 请求体不是 JSON 对象或读取失败 |
| `PAYLOAD_TOO_LARGE` | 413 | 单次埋点超过 1MB |
| `ANALYTICS_PROCESSING_FAILED` | 502 | 已注册的解析组件处理失败 |

新增应用时，不需要改路由：实现 `internal/analytics.Component` 并在 `main.go`
调用 `server.Analytics.Register("app-slug", component)` 即可；未注册的应用会走默认日志组件。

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
| `PAYMENT_PROVIDER` | `mock` | `hupijiao` 需配 `HUPIJIAO_APPID`、`HUPIJIAO_APPSECRET` |
| `MAIL_PROVIDER` | `console` | `smtp` 需配 `SMTP_USER`、`SMTP_PASS`（QQ 邮箱授权码） |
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
`cd web && npm run dev`（:5173，已配 /api 代理）。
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
| `POST` | `/admin/apps` | 新增产品（slug 小写字母数字连字符 2-32 位；重复 `409 DUPLICATE_SLUG`） |
| `PUT` | `/admin/apps/{slug}` | 整体更新产品并替换功能点（含上下架、激活次数与默认授权等级；slug 不可改） |
| `GET` | `/admin/orders?status=&email=&limit=&offset=` | 订单分页列表，返回 `{ orders, total }` |
| `POST` | `/admin/orders/{orderNo}/reissue-cdk` | 补发卡密：作废旧码 → 生成新码 → 邮件补发（仅 `paid`） |
| `POST` | `/admin/orders/{orderNo}/refund` | 一键退款：渠道退款 → 作废 CDK 并解绑全部设备 → 置 `refunded` → 邮件通知（仅 `paid`） |
| `GET` | `/admin/apps/{slug}/versions` | 版本发布历史 |
| `POST` | `/admin/apps/{slug}/versions` | 发布版本：`{ version, platform?, channel?, sourceType?, downloadUrl, notes?, forceUpdate? }`；`sourceType` 支持 `github` / `oss_cdn`，默认 `oss_cdn`（重复 `409 DUPLICATE_VERSION`） |
| `GET` | `/admin/apps/{slug}/license-levels` | 该产品的 Ed25519 授权等级（含公私钥 PEM） |
| `POST` | `/admin/apps/{slug}/license-levels` | 手动录入授权等级：`{ name, label?, description?, publicKey, privateKey, features?, enabled? }` |
| `POST` | `/admin/apps/{slug}/license-levels/generate` | 生成并保存一对 Ed25519 密钥：`{ name, label?, description?, features?, enabled? }` |
| `PUT` | `/admin/license-levels/{id}` | 更新授权等级；留空公钥/私钥表示沿用原密钥 |
| `DELETE` | `/admin/license-levels/{id}` | 删除授权等级 |
| `POST` | `/admin/license-keypairs/validate` | 校验 `{ publicKey, privateKey }` 是否为匹配的 Ed25519 密钥对 |
| `GET` | `/admin/apps/{slug}/activations?code=` | 查询激活码的设备绑定与已用次数 |
| `POST` | `/admin/apps/{slug}/activations/{id}/unbind` | 人工解绑设备，释放一个可用次数 |

退款链说明：渠道退款失败（`502 REFUND_FAILED`）时订单保持原状态不变，可重试；
mock 渠道下退款为本地状态变更（无真实资金流）。退款会作废 CDK、拉黑激活码并解绑其全部设备
（记录拉黑时间与原因，后台激活授权页不再显示这些绑定）；补发换码同样作废旧码并清退其绑定。

黑名单说明：`/admin/apps/{slug}/activations` 的 `cdk` 信息含 `revoked` / `revokedAt`（拉黑时间）/
`revokeReason`（`refund`=退款拉黑 / `replace`=补发换码）。被拉黑的激活码无法激活（`422 CDK_UNAVAILABLE`），
已激活设备的在线续验被拒（`401 CDK_REVOKED`），注销激活同样被拒（`422 CDK_UNAVAILABLE`）；黑名单不可解除。

错误码补充：`INVALID_CREDENTIALS`（401 登录失败）、`INVALID_SLUG` / `INVALID_APP` / `INVALID_VERSION` / `INVALID_DOWNLOAD_SOURCE`（422）、
`NOT_PAID`（422 补发/退款状态不符）、`APP_NOT_FOUND` / `VERSION_NOT_FOUND`（404）。

开发辅助：`go run ./scripts/totcp <BASE32_SECRET>` 打印当前 TOTP 动态码（curl 登录用）；
`scripts/e2e-admin.ps1` 为管理端全链路验证脚本。
