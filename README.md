# 软糖铺（soft-candy）

自营软件商店：免费下载 + 应用内解锁。销售自研桌面应用（首个接入方为看图王，产品标识 z-viewer，Tauri 2 实现），商店侧提供产品展示、下单支付、自动发卡（CDK）、异步邮件送达（持久化队列，失败自动重试）、Ed25519 在线激活/续验、应用埋点接收（per-app token 鉴权 + 限流 + 管理端数据看板）与版本分发。

- 前台：产品落地页（免费下载优先）、下单、订单结果、FAQ
- 管理后台（`/admin`）：产品上架、发卡、订单/退款、版本发布、媒体上传、授权档位与密钥管理、数据看板（含留存分析）、邮件/埋点队列查看与重试

## 技术栈

| 层 | 选型 |
|---|---|
| 后端 | Go 1.26 + Gin + pgx/v5（无 ORM，直写 SQL） |
| 数据库 | PostgreSQL 16（本地用 docker compose 起） |
| 前端 | Vue 3 + Vue Router + Vite 5（前台与管理后台同一个 SPA） |
| 部署形态 | 单二进制：`go:embed` 打入前端产物与建表语句，一个进程服务 API、静态资源与页面 |

依赖极少：Go 直接依赖仅 `gin` 与 `pgx/v5`；前端运行时依赖仅 `vue` 与 `vue-router`。

## 快速开始

前置要求：Go 1.26+、Node.js（带 npm）、Docker（本地 PostgreSQL）、PowerShell 7（`pwsh`）。

```powershell
pwsh scripts/dev.ps1        # 一键启动；-Stop 停止
```

该脚本会依次：读取 `.env.dev` → `docker compose up -d` 启动 PostgreSQL（等待健康检查）→ 构建并启动后端（`:8080`）→ 启动 Vite 开发服务器（`:5173`，代理 `/api` 与 `/uploads` 到后端）。

- 前台：<http://localhost:5173/>
- 管理后台：<http://localhost:5173/admin/login>（dev 密码 `devpassword`，TOTP 已在 dev 配置中关闭）
- 支付默认走 mock 渠道，下单后会跳模拟支付页完成闭环
- 日志：`.dev/backend.log`、`.dev/web.log`

停止：`pwsh scripts/dev.ps1 -Stop`（结束后端与前端进程树、停数据库容器，数据卷保留）。

## 配置

加载规则：启动时先读根目录 `.env`，再按 `APP_ENV` 读 `.env.<APP_ENV>`（如 `.env.dev`）；已存在的环境变量优先于文件。参考 `.env.example` 与 `.env.dev`。

| 分组 | 变量 | 默认值 | 说明 |
|---|---|---|---|
| 站点 | `PORT` | `8080` | 后端监听端口 |
| | `SITE_BASE_URL` | `http://localhost:8080` | 对外站点地址（拼接支付回跳、邮件链接） |
| 存储 | `STORE_DRIVER` | `memory` | `postgres` 生产用；`memory` 仅本地联调，重启即失 |
| | `DATABASE_URL` | — | PostgreSQL 连接串 |
| | `UPLOAD_DIR` | `uploads` | 管理端媒体上传目录（经 `/uploads` 静态服务） |
| | `STORAGE_DRIVER` | `local` | 安装包存储：`local` 写 `UPLOAD_DIR/binaries`；`oss` 使用阿里云 OSS REST 签名直传 |
| | `STORAGE_OSS_BUCKET` / `STORAGE_OSS_ENDPOINT` | — / `https://oss-cn-hangzhou.aliyuncs.com` | OSS bucket 与不含 bucket 的 endpoint |
| | `STORAGE_OSS_ACCESS_KEY_ID` / `STORAGE_OSS_ACCESS_KEY_SECRET` | — | OSS AccessKey（生产必须用最小权限子账号） |
| | `STORAGE_OSS_CDN_BASE_URL` | — | OSS 文件的公开/CDN 访问前缀，返回给版本发布的 `downloadUrl` |
| 支付 | `PAYMENT_PROVIDER` | `mock` | `hupijiao` 为虎皮椒；mock 提供模拟支付页 |
| | `HUPIJIAO_APPID` / `HUPIJIAO_APPSECRET` | — | 虎皮椒商户凭据 |
| | `HUPIJIAO_API_URL` / `HUPIJIAO_REFUND_URL` | 官方地址 | 支付/退款接口地址 |
| 邮件 | `MAIL_PROVIDER` | `console` | `smtp` 真实发信；`console` 仅打日志 |
| | `SMTP_HOST` / `SMTP_PORT` | `smtp.qq.com` / `587` | SMTP 服务器 |
| | `SMTP_USER` / `SMTP_PASS` | — | 账号 / 授权码（QQ 邮箱填授权码） |
| | `SMTP_FROM` | 取 `SMTP_USER` | 发件人 |
| 管理端 | `ADMIN_PASSWORD` | — | 管理后台密码 |
| | `ADMIN_TOTP_ENABLED` | `true` | 是否启用动态口令二次校验 |
| | `ADMIN_TOTP_SECRET` | — | Base32 密钥 |
| | `ADMIN_JWT_SECRET` | — | 管理端 JWT 签名密钥 |

注意：`ADMIN_*` 凭据未配置时启动会随机生成并打印到日志（重启即变），仅适合本地。Ed25519 授权密钥不是环境变量——按应用、按授权档位存于数据库，可在管理后台生成与校验。

## 数据库

没有独立迁移工具：启动时自动执行 `sql/schema.sql`（全部 `CREATE TABLE IF NOT EXISTS`，幂等），apps 表为空时写入种子数据。表：`apps`、`app_features`、`orders`、`cdks`、`app_license_levels`、`activations`、`app_versions`、`tracking_events`（埋点）、`mail_outbox`（邮件队列）、`analytics_outbox`（埋点重试队列）。

本地 PostgreSQL：`docker compose up -d`（postgres:16-alpine，带健康检查，数据落在 `postgres_data` 卷）。

## 测试

```bash
go test ./...          # 单元测试，无外部依赖
```

PostgreSQL 集成测试默认跳过，由 `SC_TEST_DATABASE_URL` 门控；使用专用 `softcandy_test` 库（每次运行前删除重建），不影响开发库：

```bash
# Git Bash
SC_TEST_DATABASE_URL=postgres://softcandy:softcandy_dev_password@localhost:5432/postgres \
  go test ./internal/store/ -count=1

# PowerShell
$env:SC_TEST_DATABASE_URL='postgres://softcandy:softcandy_dev_password@localhost:5432/postgres'
go test ./internal/store/ -count=1
```

另有管理端全流程 e2e 脚本（下单 → 模拟支付 → 登录 → 管理接口），对运行中的 `:8080` mock 后端执行：`pwsh scripts/e2e-admin.ps1`。

## 构建与运行

```bash
cd web && npm install && npm run build   # 产出 web/dist（go:embed 要求其存在）
go build -o soft-candy .                 # 单二进制
```

单二进制自服务：`/api/v1/*` 走 Gin；`/uploads/*` 静态文件；其余路径服务嵌入的 SPA（Vue Router history 模式，未命中文件回退 `index.html`）。前台路由 `/`、`/p/:slug`、`/buy/:slug`、`/order/:orderNo`、`/faq`；管理后台 `/admin`（登录后含订单/产品/版本/授权页）。

## 目录结构

```
soft-candy/
├── main.go              # 入口：装配配置/存储/路由；embed schema 与前端产物
├── internal/
│   ├── api/             # HTTP 路由与处理器（前台 + /api/v1/admin 管理端）
│   ├── auth/            # 管理端登录与 JWT 鉴权
│   ├── cdk/             # 激活码（CDK）生成与兑换
│   ├── config/          # 环境变量与 .env 加载
│   ├── license/         # Ed25519 授权签发/验签（多等级）
│   ├── mail/            # 邮件发送（console / SMTP）+ 异步/持久化 outbox 队列
│   ├── pay/             # 支付渠道（mock / 虎皮椒）与回调
│   ├── storage/         # 安装包上传（local / 阿里云 OSS 签名直传）
│   ├── store/           # PostgreSQL 存储（pgx，含幂等迁移与集成测试）
│   └── analytics/       # 埋点接收（组件注册表 + 通用 Session 组件）与持久化重试队列
├── web/                 # Vue3 前端（前台 + 管理后台）
├── sql/schema.sql       # 幂等建表语句
├── scripts/             # 开发与运维脚本（见下表）
├── uploads/             # 管理端上传的媒体文件
└── docs/                # 设计、API 与状态文档（见下）
```

## 实用脚本

| 命令 | 用途 |
|---|---|
| `pwsh scripts/dev.ps1` | 一键启动/停止本地开发环境（`-Stop` 停止） |
| `pwsh scripts/e2e-admin.ps1` | 管理端 API 全流程 e2e 验证 |
| `go run ./scripts/mailtest <收件邮箱>` | 按 SMTP 配置发测试邮件，验证送达 |
| `go run ./scripts/totcp <BASE32_SECRET>` | 打印管理端 TOTP 动态码 |
| `pwsh scripts/ci-check.ps1` | 本地 CI：`go vet` + `go test` + `npm run build` + 文档一致性检查 |
| `pwsh scripts/smoke-public.ps1` | 对运行中的服务做前台路由/公开 API smoke（默认 `:8080`） |
| `pwsh scripts/deploy/build-release.ps1` | 构建发布单二进制 `dist/soft-candy.exe` |
| 详见 [scripts/deploy/README.md](scripts/deploy/README.md) | 生产部署模板：systemd / Nginx / 备份 / 安装脚本 |

各脚本详细用法、前置条件与依赖关系见 [scripts/README.md](scripts/README.md)。

## 文档索引

| 文档 | 内容 |
|---|---|
| [docs/consensus.md](docs/consensus.md) | 需求共识：定位、商业模式、授权与分发方案、MVP 边界（实现的权威依据） |
| [CONTEXT.md](CONTEXT.md) | 领域术语与核心流说明（单上下文仓库） |
| [docs/adr/](docs/adr/) | 架构决策记录：授权、邮件 outbox、埋点、单二进制部署 |
| [docs/project-status.md](docs/project-status.md) | 项目状态单一入口：概览、规划中工作、本地环境搭建、风险备忘（只维护「当前状态」） |
| [docs/changelog.md](docs/changelog.md) | 版本历史（2.1 起追加式记录，与 commit 标题版本号一致） |
| [docs/api.md](docs/api.md) | 商店前后端 API 契约 |
| [docs/api-for-app/soft-candy-integration-guide.md](docs/api-for-app/soft-candy-integration-guide.md) | 上架应用（桌面客户端，框架不限）接入指南（单文件自包含，可直接发给接入方 / AI 编码助手）：授权激活、埋点上报、检查更新；首个接入方看图王（产品标识 z-viewer）已实测 |
| [docs/tracking-design.md](docs/tracking-design.md) | 埋点上报与解析设计 |
| [docs/frontend-design.md](docs/frontend-design.md) | 前端设计：设计令牌、信息架构、各页说明 |
| [docs/design/](docs/design/) | UI 草图（首页 / 详情 / 下单流程） |
| [docs/llm-next-backlog/spec.md](docs/llm-next-backlog/spec.md) | 已归档的历史任务清单（A 类全部落地）；仍有效的待办以 project-status §4 为准 |
