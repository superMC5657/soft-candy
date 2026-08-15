# 01 版本下载源策略

Type: task
Status: resolved
Blocked by:

## 需求

实现版本发布支持两套下载源：GitHub Release 链接与 OSS+CDN 下载地址。

## 答案

已为 `app_versions` 增加 `source_type` 字段，值为 `github` 或 `oss_cdn`，旧记录默认 `oss_cdn`。
管理后台版本发布表单可选择下载源并填写对应链接；公开检查更新接口同时返回 `sourceType` 和 `downloadUrl`，
客户端继续使用 `downloadUrl` 下载，无契约破坏。

当前 `oss_cdn` 策略为 OSS/CDN 外链。真正从管理后台直传安装包到 OSS 的能力尚未实现，见 `spec.md` 未完成项。
