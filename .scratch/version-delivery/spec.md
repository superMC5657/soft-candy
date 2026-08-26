# 版本下载源策略 ✅

> 状态：已实现
> 更新日期：2026-08-25

## 需求

版本发布需要维护两套下载源策略：

- `github`：GitHub Release 外链
- `oss_cdn`：OSS + CDN 下载地址

管理后台选择下载源，公开更新检查接口统一返回 `downloadUrl`，客户端不需要感知策略差异。

## 已完成

- `app_versions.source_type` 支持 `github` / `oss_cdn`，旧数据默认 `oss_cdn`
- 管理后台版本发布表单支持下载源选择
- 公开 `GET /api/v1/apps/{slug}/latest` 返回 `sourceType` + `downloadUrl`
- e2e 与单元测试覆盖两种下载源
- **上传安装包保留原始文件名（2026-08-25）**：上传接口不再用随机名（去除 hash/重命名逻辑），
  直接以用户上传的原始文件名落盘（本地 `uploads/binaries/` 与 OSS `binaries/` 保持一致），
  仅剥离路径成分防止目录穿越；删除 `storage.RandomName` 死代码
- **GitHub Release 下载源隐藏上传安装包（2026-08-25）**：下载源选择「GitHub Release」时，
  管理后台发布表单不再显示「上传安装包」上传控件（上传只属于 `oss_cdn` 场景），避免误传安装包到
  错误存储
- **删除已发布版本（2026-08-25）**：管理后台「已发布版本」列表新增删除操作
  - 后端 `DELETE /api/v1/admin/apps/{slug}/versions/{platform}/{channel}/{version}`，按
    app+platform+channel+version 唯一键删除，不存在返回 `404 VERSION_NOT_FOUND`
  - Store 接口新增 `DeleteVersion`（Postgres + Memory 双实现）
  - 前端版本页表格新增操作列删除按钮，删除前 confirm 确认、删除后刷新列表
  - 测试 `TestAdminDeleteVersion` 覆盖：删除成功、列表更新、`latest` 公开接口自动回退到次新版本、重复删除 404
  - 客户端接入无需改动：已删除版本不再出现在 `latest` 检查结果中

## 未完成

- OSS 直传上传。当前 `oss_cdn` 策略是填写 OSS/CDN 下载地址，上传安装包到 OSS 仍待后续实现。
