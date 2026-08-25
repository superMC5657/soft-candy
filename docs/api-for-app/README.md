# 应用接入文档（api-for-app）

> 本目录面向**需要上架到软糖铺的桌面应用**（框架不限，如 Tauri / wails）的接入方：
> 只描述客户端需要调用的接口与行为约定，服务端实现细节（数据库、密钥管理、支付）
> 不在本文档范围。
> 商店前台与后端的完整 API 契约见 `docs/api.md`。

> ✅ **首个真实接入方**：看图王 image-viewer（Tauri 2 + Rust，仓库 `Z:\rust_workplace\image-viewer`）
> 已按本文档完成激活 + 埋点接入并实测通过，是文档契约的活样例（接入记录见
> `docs/project-status.md` 2.16）。接入时以其实现为参考，可大幅缩短开发量。

## 接入总览

一个应用接入软糖铺需要用到四组能力，前三个由客户端调用，第四个在管理后台完成：

| 能力 | 客户端调用 | 文档 |
|---|---|---|
| 授权激活（激活 / 续验 / 注销） | `POST /api/v1/apps/{slug}/activate` / `verify` / `deactivate` | [client-license.md](client-license.md) |
| 检查更新 | `GET /api/v1/apps/{slug}/latest` | [client-update.md](client-update.md) |
| 埋点上报 | `POST /api/v1/apps/{slug}/analytics` | [client-analytics.md](client-analytics.md) |
| 产品 / 密钥 / 版本配置 | —（管理后台操作，应用方不需要调） | `docs/api.md` 第 7 节 |

## 通用约定

- **Base URL**：生产环境域名确定后替换；本地联调为 `http://localhost:8080`
- **路径前缀**：`/api/v1`；`{slug}` 为应用在软糖铺的产品标识（小写字母数字连字符）
- **请求/响应**：均为 JSON，UTF-8
- **错误响应**统一结构：

```json
{ "error": "ERROR_CODE", "message": "给用户看的中文说明" }
```

## 上架前准备（与应用方对齐）

1. **产品信息**：slug、名称、定价、激活次数上限、默认授权等级，由商店管理后台配置；
   `slug` 一经创建不可改，客户端接口路径都以它为准。
2. **授权等级密钥**：管理后台为每个等级生成 Ed25519 密钥对；**应用方拿到对应等级的公钥
   PEM，编译进客户端**，用于离线验签（见 client-license.md 第 3 节）。私钥只在服务端。
3. **版本发布**：管理后台按 `平台 × 通道` 发布版本（版本号约定纯数字分段，如 `1.2.10`）；
   客户端启动时调用检查更新接口提示用户手动下载，不做静默更新。
4. **埋点协议**：每个应用自定义负载结构，但需与服务端约定的解析组件对应
   （见 client-analytics.md）；未注册解析组件的应用走默认日志组件。

## 接入流程建议

```
上架配置（商店侧）           客户端开发（应用侧）
─────────────────           ─────────────────
创建产品（slug/定价）   ──▶  按 slug 拼接接口路径
生成等级密钥对          ──▶  公钥 PEM 编译进客户端
发布首个版本            ──▶  启动时调用 /latest 检查更新
（可选）注册埋点组件     ──▶  按 client-analytics.md 上报会话埋点
                       ──▶  实现激活窗口：/activate + /verify + /deactivate
```
