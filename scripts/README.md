# scripts/ 脚本索引

开发与运维脚本一览。速查表见根 [README.md](../README.md) 的「实用脚本」一节；
生产部署模板详见 [deploy/README.md](deploy/README.md)。

## 一览

| 脚本 | 用途 | 前置条件 |
|---|---|---|
| [dev.ps1](dev.ps1) | 本地开发环境一键启停 | Docker（PostgreSQL 容器） |
| [ci-check.ps1](ci-check.ps1) | 本地 CI：`go vet` + `go test` + 前端构建 + 文档一致性检查 | 无（自动设 GOCACHE） |
| [check-docs.ps1](check-docs.ps1) | 文档↔代码一致性检查（令牌色值、默认设备数口径、api.md 路径、README 索引链接） | 无 |
| [e2e-admin.ps1](e2e-admin.ps1) | 管理端 API 全流程 e2e 验证 | dev 后端运行中（`:8080`）；调用 [totcp](totcp/) |
| [smoke-public.ps1](smoke-public.ps1) | 前台路由 + 公开 API 冒烟 | 运行中的服务（默认 `:8080`，`-BaseUrl` 可指向线上） |
| [mailtest/](mailtest/) | SMTP 实测：发一封测试邮件验证送达 | `.env` 配好 `MAIL_PROVIDER=smtp` + `SMTP_*` |
| [totcp/](totcp/) | 打印 TOTP 动态码（脚本/curl 登录管理端用） | 传入 Base32 密钥 |
| [deploy/](deploy/) | 生产部署模板（systemd / Nginx / 备份 / 构建） | 见 [deploy/README.md](deploy/README.md) |

## 各脚本说明

### dev.ps1 — 开发环境一键启停

- `pwsh scripts/dev.ps1` 启动：PostgreSQL(Docker) + Go 后端(`:8080`) + 前端 Vite(`:5173`)
- `pwsh scripts/dev.ps1 -Stop` 停止三者（数据卷保留）
- 环境变量从 `.env.dev` 加载；日志写在 `.dev/backend.log`、`.dev/web.log`，进程 PID 也记录在 `.dev/` 下供 `-Stop` 使用

### ci-check.ps1 — 提交前本地 CI

依次执行 `go vet ./...` → `go test ./...` → `web` 前端 `npm run build` →
[check-docs.ps1](check-docs.ps1) 文档一致性检查，任何一步失败即中止。
提交 / 推送前跑一遍，与 CI 检查口径一致。
注意：PG 集成测试默认跳过（由 `SC_TEST_DATABASE_URL` 门控，见根 README「测试」）。

### check-docs.ps1 — 文档一致性检查

grep 级防漂移检查，只扫活文档（`docs/changelog.md` 与 `.scratch/` 属历史记录，不参与）：

1. `frontend-design.md` 的 `--accent` 色值与 `web/src/styles/global.css` 实际令牌一致；
2. `sql/schema.sql` 的 `apps.activation_limit DEFAULT 3` 与活文档「默认 3 台」口径一致，
   活文档不得再现「默认 2 台 / 2 台设备」；
3. `docs/api.md` 记载的管理端路径（max-devices / sync-max-devices / analytics 等）
   在 `internal/api` 路由中真实存在；
4. 根 README「文档索引」里的链接全部可解析。

改动设计令牌、设备数默认值、管理端路由或文档结构后，由此脚本兜底防漏同步。

### e2e-admin.ps1 — 管理端全流程 e2e

对运行中的 `:8080` mock 后端按序验证（全部通过最后打印「全部步骤完成」）：

1. 登录（错误凭据 401 → `totcp` 生成动态码 + dev 密码换 token）
2. 生成 Ed25519 授权等级
3. 前台下单 + 模拟支付
4. 无令牌访问管理接口 401
5. 订单列表
6. 补发卡密（旧码作废、新码不同）
7. 客户端激活 + 在线续验
8. 新增产品 + 编辑下架（下架后前台列表不含）
9. 版本发布 + 公开检查更新接口
10. 一键退款（状态 refunded、前台 CDK 隐藏）

依赖第 1 步的 `go run ./scripts/totcp JBSWY3DPEHPK3PXP`——该密钥即 `.env.dev` 里的
`ADMIN_TOTP_SECRET`（开发用测试密钥），两处需保持一致。

### smoke-public.ps1 — 公开侧冒烟

对运行中的服务依次请求 `/`、`/p/sujiya`、`/faq`、`/admin/login`、
`/api/v1/apps`、`/api/v1/apps/sujiya/latest`（latest 允许 200/404），
任一状态码不符即失败。本地起服务后快速确认没挂；部署后用
`-BaseUrl https://<domain>` 指向线上同样可用。

### mailtest/ — SMTP 连通性实测

`go run ./scripts/mailtest <收件邮箱>`：按 `.env` 里的 SMTP 配置发一封带时间戳的
测试邮件，用于切换 `MAIL_PROVIDER=smtp` 前后验证授权码与送达率。邮件进垃圾箱时
在邮箱端加白名单后重测。

### totcp/ — TOTP 动态码生成器

`go run ./scripts/totcp <BASE32_SECRET>`：打印密钥当前的 6 位动态码。
浏览器登录管理端用绑定器 App 即可；本工具服务于脚本 / curl 登录场景，
`e2e-admin.ps1` 内部即依赖它。

### deploy/ — 生产部署模板

单机部署模板：PostgreSQL 系统服务 + 单二进制 + Nginx 反代 + acme HTTPS。
含 `build-release.ps1`（本地构建发布产物）、`install.sh`、`soft-candy.service`、
`nginx-soft-candy.conf`、`backup.sh`；上架步骤与安全提示见
[deploy/README.md](deploy/README.md)。

## 典型流程

```bash
pwsh scripts/dev.ps1                 # 1. 起开发环境
pwsh scripts/smoke-public.ps1        # 2. 冒烟：服务活着、公开页正常
pwsh scripts/e2e-admin.ps1           # 3. 管理端全流程回归（需 2.x 步骤的 mock 支付渠道）
pwsh scripts/ci-check.ps1            # 4. 提交前：vet + 单测 + 前端构建
```
