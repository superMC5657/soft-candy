# 客户端检查更新接口文档

> 面向各桌面应用（框架不限，如 Tauri / wails）的接入文档。通用约定（Base URL / 错误结构）见本目录 [README.md](README.md)。
> 分发协议（启动检查、弹窗提示、手动下载、不做静默更新）依据共识第 4 节。

## 1. 检查更新

### 请求

```
GET {base}/api/v1/apps/{slug}/latest?platform=windows&channel=stable
```

| 参数 | 默认值 | 说明 |
|---|---|---|
| `platform` | `windows` | 平台标识，如 `windows` |
| `channel` | `stable` | 发布通道，如 `stable` / `beta` |

版本取该 slug + 平台 + 通道下**号最大者**（约定纯数字分段版本号，如 `1.2.10 > 1.9.0`）。

### 成功 `200`

```json
{
  "appSlug": "sujiya",
  "version": "1.2.10",
  "platform": "windows",
  "channel": "stable",
  "sourceType": "oss_cdn",
  "downloadUrl": "https://cdn.example.com/sujiya/1.2.10/setup.exe",
  "notes": "修复若干问题",
  "forceUpdate": false,
  "publishedAt": "2026-08-11T12:00:00+08:00"
}
```

| 字段 | 说明 |
|---|---|
| `version` | 最新已发布版本号 |
| `sourceType` | 下载源策略：`github` 或 `oss_cdn`，**客户端不需要理解**，只消费 `downloadUrl` |
| `downloadUrl` | 安装包下载地址，跳转系统浏览器下载 |
| `notes` | 版本说明，更新弹窗可直接展示 |
| `forceUpdate` | 强制更新标记；为 `true` 时建议阻断使用直至升级 |

### 错误

| HTTP | `error` | 含义 |
|---|---|---|
| 404 | `VERSION_NOT_FOUND` | 该平台 + 通道下暂无已发布版本 |

### 客户端行为约定

- **启动时检查**：应用启动时带当前平台与通道查询一次；与本地版本比较（数字分段比较，
  勿用字符串比较）后决定是否提示。
- **提示而非静默**：有新版本时弹窗展示 `version` + `notes`，用户确认后用系统浏览器打开
  `downloadUrl` 手动下载安装；**不做自动/静默更新**。
- **失败静默**：接口失败（网络异常 / `VERSION_NOT_FOUND`）不应阻断应用启动，静默跳过即可。
