# 版本下载源策略 ✅

> 状态：已实现
> 更新日期：2026-08-15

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

## 未完成

- OSS 直传上传。当前 `oss_cdn` 策略是填写 OSS/CDN 下载地址，上传安装包到 OSS 仍待后续实现。
