# Spec: ✅ 仓库收尾与质量项（PG 集成测试 / app-showcase 手动验证 / 死代码清理 / verify 语义文档 / 空下载地址防护）

Status: resolved
Feature: repo-quality-pass
Created: 2026-08-17

> 本 spec 是 2026-08-17 代码与文档排查后形成的实施计划，**尚未实施**，待用户审阅后
> 转 `ready-for-agent` 执行。审阅时可逐条删改需求，不需要的条目直接删除或划掉。

## 背景

服务端 MVP 已基本收尾（project-status §1–§2，9 个跟踪需求 7 个完成），
剩余工作以真实产品与外部接入为主。排查发现以下仓库内遗留质量项：

1. **Postgres 实现无自动化测试**：所有测试跑在 `MemoryStore` 上，397be1f 修复的
   pgx NULL 扫描 bug（`GetCDKByCode` 对未拉黑 CDK 的 NULL `revoke_reason` 扫描失败，
   导致在线续验 500）正是因为没有 PG 侧测试而漏网；同类 bug 仍可能回归。
2. **app-showcase 手动链路验证**是全仓库唯一未勾选的验收项
   （`.scratch/app-showcase/spec.md`，`ready-for-human`）：
   dev 环境上传封面/配图 → 前台展示 → 移除后回退自动生成窗口。
3. **死代码**：`GetCDKByOrder` 在接口与双实现共三处，零调用方。
4. **verify 停用语义未文档化**：`activateLicense` 检查 `level.Enabled`
   （`internal/api/license.go:133`，403 `LEVEL_DISABLED`），`verifyLicense` 不检查
   （`internal/api/license.go:201` 附近），且 verify 会用停用等级的私钥续签新令牌
   ——「停用」实际只挡新激活，该行为有意保留但从未写进文档。
5. **详情页空下载地址**：产品未配置 `downloadUrl` 时，免费下载按钮（首屏 + 页底
   收尾卡两处）渲染空 `href`；后端 `adminAppReq` 对 `DownloadURL` 不强制必填，
   允许先建产品后补下载地址，因此需要前端展示侧防护。

## 已确认决策（2026-08-17 用户拍板）

- **verify 停用语义：保持现状不改代码**，仅在 `docs/api-for-app/client-license.md`
  写明「停用仅阻止新激活；已激活设备续验不受影响，服务端照常用该等级密钥续签」。
- **前端占位符全部暂缓**：支持邮箱（`web/src/config.js:2`）、ICP 备案号
  （`web/src/config.js:3`）、产品下载地址（`web/src/api/products.js:14,43`、
  `internal/store/seed.go:14,32`）上线前统一替换，本批不动。

## 需求

1. **Postgres 集成测试**：新增 `internal/store/postgres_test.go`，环境变量门控，
   覆盖 pgx NULL 扫描风险点与核心 SQL 路径，未配置环境时自动跳过。
2. **app-showcase 手动链路验证**：dev 环境完整走一遍上传/展示/移除回退链路，
   勾选最后一项验收并关闭该 spec。
3. **死代码清理**：删除 `GetCDKByOrder` 三处（接口 + 双实现）。
4. **verify 停用语义补文档**：`client-license.md` 行为说明 + project-status 风险备忘。
5. **详情页 downloadUrl 空值防护**：未配置时隐藏「免费下载」按钮（首屏与页底两处），
   不渲染空链接。

## 实现要点

### 1. Postgres 集成测试

- 门控：读 `SC_TEST_DATABASE_URL`（指向 PG **服务器**的 DSN，如
  `postgres://softcandy:***@localhost:5432/postgres`）；未设置时 `t.Skip`，
  保证 `go test ./...` 默认全绿、不依赖 Docker。
- 测试库准备：连接服务器 DSN → `DROP DATABASE IF EXISTS softcandy_test WITH FORCE`
  → `CREATE DATABASE softcandy_test` → 读 `../../sql/schema.sql`
  → 复用 `NewPostgresStore(ctx, testDSN, schemaSQL)`（构造器本身执行幂等迁移）。
  专用库名 `softcandy_test`，不触碰开发库 `softcandy`。
- 用例：
  - `GetCDKByCode`：未拉黑 CDK（NULL `revoke_reason`/`revoked_at`，397be1f 回归场景）；
    已拉黑返回 `Revoked` 且带出拉黑时间与原因
  - 订单状态机：CreateOrder → GetOrderByNo → MarkOrderPaid → 重复置 paid 返回
    `ErrNotPending` → MarkOrderExpired
  - CreateCDK → BindDevice 次数上限 `ErrLimitExceeded` → GetActivation →
    UnbindDevice / `ErrNotFound`
  - `RevokeCDKsByOrder`：拉黑记录 + 同事务解绑全部设备
  - PublishVersion / LatestVersion：数字分段排序（1.2.10 > 1.9.0）
  - UpdateApp：features 整体替换、`coverImageUrl` / `features[].imageUrl` 往返
  - LicenseLevel CRUD 往返（Create / Get / Update `Enabled` / Delete）
- 运行方式（写入 project-status §2.6）：
  `docker compose --env-file .env.dev up -d` 后
  `SC_TEST_DATABASE_URL=postgres://softcandy:softcandy_dev_password@localhost:5432/postgres go test ./internal/store/ -count=1`

### 2. app-showcase 手动链路验证

- `pwsh scripts/dev.ps1` 启动本地环境（Docker PG + 后端 :8080 + 前端 :5173）。
- 生成一张小尺寸测试 PNG。
- 浏览器自动化走链路：`/admin/login`（devpassword）→ 编辑速记鸭 → 上传封面 +
  一个功能点配图 → 保存 → 前台首页卡片与 `/p/sujiya` 确认展示图片 → 回管理后台
  移除封面 → 前台确认回退 CSS 示意窗口（`AppWindowMock`）。
- 完成后更新 `.scratch/app-showcase/spec.md`：勾选最后一项验收、
  `Status: ready-for-human` → `resolved`、标题加 ✅（AGENTS.md 约定）。
- `pwsh scripts/dev.ps1 -Stop` 收尾。
- 若本机 Docker 不可用：该项转待办并如实报告，其余项不受影响。

### 3. 死代码清理

删除以下三处（已确认全仓库零调用）：

- `internal/store/store.go:141`（接口声明）
- `internal/store/postgres.go:241`（PG 实现）
- `internal/store/memory.go:351`（内存实现）

### 4. verify 停用语义补文档

- `docs/api-for-app/client-license.md`：verify 行为说明处写明
  「等级停用仅阻止新激活（activate 返回 403 `LEVEL_DISABLED`）；
  已激活设备续验不受影响，服务端照常用该等级密钥续签」。
- `docs/project-status.md` 风险备忘同步一句：此为有意设计，非遗漏。

### 5. 详情页 downloadUrl 空值防护

- `web/src/views/ProductDetail.vue`：`product.downloadUrl` 为空时不渲染
  「免费下载」按钮（首屏 + 页底收尾卡两处），避免空 `href`。
- 后端 `adminAppReq` 不加必填校验（保持「先建产品、后补下载地址」的工作流）。

## 验收

- [x] `SC_TEST_DATABASE_URL` 未设置时 `go test ./...` 全绿（集成测试自动跳过）
- [x] 设置后 `go test ./internal/store/ -count=1` 全绿，覆盖 NULL 拉黑字段回归等全部用例（7 用例 1.5s）
- [x] `GetCDKByOrder` 三处删除，`go build ./...` / `go test ./...` 通过（`database/sql` 导入一并移除）
- [x] `client-license.md` 写明停用语义；project-status 风险备忘同步
- [x] downloadUrl 为空时详情页不再渲染空链接按钮（首屏 + 页底两处）；`npm run build` 通过
- [x] app-showcase 手动链路验证完成，其 spec 勾选最后一项、转 resolved、标题 ✅
- [x] 文档同步完成：project-status §2 增补本批完成项；本 spec 标题加 ✅

## 实施记录（2026-08-22）

全部 5 项按执行顺序完成，另发现并处理三个计划外事项：

1. **PG 集成测试**：`internal/store/postgres_test.go`，7 个用例——GetCDKByCode 未拉黑（NULL 扫描回归，
   397be1f 场景）/ 订单状态机（含 ErrNotPending、ErrNotFound、CDK 覆盖值回读）/ BindDevice 次数上限与
   解绑释放名额 / RevokeCDKsByOrder 拉黑+同事务解绑 / 版本数字分段排序 / UpdateApp features 整体替换与
   封面配图往返（含下架可见性）/ LicenseLevel CRUD 与唯一约束。
   专用库 `softcandy_test` 每次 DROP+CREATE，`WITH (FORCE)` 语法（注意：FORCE 须带括号）。
2. **文档错误修正**：project-status §2.5 原示例「1.2.10 > 1.9.0」不成立（数字分段下 1.9.0 更新），
   已改为正确示例「1.10.0 > 1.9.0」（字典序会误判的场景）；代码实现（`string_to_array(...)::int[]`）
   本来就正确，集成测试已覆盖。
3. **vite `/uploads` 代理缺失**：dev 前端（:5173）下管理端上传的图片全部 404→HTML→`@error` 回退，
   是 app-showcase 手动验证当初无法在 dev 走通的原因；`web/vite.config.js` 已补代理。
4. **首页卡片空 href 防护（扩展）**：验证时发现无 downloadUrl 的产品（如库里历史数据「看图王」）
   首页卡片同样渲染空 `href`，`ProductCard.vue` 已加同款 `v-if` 防护。
5. **app-showcase 验证方式**：会话内浏览器（IAB）无法触发文件选择与部分点击，
   上传/移除以等价 API 调用完成（同表单调用的接口），前台展示与回退由浏览器全量验证；
   详见 `.scratch/app-showcase/spec.md` 验证记录。

## 明确不做（本批边界）

- 前端占位符替换（上线前统一处理，见「已确认决策」）
- verify 代码行为变更（有意保持现状，仅文档化）
- OSS 直传、埋点落库（属 project-status §4 其他规划项，不混入本批）

## 执行顺序

死代码清理（最简）→ PG 集成测试编写与运行 → downloadUrl 防护 → 文档补充 →
全量验证（`go test ./...` / 集成测试 / `npm run build`）→ dev 环境浏览器手动链路验证
（放最后，需要起服务）→ 文档同步收尾。
