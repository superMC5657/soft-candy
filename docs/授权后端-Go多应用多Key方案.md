# 授权后端：Go + Gin 多应用多 Key 方案

> 版本：v0.1（方案设计）
> 状态：已确认，未实施（2026-08-14）
> 本方案已确认为客户端激活系统的实现基线。
> 日期：2026-08-12
> 相关代码：`backend-mock/server.mjs`、`backend-mock/gen-codes.mjs`、`backend-mock/gen-keys.mjs`、
> `src-tauri/src/license.rs`、`src-tauri/src/analytics.rs`、`src-tauri/tauri.conf.json`

## 1. 背景与目标

当前授权后端是 Node 单文件参考实现（`backend-mock/server.mjs`），单应用、单密钥、
JSON 文件存储。目标是将生产授权服务迁移到 **Go + Gin**，并扩展为：

- **多应用**：一套服务端同时服务多个桌面应用（image-viewer、以及后续其他应用）；
- **多 Key**：每个应用一把独立的 Ed25519 密钥对；
- **向前兼容**：已发布的 image-viewer 客户端零改动可用，已激活的许可证继续有效。

## 2. 总体架构

```
┌─ image-viewer 客户端 (公钥 A 烧入) ─┐
├─ 应用 B 客户端   (公钥 B 烧入) ─────┤
├─ 应用 C 客户端   (公钥 C 烧入) ─────┘
              │  POST /api/activate {code, device_id}
              ▼
        Go + Gin 授权中心
   ├─ 密钥注册表  app_id → Ed25519 keypair
   ├─ SQLite/PG   apps / codes / devices 表
   ├─ 签发: code → app_id → 该 app 私钥 → 签名
   └─ 验签: 用各 app 公钥试验签 → 定位 app → 查绑定
```

**一句话**：一套服务端，N 个应用，每应用一把密钥。安全边界在「每应用独立密钥」，
客户端只认自己那把公钥。

## 3. 为什么多应用必须多 Key

客户端 `plugins.store.licensePublicKeyB64` **已经是按产品烧的**，天然支持多 key；
缺的只是服务端密钥管理。而共享一把 key 在多应用场景下必然出问题：

| 场景 | 共享一把 key | 每应用一把 key |
|---|---|---|
| 同机 A 的许可证解锁 B | ❌ 必然发生（device_id 相同 + payload 无产品字段） | ✅ 不可能（B 客户端只认 B 公钥） |
| 一个私钥泄露 | ❌ 全部应用陪葬 | ✅ 只废一个应用，可单独轮换 |
| 灰度操作（让某产品旧 build 失效） | ❌ 做不到 | ✅ 单独换 key + 发新版即可 |
| 运维成本 | 低 | 略高（gen-keys 每应用跑一次） |

**结论：多 key 是本方案唯一正确的根基，不做多 key 就不该上多应用。**

## 4. 数据模型

```sql
-- 应用（每行对应一个客户端产品）
CREATE TABLE apps (
  id          TEXT PRIMARY KEY,          -- "image-viewer"、"app-b"…
  name        TEXT NOT NULL,
  max_devices INT  NOT NULL DEFAULT 3,   -- 每码默认设备上限
  created_at  INT  NOT NULL
);

-- 激活码（归属具体应用 → 决定用哪把私钥签发）
CREATE TABLE codes (
  code         TEXT PRIMARY KEY,          -- IV-XXXX-XXXX-XXXX
  app_id       TEXT NOT NULL REFERENCES apps(id),
  note         TEXT NOT NULL DEFAULT '',
  status       TEXT NOT NULL DEFAULT 'active',  -- active/revoked/exhausted
  max_devices  INT  NOT NULL DEFAULT 3,
  created_at   INT  NOT NULL
);

-- 设备绑定（FIFO 踢出 = 删掉该 code 下最早一行；要 LRU 就加 last_seen_at）
CREATE TABLE devices (
  code          TEXT NOT NULL REFERENCES codes(code),
  device_id     TEXT NOT NULL,
  activated_at  INT  NOT NULL,
  last_seen_at  INT,                       -- 可选：LRU 策略用
  PRIMARY KEY (code, device_id)
);
```

对比 `data.json`：`devices` 从 code 上的数组拆成独立表，**code 加 `app_id`**——
这是"多应用"在数据层的唯一关键改动。`code` 本身**不加产品前缀**，
保持 `IV-XXXX-XXXX-XXXX` 格式不变。

> 若做 LRU 踢出（而不是 FIFO）：`/api/verify` 时更新 `last_seen_at`，
> 满员时按 `last_seen_at` 升序踢最久未用的设备。

## 5. 密钥注册表

```jsonc
// config.json（私钥路径不入库；IV_ADMIN_KEY 走环境变量）
{
  "db": { "dsn": "licenses.db" },
  "apps": {
    "image-viewer": {
      "private_key_pem": "./keys/image-viewer/private.pem",
      "public_key_pem":  "./keys/image-viewer/public.pem",
      "max_devices": 3
    },
    "app-b": {
      "private_key_pem": "./keys/app-b/private.pem",
      "public_key_pem":  "./keys/app-b/public.pem",
      "max_devices": 3
    }
  }
}
```

启动时一次性加载到内存：

```go
type App struct {
    ID         string
    MaxDevices int
    private    ed25519.PrivateKey
    public     ed25519.PublicKey
}

// 加载：读 PEM → x509.ParsePKCS8PrivateKey / ParsePKIXPublicKey → ed25519 断言
// ⚠️ 配置不变量：任意两个 app 不得使用同一把私钥（共享 key 会破坏方案根基）
```

## 6. API 契约（现有客户端零改动）

| 接口 | 变化 |
|---|---|
| `POST /api/activate {code, device_id}` | **不变** |
| `POST /api/verify {device_id, license}` | **请求不变**，服务端内部逻辑升级（见 §7.2） |
| `POST /api/analytics` | **不变**（客户端建议加 product 字段，见 §10） |
| `GET /api/health` | 不变，可加 `apps` 数量 |
| `POST /api/admin/gen {apiKey, app_id, count, note}` | **加 `app_id`**（必填） |
| `POST /api/admin/revoke {apiKey, code}` | 不变 |

兼容性论证：`/api/activate` 与 `/api/verify` 的请求/响应结构一个字节不改，
已发布的 image-viewer 客户端原样可用。

## 7. 核心流程

### 7.1 签发（activate）

```
1. 按 code 查 codes 表 → 得到 app_id（查不到/revoked → 错误）
2. devices 表执行绑定逻辑（幂等、FIFO 踢出，与 mock 一致，但按 code 作用域）
3. 用该 app_id 的私钥签名 → 返回 license
```

payload 拼接与现有客户端完全一致（`license.rs:267`）：

```go
func licensePayload(l License) string {
    return fmt.Sprintf("iv:%s:%s:%d:%d",
        l.DeviceID, strings.Join(l.Features, ","), l.IssuedAt, l.ExpiresAt)
}
sig := ed25519.Sign(app.private, []byte(payload))
```

### 7.2 验签（verify）——多应用的关键升级

mock 的 verify **不验签**，只查绑定。多应用后同一个 `device_id`（机器指纹）会出现在
多个应用里，光靠绑定查会串。解决方案：**服务端用各应用公钥试验签，先定位 app，
再在 app 作用域内查绑定**。

```go
func verify(deviceID string, lic License) (valid bool, reason string) {
    payload := licensePayload(lic)
    // 1. 逐应用试验签 → 定位 license 属于哪个 app
    //    （Ed25519 验签 ~50µs，应用数量小，开销可忽略）
    var appID string
    for id, app := range apps {
        if ed25519.Verify(app.public, []byte(payload), lic.Sig) {
            appID = id
            break
        }
    }
    if appID == "" {
        return false, "签名无效"
    }
    // 2. 在该 app 的 codes 里查 device 绑定 + 状态
    //    SELECT c.code FROM codes c JOIN devices d ON d.code = c.code
    //    WHERE d.device_id = ? AND c.app_id = ? AND c.status = 'active'
    ...
}
```

这同时补上了 mock 的一个安全短板：**服务端不再盲目信任客户端**。
（现状是客户端自己验签、服务端只查绑定，等于服务端把信任完全交给客户端。）

## 8. 项目结构

```
backend-go/
├── go.mod                       # module 如 licenseserver
├── cmd/
│   ├── server/main.go           # 入口：加载配置 → 初始化 DB → 注册 Gin 路由
│   ├── gen-keys/main.go         # 每应用密钥对生成 CLI：gen-keys --app image-viewer
│   └── gen-codes/main.go        # 激活码生成 CLI：gen-codes --app image-viewer --count 5
├── internal/
│   ├── config/config.go         # config.json + 环境变量
│   ├── store/store.go           # 存储接口 + SQLite 实现（database/sql + modernc.org/sqlite）
│   ├── keys/keys.go             # 密钥加载 / 注册表
│   ├── license/license.go       # payload / 签发 / 验签（纯函数，可单测）
│   └── handler/
│       ├── activate.go
│       ├── verify.go
│       ├── admin.go
│       └── middleware.go        # 限流、请求日志
└── config.example.json
```

技术选型建议：

- **DB**：`modernc.org/sqlite`（纯 Go、无 CGO，Windows 上不用装 MSVC 工具链）；
  `store` 写成接口，将来换 PostgreSQL 只改一个实现。
- **路由**：Gin，保持 `plugins.store` 里的 path 不变。
- **验签**：`crypto/ed25519` 标准库即可（Node 的 `crypto.sign(null, …)` 与 Go 的
  `ed25519.Sign` 都是 RFC 8032 原生 Ed25519，**字节兼容**）。

## 9. 与现有密钥 / 已发许可证的兼容性（重点）

现有 `backend-mock/keys/ed25519-*.pem` 是 **PKCS#8 私钥 + SPKI 公钥**，
Go 的 `x509.ParsePKCS8PrivateKey` / `ParsePKIXPublicKey` 直接能读，
**同一份 PEM 文件 Node 和 Go 通用**。

迁移到 Go 服务时满足两个不变式，**已激活的旧许可证全部继续有效**：

1. payload 拼接规则不变（`iv:{device_id}:{features}:{issued_at}:{expires_at}`）
2. 用**同一把私钥**（把现有 `ed25519-private.pem` 挪到 `keys/image-viewer/private.pem`）

即：**上线 Go 服务器不强制换 key、不强制客户端发新版、不强制用户重激活**。
换 key 只留给"私钥泄露"这一个理由（同 `backend-mock/README.md` 密钥生命周期章节）。

## 10. 需要改动的客户端：analytics 补 product

`analytics.rs::build_payload` 的上报负载**没有 product 字段**，服务端无法区分统计
属于哪个应用。这是唯一一个"多应用后不兼容"的点。

建议在负载中加一行（`StoreConfig` 里已有 `product` 字段，`license.rs:84`）：

```rust
// analytics.rs build_payload 增加：
"product": store.product,
```

这是**新增字段、非破坏性**——旧客户端照常上报，服务端把空 product 归为未知；
新客户端上报后即可按应用聚合。**activate/verify 协议不用动。**

## 11. 安全强化（mock → 生产差距）

| 项 | mock | Go 生产建议 |
|---|---|---|
| 服务端验签 | ❌ 不验，只查绑定 | ✅ §7.2 已覆盖 |
| 管理密钥 | 默认 `dev-admin-key` | 环境变量注入，无默认值；可选支持多管理员 |
| 激活接口限流 | ❌ | ✅ `golang.org/x/time/rate` 按 IP/device 限流，防激活码爆破 |
| 传输 | HTTP | ✅ 前置 HTTPS/TLS（激活码走网络） |
| 输入校验 | ❌ | ✅ code 格式 `IV-[0-9A-Z]{4}-{4}-{4}`、device_id 长度上限 |
| 审计 | ❌ | ✅ 管理操作（gen/revoke）写 audit 表 |
| 并发 | JSON 文件无锁 | ✅ 数据库事务 |

## 12. 迁移路线

```
Phase 1  代码库加 backend-go/，纯函数（license payload/验签）+ 单测，不接网络
Phase 2  SQLite store + Gin 路由，单应用（image-viewer）跑通，密钥复用现有 PEM
Phase 3  写导入脚本：把 backend-mock/data.json 的 codes/devices 导入 SQLite（app_id=image-viewer）
Phase 4  多应用：加 config.apps 注册表、gen-keys --app、gen-codes --app、verify 试验签定位
Phase 5  上线：改 image-viewer 客户端 tauri.conf.json 的 apiBase 指向 Go 服务 → 发新版
Phase 6  其他应用接入：各自生成密钥对、烧各自公钥、指向同一服务
```

Phase 2 结束时 image-viewer 就已经在 Go 上了，Phase 4 起才真正多应用。

## 13. 待拍板的决策点

1. **payload 加不加 app 字段？**
   推荐：**不加**。每应用独立密钥已立住安全边界，加字段要改协议、打破现有客户端
   兼容、已发许可证失效。app 身份放在 DB（`codes.app_id`）和验证时试验签定位，
   不放进签名负载。（若未来做"一个客户端接受多个应用的许可证"的套件模式，再回来加。）
2. **SQLite 单机 还是 一开始就 PostgreSQL？**
   单机跑建议 SQLite（零运维）；多实例/高并发再上 PG。
3. **管理界面**：CLI（`gen-codes --app`）够用，还是需要一个 Web 管理页
   （发码/查码/吊销/看板）？

## 14. 相关文档

- `backend-mock/README.md`：现有授权协议、密钥生命周期、API 说明
- `docs/埋点协议-analytics.md`：会话统计埋点协议
- `src-tauri/src/license.rs`：客户端验签、激活、在线验证实现
