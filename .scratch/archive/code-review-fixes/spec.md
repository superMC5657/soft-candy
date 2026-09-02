# Spec: ✅ 双轴 Code Review 修复（SMTP 重复发信 / 上传 413 绕过 / 详情页边界 / 五处去重）

Status: resolved
Feature: code-review-fixes
Created: 2026-08-22

## 背景

对 `f265173..4aeb96a`（HEAD~7..HEAD，覆盖 smtp发信、文档重组、详情页展示+后台编辑、
未拉黑激活码续验、免费下载优先改版、仓库收尾质量项共 7 个提交）跑了 Standards / Spec
双轴 code review。Standards 轴 7 项发现（2 处文档化标准偏差 + 5 处代码异味），
Spec 轴 9 项（2 部分完成 + 3 越界 + 4 实现存疑）。本 spec 记录修复与同步情况，
review 全文见会话报告（两轴独立汇总，不跨轴排名）。

## 需求（全部 ✅）

1. ✅ **SMTP 重复发信风险（Spec 轴最重）**：`internal/mail/smtp.go` 中 `w.Close()` 成功
   即邮件已被服务端接受（DATA 完成 250），其后 `return client.Quit()` 把 QUIT 失败当
   发送失败——调用方（支付回调发卡路径）重试会对同一订单重复发信。改为 `_ = client.Quit()`
   忽略收尾失败；新增集成测试「假服务器 DATA 接受后直接断开（不回 QUIT 221）」断言
   Send 返回 nil 且邮件已投递。
2. ✅ **上传 413 预检可绕过**：`internal/api/admin_media.go` 的 Content-Length 预检在
   chunked 请求（`ContentLength == -1`）下失效，超大包会完整解析后才被
   `fileHeader.Size` 拒绝。补 `http.MaxBytesReader` 在读取时兜底截断，
   `*http.MaxBytesError` 映射 413 `PAYLOAD_TOO_LARGE`；新增「超大 multipart +
   `ContentLength = -1` 模拟 chunked」测试断言解析阶段即 413。
3. ✅ **版本行零值时间**：`ProductDetail.vue` `versionLabel` 原判 `if (!v.publishedAt)`，
   但 Go 零值 `time.Time` 序列化为 `"0001-01-01T00:00:00Z"`（truthy 字符串），会渲染
   「0001-01-01 更新」。改为解析后校验时间戳非法或 ≤0 时只显示版本号。
4. ✅ **空按钮区容器**：`downloadUrl` 为空时详情页首屏 `.actions` div 空渲染
   （白占 30px margin）。容器加 `v-if="product.downloadUrl"` 整体隐藏。
5. ✅ **`admin.js` 401/错误整形去重**：`uploadImage()` 逐行复制 `request()` 的
   401 踢回 + 错误对象构造。抽 `handleResponse(res, fallbackMsg, redirectOn401)`，
   两处共用；`request()` 传 `withAuth` 保持登录接口 401 不重定向的原行为。
6. ✅ **封面展示去重**：封面 `<img>` + 失败回退 `AppWindowMock` + `.cover` 样式在
   `ProductCard.vue` / `ProductDetail.vue` 双份重复。收敛为
   `web/src/components/ProductCover.vue`（props：`product` / `large`）；
   详情页按 `:key="product.slug"` 重挂载，产品切换时失败态随之重置。
7. ✅ **AdminApps 上传函数合并**：`pickCover` / `pickFeatureImage` 共用
   「取文件 → 上传 → 赋值 → 通知」骨架，抽 `uploadAsset(e, assign, failMsg, onSettle)`，
   两个入口变一行封装，模板不动。
8. ✅ **`"apps"` 字面量收敛**：上传子目录在三处各写一份（`adminUploadMedia` 目录拼接、
   响应 URL 前缀、`main.go mountUploads`）。收敛为导出常量 `api.UploadAppSubdir`，
   目录与 URL 同源；既有测试断言 `/uploads/apps/` 前缀与磁盘路径，天然防漂移。
9. ✅ **PG features 写入去重**：`postgres.go` `CreateApp`/`UpdateApp` 重复的
   features INSERT 循环收敛为 `insertAppFeatures`（UpdateApp 保留先 DELETE）。
   apps 列名清单保留手写枚举——手写 SQL 是本仓库惯例，动态拼接降可读性。
10. ✅ **文档同步**：`frontend-design.md` §3.4 补主按钮放大变体（详情页首屏 CTA
    高 50px / min-width 200px / 17px，系 free-download-landing 已验收设计）；
    `.scratch/activation-email-auth/spec.md` 过期路径
    `docs/client-license.md` → `docs/api-for-app/client-license.md`；
    smtp-mail / free-download-landing spec 补修复记录；project-status 新增 §2.13。

## 明确不做（review 判定接受，记录不修）

- **AdminApps 管理端硬编码色**（`#f0f0f2` 等）：frontend-design §2 明确管理端
  「偏工具化」豁免，且沿用 AdminVersions/AdminOrders 既有惯例
- **`validImageURL` 命名**：同时校验封面与功能配图，名称语义足够诚实
- **详情页主按钮 50px ≠ 标准 44px**：有意设计（免费下载改版验收项），以文档记录变体而非回退
- **PG apps 列名清单双写**：见需求 9 说明
- **repo-quality-pass 的浏览器自动化链路验证**：历史项，当时以等价 API 调用完成并已在
  该 spec 披露；app-showcase 手动链路其后已由人工浏览器全量验证关闭

## 验收

- [x] `go build ./...` / `go vet ./...` / `go test ./... -count=1` 全绿
      （含新增 SMTP QUIT 断开测试、chunked 超大包 413 测试）
- [x] `npm run build` 通过（ProductCover 抽取后产物正常）
- [x] 上传正常路径测试（`/uploads/apps/` 前缀 + 磁盘落盘）与超限/未认证/嗅探失败
      拒绝路径全部保持原行为
- [x] 文档六处同步完成（本 spec + frontend-design + activation-email-auth +
      smtp-mail + free-download-landing + project-status）
- [ ] PG 集成测试（`SC_TEST_DATABASE_URL`）本轮跳过：本机 Docker daemon 未运行；
      `insertAppFeatures` 为等价搬运（SQL 文本未变），待下次 Docker 可用时随全量集成测试回归

## 实施记录（2026-08-22）

- 修复顺序：Go 后端（smtp / admin_media + 各自测试）→ 前端（ProductCover 抽取 +
  详情页两处边界 + admin.js / AdminApps 去重）→ 常量与 PG helper 收敛 → 文档。
- `handleResponse` 以 `redirectOn401` 参数保留 `request()` 原有
  「仅带鉴权的请求才 401 重定向」语义，登录失败 401 仍走错误对象抛出。
- `ProductCover` 失败态为组件内部 ref；跨产品路由切换依赖父级 `:key` 重挂载重置，
  卡片场景天然每卡一实例无需处理。
