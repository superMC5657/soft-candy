# 大模型下一步可执行任务清单（A 类已执行）✅

> Status: resolved
> **已归档（2026-09-02）**：本清单已转为历史实施记录，不再维护；仍有效的待办
> （虎皮椒商户号、OSS/占位信息联调、生产上架、z-ffmpeg 多等级客户端改造等）
> 统一以 `docs/project-status.md` §4「规划中工作」为准。
> 更新日期：2026-09-02
> 用途：从 `docs/project-status.md`、`docs/tracking-design.md` 与仓库当前实现梳理出的后续任务。
> 本文件由候选盘点转为实施记录；真实支付/SMTP/OSS/域名联调仍需人工前置。

## 结论

当前没有 `needs-triage` 或 `needs-info` 的 open issue；`.scratch` 内所有已跟踪 ticket 均为
`resolved`。可推进的剩余工作主要来自 `docs/project-status.md` §4 的“未完成”项，以及仓库内目前
只有数据库/API 能看、缺管理界面的挂账能力。

## A. 可直接交给大模型的候选（仓库内闭环）

### A1. ✅ 邮件 outbox 管理后台

- 来源：`.scratch/mail-persistent-queue/spec.md` 未完成项；`mail_outbox` 已落库，`pending / sent / dropped`
  状态与 `last_error` 已可查，但目前仍只能查数据库。
- 范围：
  - `store.Outbox` 增加“分页查询队列”与“手动重试”能力，Postgres + Memory 双实现语义一致。
  - 管理端 API 增加邮件队列列表、详情、重试 `pending` / `dropped` 邮件。
  - 管理后台新增“邮件队列”页面：状态筛选、错误信息、重试操作。
  - 单元测试 + PG 集成测试 + API 测试 + `docs/api.md` / `docs/project-status.md` 同步。
- 验收口径：管理后台能看到一封邮件的尝试次数、状态、错误；重试后状态变更正确；不依赖真实 SMTP 凭据。

### A2. ✅ 埋点看板导出与增强

- 来源：`docs/tracking-design.md` §6 / `docs/project-status.md` §4.5 未完成项：
  “外部平台导出、更丰富看板维度（留存 / 功能使用分布）”。
- 范围：
  - 现有 `GET /admin/analytics/summary` 增加 CSV 导出，或新增 `/admin/analytics/export` 导出筛选窗口的原始/聚合数据。
  - 看板增加一个高价值维度，例如按日留存或功能使用分布（取决于 `payload` 里可用的字段）。
  - 前端保持零图表库风格，导出为表格/文件；测试与文档同步。
- 验收口径：按 `app` 与 `days` 筛选可导出；数据与现有 summary 口径一致；不引入外部分析服务依赖。

### A3. ✅ OSS 直传模块（接口 + 本地/OSS 签名适配器 + 后台表单）

- 来源：`docs/consensus.md` §4、`docs/project-status.md` §4.2。
- 范围：
  - 先抽象安装包上传存储接口，保留当前“填写外链”兼容路径。
  - 实现本地存储或 OSS-SDK 适配器；真实 OSS 凭据缺省时用本地/mock 适配器保证可测。
  - 管理后台版本发布表单支持“选择文件直传”和“填写外链”两种模式。
  - 校验文件类型、大小、随机文件名；测试覆盖上传成功/失败/超限/未认证。
- 验收口径：无真实 OSS 凭据也能跑通本地直传闭环；接 OSS 只替换适配器与配置，不改客户端协议。
- 依赖：真实 bucket/CDN 域名需要人工提供，但代码实现可以在本仓库完成。

### A4. ✅ 生产部署与运维脚本

- 来源：`docs/project-status.md` §4.4。
- 范围：
  - `scripts/` 增加 systemd unit、Nginx reverse-proxy 配置、acme 说明、Postgres 与 uploads 备份脚本。
  - 增加 release 构建流水线（前端构建 → `go build` 单二进制 → 产物）。
  - 保持凭据全部走环境变量，不写死真实域名/密钥。
- 验收口径：本地可用配置模板生成完整部署目录；文档写明域名和证书替换点。
- 依赖：真实域名、服务器、证书由人工提供，脚本可先行编写与 dry-run。

### A5. ✅ UI smoke 与 CI

- 范围：
  - 在现有 `scripts/e2e-admin.ps1` API 链路之上增加前端 smoke：首页、详情、下单/模拟支付、管理登录。
  - 可选择 Playwright 或保留轻量脚本；纳入本地一键验证与可选的 CI。
- 验收口径：`npm run build` + smoke 流程可重复执行；不依赖真实支付/SMTP。

### A6. ✅ 领域与架构文档补齐

- 范围：
  - 按 `docs/agents/domain.md` 单上下文约定补 `CONTEXT.md` 术语表（产品、订单、CDK、激活、等级、埋点等）。
  - 为已落地的关键决策补 `docs/adr/`，例如 Ed25519 授权、持久化邮件 outbox、埋点 canonical event、单二进制部署。
- 验收口径：新 agent 读文档后能正确使用领域术语；ADR 与当前实现无冲突，若有冲突明确标出。

## B. 可开发但真实联调需要人工前置

| 任务 | 大模型可做 | 人工前置 |
|---|---|---|
| 虎皮椒真实接入 | 整理分段接入/回验/退款实测清单 | 真实商户号 + 小额订单 |
| ~~QQ SMTP 实测~~ | 已有 `scripts/mailtest` | ✅ 已完成：真实授权码实测通过（成功送达收件箱，2026-08-25 前） |
| OSS + CDN 实测 | 完成存储适配器与 UI | bucket / AccessKey / CDN 域名 |
| 占位信息替换 | 集中配置并清理硬编码 | 真实支持邮箱、ICP 备案号、截图、下载地址 |
| 生产上架 | 生成 systemd/Nginx/备份/发布脚本 | 已备案域名 + 服务器 |

## C. 跨仓库候选

- ~~z-viewer（`Z:\rust_workplace\z-viewer`）M5 发布：NSIS 安装包、文件关联、检查更新联调。~~
  ✅ **已完成（2026-08-30）**：v0.5.2 已打 tag 推送 GitHub，NSIS 安装包（currentUser、简体中文）、
  文件关联、`tauri_plugin_updater` 自动更新（走 `z-viewer-release` 仓库自有 GitHub Releases 通道）
  均已落地，详见 soft-candy `docs/project-status.md` §2.32。
  soft-candy 侧 `latest` API 与接入文档保持就绪（v0.5.2 版本条目已录入，2026-08-30），作为商店侧/备用通道。

- 多等级（ultra…）客户端配合改造（z-ffmpeg，2026-09-01 登记，未开始）：soft-candy 已移除
  产品级默认授权等级，订单等级由下单请求 `level` 指定（见 `docs/project-status.md` §2.41）。
  客户端侧仍需配套：① 激活请求 `level` 传空（服务端按激活码等级签发）或提供等级选择；
  ② 离线验签 `offline_verify` 改为按令牌内 `level` 查 `licensePublicKeys` 表选公钥（现为
  单一编译期 `licenseLevel`）；③ 购买页/下单链接携带所选等级。未改造前老客户端拿
  非 pro 等级激活码会被 `LEVEL_MISMATCH` 拒绝（行为安全，但无法升级购买）。

## 建议执行顺序

1. A1：补最显眼的“已落库但无 UI”缺口。
2. A3：把安装包上传和当前“填外链”的过渡状态收口。
3. A2：让埋点数据可导出，便于真实上线后人工分析。
4. A4/A5：为正式部署和回归建立基础。
5. A6：随架构演进补文档，不阻塞功能开发。

## 未完成

- 真实虎皮椒商户号、OSS bucket/CDN 域名、备案域名与真实产品截图仍待人工提供后做真实联调
  （QQ SMTP 授权码实测已于 2026-08-25 前完成，从本清单移除）。
- ~~z-viewer M5 发布在另一个仓库，需要单独授权后执行。~~
  ✅ 已完成（2026-08-30，v0.5.2 已发布，见 C 节与 `docs/project-status.md` §2.32）。

## 完成记录（2026-08-26）

- A1：新增 `mail_outbox` 管理列表/重试 API、`/admin/mail` 页面；Memory/Postgres 双实现与 API/PG 测试通过。
- A2：新增 `GET /admin/analytics/export` CSV 导出，看板新增“按架构”“按图片格式”维度并聚合
  z-viewer `formats` 功能使用分布，前端提供“导出 CSV”按钮。
- A3：新增 `internal/storage.Uploader`、本地磁盘与阿里云 OSS REST 签名实现，管理端安装包上传表单；真实 OSS 联调待凭据。
- A4：新增 `scripts/deploy/`：systemd、Nginx、install、backup、build-release。
- A5：新增 `scripts/ci-check.ps1` 与 `scripts/smoke-public.ps1`。
- A6：新增根 `CONTEXT.md` 与 `docs/adr/0001-0004`。
- B 补充：支持邮箱/ICP 改为构建期 `VITE_SUPPORT_EMAIL` / `VITE_ICP_NO` 覆盖，不再要求改前端源码即可上线。
- 验证：`go test ./...`、`go vet ./...`、`npm run build` 全绿。

### A1 评审修复（2026-08-26）

- `QueuedMail.ID` 补 `json:"id"`，列表项统一输出前端使用的 `id` 字段，修复 ID 列与重试按钮。
- `RetryMail` 不再重置在途租约/退避中的 `pending`；仅 `dropped` 或未进入处理窗口的待发邮件可手动重试，
  Memory / Postgres 语义一致，并新增 raw JSON 与租约竞态回归测试。

### A2/A3 评审修复（2026-08-26，uncommit 改动评审）

- **安装包上传返回绝对 URL（P2）**：`LocalUploader` 新增 `BaseURL` 字段并注入 `SiteBaseURL`，
  `POST /admin/binaries` 返回的 downloadUrl 由相对路径改为绝对 URL（如
  `https://example.com/uploads/binaries/xxx.exe`），桌面客户端可直接解析下载。
- **byFeature 聚合溢出钳制（P2）**：`formats` 计数来自客户端，`SUM(bigint)` 对接近 int64 上限的值
  会溢出、超长数字字符串 cast 报错。聚合改为「9 位数字正则 + `LEAST(SUM(...), MaxInt64)`」双层钳制，
  恶意负载不再让 `/admin/analytics/*` 返回 500。
  （注：byFeature 聚合已于 2026-09-01 随功能分布下线整体移除，见 `docs/project-status.md` 2.45）
- **CSV 公式注入防护（P3）**：导出新增 `csvSafe`，对以 `= + - @ tab CR` 开头的单元格加单引号前缀，
  防止客户端可控字段在 Excel/LibreOffice 中被当公式执行。
- 验证：新增 `TestLocalUploaderAbsoluteURLWithBaseURL`、`TestCSVSafe`、
  `TestAdminAnalyticsExportSanitizesCells`、`TestPGTrackingSummaryClampsFeatureCounts` 回归用例，
  `go test ./...` 与 PG 集成测试全绿。

### 发布脚本与 analytics 聚合回归修复（2026-08-26）✅

继续对 release/analytics 代码做评审后修复：

- `scripts/deploy/build-release.ps1` 的仓库根路径由 `scripts` 上移两级，发布脚本从根目录执行
  `web` 构建与 Go build。
- `TrackingSummary` 的 `byFeature` 查询增加
  `jsonb_typeof(te.payload -> 'formats') = 'object'`，不再因合法 `"formats": null` 返回 500
  （该查询已于 2026-09-01 随 byFeature 移除，见 `docs/project-status.md` 2.45）。
- Memory `featureCounts` 改为按原始 JSON 值解析，只累加 1..9 位十进制数字（含数字字符串），
  累加时钳制到 `MaxInt64`，与 Postgres 语义一致。
- 新增 Memory 聚合与钳制回归测试，并扩展 PG 集成测试覆盖 null 与数字字符串。

### 前台下载入口自动指向最新 stable（移除产品级手填下载地址，2026-08-26）✅

需求与验收记录见 `.scratch/storefront-download-latest/spec.md`。

- 产品上架页「免费下载地址」手填栏对应 `apps.download_url`，与已有版本发布体系
  （`app_versions` + stable/beta channel + latest 查询）并存且不被前台消费：
  手填地址不会随发版自动更新，容易过期/失配。
- `apps` 表删除 `download_url` 列（含旧库 `ALTER TABLE ... DROP COLUMN IF EXISTS` 迁移），
  store/admin API/上架页表单同步移除该字段。
- 公开接口 `GET /api/v1/apps` 与 `GET /api/v1/apps/{slug}` 的 `downloadUrl` 改为运行时取
  `app_versions` 最新 `stable` + `windows` 版本安装包地址（`fillLatestDownloadURL`），
  随版本发布自动更新；无任何发布版本时为空，前台隐藏下载按钮。
- 新增 `TestStorefrontDownloadFromLatestStable`（无版本为空、列表/详情同步派生、
  beta 与 macos 不混入、新版本自动跟随）；`go test ./...`、PG 集成测试、`npm run build` 全绿。
