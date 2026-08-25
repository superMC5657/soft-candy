# 客户端埋点上报接口文档

> 面向各桌面应用（框架不限，如 Tauri / wails）的接入文档。通用约定（Base URL / 错误结构）见本目录 [README.md](README.md)。
> 服务端解析组件、落库、看板、鉴权与限流设计见 `docs/tracking-design.md`。
> ✅ 首个接入方 image-viewer（看图王）已按本文档真实上报（正常退出时上报会话统计），见 `docs/project-status.md` 2.16。

## 1. 上报埋点

按各应用自己的协议上报，路由只负责把请求按 `appSlug` 分发给服务端注册的解析组件。

### 请求

```
POST {base}/api/v1/apps/{slug}/analytics
Content-Type: application/json
Authorization: Bearer <analyticsToken>   # 产品配置了 token 后必填（见下文「鉴权」）
```

请求体为任意 JSON 对象（非数组），单次不超过 **1MB**。当前已接入并真实上报的 image-viewer
会话统计负载（客户端版本 0.5.0）：

```json
{
  "deviceId": "b8bb5843-a257-4519-8860-2e4dfe0801fe",
  "licenseStatus": "pro",
  "version": "0.5.0",
  "os": "Windows 11 Pro (build 26100)",
  "arch": "x86_64",
  "sessionStart": 1750000000,
  "sessionEnd": 1750003600,
  "imagesViewed": 128,
  "uniqueImages": 42,
  "formats": { "jpg": 90, "png": 30, "gif": 5, "cr2": 3 },
  "foldersViewed": 2,
  "cacheLevel": 2
}
```

### 鉴权

产品在管理后台「产品上架 → 埋点 Token」生成 32 字节随机 token（旧 token 立即失效）：

- **配置了 token** 的产品：上报必须携带 `Authorization: Bearer <token>`，缺失或错误返回 `401 UNAUTHORIZED`；
- **未配置 token** 的产品：不校验（兼容已接入的客户端），可随时开启。

> image-viewer 客户端：把 token 写入 `tauri.conf.json → plugins.store.analyticsToken`，
> 上报请求头携带 `Authorization: Bearer <token>`。

### 成功 `200`

```json
{ "ok": true }
```

### 错误

| HTTP | `error` | 含义 |
|---|---|---|
| 404 | `APP_NOT_FOUND` | slug 不存在或已下架 |
| 401 | `UNAUTHORIZED` | 产品已配置 token 但缺失/不正确 |
| 429 | `RATE_LIMITED` | 单产品单 IP 每分钟超过 60 次上报 |
| 400 | `INVALID_ANALYTICS` | 请求体不是 JSON 对象或读取失败 |
| 413 | `PAYLOAD_TOO_LARGE` | 单次埋点超过 1MB |
| 502 | `ANALYTICS_PROCESSING_FAILED` | 已注册的解析组件处理失败 |

### 客户端行为约定

- 埋点失败**不影响应用功能**：建议静默吞掉错误或仅记本地日志，不弹窗、不重试风暴。
- 新应用接入自定义负载前，先与服务端约定解析组件（服务端实现 `internal/analytics.Component`
  并在 `main.go` 注册）；未注册的应用走默认日志组件，负载原样打印不解析。
- 建议在会话结束时一次性上报，避免高频小请求（服务端限流 60/min/产品/IP）。
