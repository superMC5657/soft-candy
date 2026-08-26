# Spec: ✅ 前台下载入口自动指向最新 stable 版本（移除产品级手填下载地址）

Status: resolved
Feature: storefront-download-latest
Created: 2026-08-26

## 背景

产品上架页有「免费下载地址」手填栏（对应 `apps.download_url`），同时体系内已有完整的
版本发布机制（`app_versions`：platform × stable/beta channel × 版本号，及
`GET /api/v1/apps/:slug/latest` 检查更新接口）。但前台首页卡片与详情页的「免费下载」按钮
直接使用手填的产品级地址，不消费版本表——两套 download URL 并存：手填地址不会随发版自动更新，
可能过期、失配、指错平台（如发布 mac 版后按钮仍指向 windows）。

## 需求

1. **移除产品上架页「免费下载地址」栏**：`apps.download_url` 列、store/admin API 字段、
   上架页表单项全部删除；旧库用 `ALTER TABLE apps DROP COLUMN IF EXISTS download_url` 迁移。
2. **前台下载入口由版本表派生**：公开接口 `GET /api/v1/apps` 与 `GET /api/v1/apps/{slug}`
   返回的 `downloadUrl` 字段运行时取 `app_versions` 最新 `stable` + `windows` 版本安装包地址，
   随版本发布自动更新；产品未发布任何版本时为空字符串，前台隐藏下载按钮（沿用现有
   `v-if="downloadUrl"`，无需改卡片/详情页取值逻辑）。
3. **平台默认**：官网一个产品只有一个「免费下载」按钮位，固定取 `windows`（与客户端检查更新
   默认一致）。

## 明确不做（用户确认）

- 版本表（`app_versions`）结构不动，版本发布/检查更新流程不变
- `GET /apps/:slug/latest` 客户端接口不变
- 不做多平台选择器；macOS 等平台安装包仍通过版本管理页发布，客户端侧自行消费

## 实现要点

- `sql/schema.sql`：`apps` 建表删 `download_url` 列 + `ALTER ... DROP COLUMN IF EXISTS` 迁移
- `internal/store`：`App.DownloadURL` 保留为运行时派生字段（不再落库）；`postgres.go` 的
  `queryApps`/`CreateApp`/`UpdateApp`/种子 INSERT、`seed.go` 删除该列读写
- `internal/api/admin.go`：`adminAppReq` 删除 `DownloadURL`
- `internal/api/api.go`：`listApps`/`getApp` 经 `fillLatestDownloadURL(ctx, app)` 填充
  最新 stable(windows) 下载地址（`LatestVersion` 返回 `ErrNotFound` 时保持为空）
- `web/src/views/admin/AdminApps.vue`：删除「免费下载地址」输入栏，替换为说明提示
- `web/src/api/products.js`：本地 mock 数据删除 `downloadUrl`（降级模式无版本数据，按钮按既有逻辑隐藏）

## 验收

- [x] `sql/schema.sql` 在空库与已含 `download_url` 列的旧库上均幂等可执行（PG 集成测试验证）
- [x] 公开接口 `downloadUrl` 与「stable + windows 最新版本」一致：beta 通道、macos 平台不混入
- [x] 无任何发布版本的产品 `downloadUrl` 为空，前台「免费下载」按钮隐藏
- [x] 发布新 stable 版本后 `downloadUrl` 自动跟随，无需任何产品级配置
- [x] `go vet ./...`、`go test ./...`、PG 集成测试（`SC_TEST_DATABASE_URL`）、`npm run build` 全绿
- [x] 文档同步：`docs/api.md` §4、`docs/project-status.md` 2.26、`docs/llm-next-backlog/spec.md`