# 项目进度文档：软糖铺（soft-candy）

> 更新日期：2026-09-02
> 需求依据：`docs/consensus.md`（2026-08-10 共识，唯一权威来源）
> 本文档汇总已完成工作与规划中工作，是项目当前状态的单一入口。

## 文档索引

全仓文档导航统一见根 [README.md](../README.md) 的「文档索引」一节，此处不再重复维护。

## 1. 总体进度概览

对照共识第 6 节 MVP 范围：

| MVP 项 | 状态 | 说明 |
|---|---|---|
| 产品展示页（免费下载优先）、购买流程 | ✅ 已完成 | 前台五页 + 真实支付闭环（mock 渠道）；2026-08-17 详情页改为免费下载优先（见 2.11） |
| 虎皮椒支付 + 自动发 CDK | ✅ 代码完成 | 下单/验签/结算/发卡全链路；虎皮椒实现待真实商户号实测 |
| 管理后台（上架、发卡、订单、退款、版本发布、设备解绑） | ✅ 已完成 | 含 Ed25519 多级密钥与设备绑定管理；2026-08-25 补充产品/订单删除（见 2.17） |
| 版本分发 + 更新检查 API | ✅ 已完成 | 版本 API + 后台发布表单就绪，支持 GitHub / OSS+CDN 下载源、删除已发布版本；安装包上传支持 local / OSS 签名，真实 OSS 联调待凭据；首个产品 z-viewer 的自动更新走其自有 GitHub Releases 通道，v0.5.2 版本条目已录入、前台下载入口生效（见 2.32） |
| 邮件送达 CDK | ✅ 已完成 | SMTP 实现含超时加固与 RFC 2047 中文主题；默认 console 回退；真实授权码已实测（2026-08-25 前，QQ 邮箱成功送达收件箱，`go run ./scripts/mailtest <收件邮箱>`） |
| 联系邮箱 + FAQ | ✅ 已完成 | FAQ 9 条目；联系邮箱为占位符，可用构建期 `VITE_SUPPORT_EMAIL` 覆盖（见 4.2） |
| 客户端激活系统（共识第 3 节） | ✅ 已完成 | 每应用独立 Ed25519 keypair、多等级、激活/续验 API、设备绑定与可用次数；激活/续验已升级为「激活码 + 购买邮箱」双凭证鉴权；首个真实客户端 demo（看图王 z-viewer）已接入实测（见 2.16） |
| 应用埋点接收接口（预留） | ✅ 基础版 + 落库/看板 + 鉴权限流 + 留存分析 + 全应用统一组件完成 | `POST /api/v1/apps/:slug/analytics`；2026-08-31 起任意 slug 都由统一 Session 组件解析公共字段落库，slug 改名免疫（见 2.42）；首个接入方看图王（产品标识 z-viewer）已真实上报；canonical event 已落库 `tracking_events`，管理端数据看板（见 2.18）与按日留存分析（见 2.30）；per-app token 鉴权与频率限制（见 2.19）；第二个接入方 z-ffmpeg（见 2.34） |
| 生产部署（备案域名、systemd、Nginx、HTTPS） | ❌ 未开始 | 仅本地开发环境 |

## 2. 已完成工作

版本历史已拆分至 [changelog.md](changelog.md)（2.1–2.60 追加式记录），新版本记录追加在该文件末尾；本文件只维护「当前状态」。

## 3. 当前本地运行方式

**一键脚本**（推荐）：

```bash
pwsh scripts/dev.ps1         # 启动：PostgreSQL(Docker) + Go 后端(:8080) + 前端(:5173)
pwsh scripts/dev.ps1 -Stop   # 停止全部（数据卷保留，下次启动数据仍在）
```

脚本自动完成：环境检查（docker/go/node、端口占用预检）→ 拉起容器并等 healthy →
先 `go build -o .dev/backend.exe .` 再启动该二进制 → 首次自动 `npm install` → 启动 vite → HTTP 探测就绪。
日志在 `.dev/`（backend.log / web.log），进程 PID 记录在同目录供 `-Stop` 清除。

手动启动（等价操作）：

```powershell
# 生产：复制模板并填写
Copy-Item .env.example .env.release

# 本地开发：无 .env.dev 时手工创建（.env.example 是 release 模板，不要直接用于 dev）
@'
APP_ENV=dev
PORT=8080
SITE_BASE_URL=http://localhost:5173
STORE_DRIVER=postgres
POSTGRES_DB=softcandy
POSTGRES_USER=softcandy
POSTGRES_PASSWORD=softcandy_dev_password
DATABASE_URL=postgres://softcandy:softcandy_dev_password@localhost:5432/softcandy?sslmode=disable
PAYMENT_PROVIDER=mock
MAIL_PROVIDER=console
ADMIN_PASSWORD=devpassword
ADMIN_TOTP_ENABLED=false
ADMIN_TOTP_SECRET=JBSWY3DPEHPK3PXP
ADMIN_JWT_SECRET=dev-jwt-secret
'@ | Set-Content .env.dev

# dev：自动加载 .env.dev
docker compose --env-file .env.dev up -d      # PostgreSQL :5432
cd web; npm install; npm run dev              # 前端 :5173（/api 代理到 :8080）
$env:APP_ENV='dev'
go build -o .dev/backend.exe .
./.dev/backend.exe                            # :8080

# release：先填写 .env.release，再自动加载
# 如用 Docker PostgreSQL：docker compose --env-file .env.release up -d
$env:APP_ENV='release'
go build -o .dev/backend.exe .
./.dev/backend.exe
```

管理后台登录：`/admin/login`，密码 `devpassword`；TOTP 按 `ADMIN_TOTP_ENABLED` 决定，release 默认开启
（绑定器录入 `otpauth://totp/软糖铺:admin?secret=JBSWY3DPEHPK3PXP&issuer=软糖铺&digits=6&period=30`，
或 `go run ./scripts/totcp JBSWY3DPEHPK3PXP`；`ADMIN_TOTP_ENABLED=false` 时仅密码登录）。

## 4. 规划中工作（未完成）

### 4.1 ✅ 客户端接入激活系统（首个 demo 已完成）

看图王 z-viewer 已作为**首个客户端**完成激活 / 续验 / 注销接入与实测（见 2.16）：
应用公钥已配置进客户端、激活请求带 `code + deviceId + level + email`、本地 JWT 离线验签 +
启动在线续验、旧令牌（无 email claim）重新激活路径均已落地。此前的接入清单对 z-viewer 全部完成；
**v0.5.2 已于 2026-08-30 正式发布**（见 2.32）。
其余产品（速记鸭、剪贴侠）客户端尚未开发，接入随真实产品一并推进（见 4.3）。

第二个接入方 **z-ffmpeg 的多等级配合改造**（2026-09-01 登记，未开始，跨仓库
`Z:\rust_workplace\z-ffmpeg`）：soft-candy 侧已就绪（激活请求 `level` 传空时服务端按
激活码等级签发，见 2.41），客户端侧仍需：① 激活请求 `level` 传空或提供等级选择；
② 离线验签改为按令牌内 `level` 选公钥（现为单一编译期 `licenseLevel`）；③ 购买页/下单
链接携带所选等级。未改造前老客户端拿非 pro 等级激活码会被 `LEVEL_MISMATCH` 拒绝
（行为安全，但无法升级购买）。明细见 `docs/llm-next-backlog/spec.md` C 节。

### 4.2 第三方服务真实接入

| 事项 | 说明 |
|---|---|
| 虎皮椒商户号 | 下单参数、回调验签、退款接口均按公开文档编写，须小额订单实测后切换 `PAYMENT_PROVIDER=hupijiao` |
| 腾讯 QQ 邮箱 SMTP | ✅ 已实测 | `MAIL_PROVIDER=smtp` + `SMTP_USER`/`SMTP_PASS`（授权码，非登录密码）已配置并实测通过（`go run ./scripts/mailtest <收件邮箱>`，成功送达收件箱，2026-08-25 前）；实现含 10s 超时与 RFC 2047 中文主题编码 |
| OSS + CDN 直传 | 安装包上传已支持 local / OSS REST 签名并接入后台表单（见 2.22）；真实 bucket / AccessKey / CDN 域名实测待人工提供 |
| 占位信息替换 | 支持邮箱/ICP 已改为构建期 `VITE_SUPPORT_EMAIL` / `VITE_ICP_NO` 覆盖（见 `web/src/config.js`）；真实邮箱、备案号、截图与下载地址仍待人工提供 |

### 4.3 真实产品

- **看图王 z-viewer**：✅ **已发布 v0.5.2**（2026-08-30：NSIS 安装包、文件关联、自动更新
  （走自有 GitHub Releases 通道）均已落地，见 2.32；仓库 `Z:\rust_workplace\z-viewer`）；
  soft-candy 激活 + 埋点接入早已完成（见 2.16）。后续版本迭代按发布流程滚动更新
- 速记鸭、剪贴侠：目前仅有种子数据描述，wails 桌面应用本体尚未开发
- 需产出安装包、真实截图、版本号，并接入激活系统

### 4.4 生产部署（共识第 5 节）

- 已备案域名 + Nginx 反代 + acme 自动 HTTPS
- PostgreSQL 系统服务（配置 `timezone='Asia/Shanghai'`，与全项目北京时间口径一致，见 2.35）、systemd 托管
- Go 服务 systemd 单元建议加 `Environment=TZ=Asia/Shanghai`（main.go 已强制北京时间，双保险）
- 环境变量固化（管理员凭据、JWT 密钥、支付与 SMTP 凭据）
- 单二进制构建流水线：`cd web && npm run build` → `go build`

### 4.5 应用埋点（接口 + 落库 + 看板 + 鉴权限流 + 失败重试队列已完成，后续演进见 tracking-design.md 6.1）

- 设计稿：`docs/tracking-design.md`
- 已完成：`/api/v1/apps/:slug/analytics` 路由、`internal/analytics` 组件注册表、
  首个客户端（看图王）会话统计真实上报（见 2.16）、canonical event 落库 `tracking_events` +
  管理端数据看板（见 2.18）、per-app token 埋点鉴权与频率限制（见 2.19）、
  落库失败重试队列 analytics_outbox（见 2.27）、按日留存分析（见 2.30）、
  第二个接入方 z-ffmpeg 走通用 Session 组件落库（见 2.34）、
  全应用统一 Session 组件（slug 改名免疫，见 2.42）
- 未完成：~~更丰富看板维度（留存分析）~~（已随 2.30 完成：cohort = 设备首次活跃日的每日留存表）；
  ~~Web/Wails SDK、外部平台导出~~（已明确不做，
  见 4.7：客户端直接按接入指南埋点章节上报，埋点仅服务本店看板）；
  z-ffmpeg 自有字段（events 页面访问 / presets 等）进看板暂不做（原 byFeature 机制已随 2.45 移除，
  数据保留在 payload JSONB 中按需可查，应用专属看板口径见 2.44）；
  功能使用分布已前后端整体移除（见 2.43 / 2.45），应用专属看板列入未来计划（见 2.44，未开始）

### ~~4.6 仓库收尾与质量项（2026-08-17 排查成文，计划待审阅）~~

已于 2026-08-22 全部完成并超出计划范围（另修复 vite `/uploads` 代理缺失与首页卡片空 `href`），
完成记录见 2.12 与 `.scratch/repo-quality-pass/spec.md`。

### 4.7 明确不做（MVP 后重估）

| 项目 | 重估条件 |
|---|---|
| 开放平台（商户入驻/分成） | 有稳定流水后 |
| macOS 版 | 采购 Apple Developer 证书后 |
| 多规格定价 / 优惠码 | 用户增长后数据驱动 |
| 7 天无理由退货 | 虚拟商品，人工特殊退款已覆盖 |
| 商店桌面客户端（wails 打包前台） | 架构预留，不进 MVP |
| 代码签名 | 证书采购后，消除 SmartScreen 警告 |
| Web/Wails 埋点 SDK | 客户端按 `docs/api-for-app/soft-candy-integration-guide.md` 埋点章节协议直接 HTTP 上报（z-viewer 已按此接入），不再封装 SDK |
| 外部平台 / Webhook 埋点投递（外部 Sink） | 埋点仅服务本店管理看板（`tracking_events` + 看板 + 失败重试队列），无第三方分析诉求 |

### 4.8 大模型下一步候选清单（2026-08-26 A 类已落地）

仓库内可直接闭环的 A 类候选已全部落地（见 2.22），明细与验收口径见
`docs/llm-next-backlog/spec.md`。剩余任务为真实支付/OSS/域名联调，均需人工提供凭据
（z-viewer M5 发布已于 2026-08-30 完成，见 2.32；QQ SMTP 真实授权码实测已于 2026-08-25 前完成，见 4.2）。

## 5. 仓库结构

统一见根 [README.md](../README.md) 的「目录结构」一节，此处不再重复维护。

## 6. 风险备忘

共识第 7 节风险（虎皮椒平台风险、SmartScreen 转化率、个人 SMTP 限额）继续有效；
新增：虎皮椒**退款接口**参数按文档推断，实测前不可用于真实资金操作；
管理端凭据目前以开发值运行，上生产前必须全部替换为环境变量固化的强凭据；
授权等级「停用」仅阻止新激活（activate 返回 403 `LEVEL_DISABLED`），已激活设备续验照常用该等级密钥续签——**有意设计而非遗漏**，语义已写入 `docs/api-for-app/soft-candy-integration-guide.md` 授权激活章节。
