# 项目进度文档：软糖铺（soft-candy）

> 更新日期：2026-09-02
> 需求依据：`docs/consensus.md`（2026-08-10 共识，唯一权威来源）
> 本文档汇总已完成工作与规划中工作，是项目当前状态的单一入口。

## 文档索引

全仓文档导航统一见根 [README.md](../README.md) 的「文档索引」一节，此处不再重复维护。

## 1. 总体进度概览

对照共识第 6 节 MVP 范围：

| MVP 项 | 状态 | 说明 |
|---|---|---|
| 产品展示页（免费下载优先）、购买流程 | ✅ 已完成 | 前台五页 + 真实支付闭环（mock 渠道）；2026-08-17 详情页改为免费下载优先（见 2.11） |
| 虎皮椒支付 + 自动发 CDK | ✅ 代码完成 | 下单/验签/结算/发卡全链路；虎皮椒实现待真实商户号实测 |
| 管理后台（上架、发卡、订单、退款、版本发布、设备解绑） | ✅ 已完成 | 含 Ed25519 多级密钥与设备绑定管理；2026-08-25 补充产品/订单删除（见 2.17） |
| 版本分发 + 更新检查 API | ✅ 已完成 | 版本 API + 后台发布表单就绪，支持 GitHub / OSS+CDN 下载源、删除已发布版本；安装包上传支持 local / OSS 签名，真实 OSS 联调待凭据；首个产品 z-viewer 的自动更新走其自有 GitHub Releases 通道，v0.5.2 版本条目已录入、前台下载入口生效（见 2.32） |
| 邮件送达 CDK | ✅ 已完成 | SMTP 实现含超时加固与 RFC 2047 中文主题；默认 console 回退；真实授权码已实测（2026-08-25 前，QQ 邮箱成功送达收件箱，`go run ./scripts/mailtest <收件邮箱>`） |
| 联系邮箱 + FAQ | ✅ 已完成 | FAQ 9 条目；联系邮箱为占位符，可用构建期 `VITE_SUPPORT_EMAIL` 覆盖（见 4.2） |
| 客户端激活系统（共识第 3 节） | ✅ 已完成 | 每应用独立 Ed25519 keypair、多等级、激活/续验 API、设备绑定与可用次数；激活/续验已升级为「激活码 + 购买邮箱」双凭证鉴权；首个真实客户端 demo（看图王 z-viewer）已接入实测（见 2.16） |
| 应用埋点接收接口（预留） | ✅ 基础版 + 落库/看板 + 鉴权限流 + 留存分析 + 全应用统一组件完成 | `POST /api/v1/apps/:slug/analytics`；2026-08-31 起任意 slug 都由统一 Session 组件解析公共字段落库，slug 改名免疫（见 2.42）；首个接入方看图王（产品标识 z-viewer）已真实上报；canonical event 已落库 `tracking_events`，管理端数据看板（见 2.18）与按日留存分析（见 2.30）；per-app token 鉴权与频率限制（见 2.19）；第二个接入方 z-ffmpeg（见 2.34） |
| 生产部署（备案域名、systemd、Nginx、HTTPS） | ❌ 未开始 | 仅本地开发环境 |

## 2. 已完成工作

### 2.1 设计阶段

- 前端设计文档与 3 张 UI 草图（`docs/design/`），经确认后定稿
- 设计决策：商店名「软糖铺」、首页即产品列表、纯文字 Hero、Apple 蓝 `#0071E3`、系统字体栈、胶囊按钮、24px 大圆角、白/`#F5F5F7` 交替分区

### 2.2 商店前台（`web/`，Vue3 + Vite + Vue Router，纯 CSS 变量无 UI 框架）

| 路由 | 页面 | 要点 |
|---|---|---|
| `/` | 首页 | Hero 宣言（免费下载导向）+ 双列产品卡片（无价格） |
| `/p/:slug` | 产品详情 | 封面/示意窗口、功能分区、免费下载主按钮、版本信号、底部完整授权文字链（无价格） |
| `/buy/:slug` | 下单页 | 邮箱校验 + 售后须知勾选 + 发起支付 |
| `/order/:orderNo` | 订单结果页 | 五态（pending 轮询 2s×90 / paid 展示 CDK / expired / refunded / not-found） |
| `/faq` | 常见问题 | 手风琴 9 条目 + 联系卡片 |
| `/mock-pay/:orderNo` | 模拟收银台 | 仅 mock 阶段，接真实支付后删除 |

### 2.3 订单与支付后端（Go + Gin，`internal/`）

- API 契约定稿于 `docs/api.md`，前端 mock 先行、后端就绪后零改动切换
- 订单状态机：`pending → paid / expired / refunded`（惰性过期 30 分钟）
- 统一结算流程（幂等）：置 paid → 生成 CDK → 邮件送达
- CDK：4×4 格式，字符集避开易混字符（0/O、1/I/L），可用次数由应用配置（默认 3）
- 支付抽象层 `pay.Provider`：`mock`（站内模拟收银台）/ `hupijiao`（MD5 验签，type=3 支付宝）
- 邮件抽象层 `mail.Sender`：`console` / `smtp`
- 风控：同邮箱 10 分钟 ≤5 单 + IP 滑动窗口限流
- 订单号 ≥18 位即访问凭证（无账号体系）

### 2.4 管理后台（共识第 6 节）

**认证**：单管理员 + 密码 + 可选 TOTP（RFC 6238，`ADMIN_TOTP_ENABLED=false` 可关闭）换 2 小时 HS256 JWT，
`internal/auth` 纯标准库实现，含 RFC 标准向量单元测试；未配置凭据时启动日志一次性生成打印。

**后端端点**（`/api/v1/admin`，契约见 `docs/api.md` 第 7 节）：

- 产品：列表（含下架）、新增、整体更新 + 上下架切换
- 订单：状态/邮箱筛选分页列表
- 补发卡密：作废旧码 → 生成新码 → 邮件补发（防掉单）
- 一键退款：渠道退款 → 作废 CDK 并解绑全部设备 → 置 refunded → 邮件通知；渠道失败不变更状态可重试
- 版本：发布（版本号/平台/通道/下载地址/说明/强制更新标记）+ 历史列表

**前端 `/admin`**（独立布局，复用全站设计令牌）：登录页 + 侧边栏导航 + 订单 / 产品上架 / 激活授权 / 版本发布四页；令牌存 localStorage，401 自动踢回登录页。
- 修复产品上架页列表与页头文字间距，列表起始高度与激活授权、版本发布页对齐（`.scratch/admin-list-alignment/`）
- 修复产品上架页编辑面板与页头文字间距，编辑面板与列表模式起始高度对齐（`.scratch/admin-edit-panel-spacing/`）
- 激活授权页产品选择器从右侧往左缩进 10%，不再贴紧页面最右侧（`.scratch/admin-license-product-picker-prominence/`）
- 修复登录页 TOTP 输入框闪烁：`totpEnabled` 初始值改为 `false` 并加 `configReady` 门控，
  配置加载完成前不再按「默认启用」渲染动态码框（关闭 TOTP 后打开登录页不再先闪出动态码输入框）
- 修复产品上架页「新增产品」表单默认展示：模板中 `<form v-else>` 因与 `v-if="tokenDialog"` 弹窗
  紧邻而错配，导致进入页面时列表与新增表单同时显示；改为显式 `v-if="editing"` 与列表互斥，
  默认只显示列表，点击「新增产品」/「编辑」才进入表单（2026-08-25）
- 激活授权页「设备绑定」未查询状态显示该产品最近激活前 100 条并分页（每页条数 10/20/50/100 可设，默认 20），
  后端新增 `GET /api/v1/admin/apps/:slug/recent-activations?limit=100`（2026-08-26，`.scratch/admin-recent-activations/`）

### 2.5 版本分发

- `app_versions` 表 + 管理端发布端点 + 公开端点 `GET /api/v1/apps/{slug}/latest?platform=&channel=`
- 版本比较按数字分段（约定纯数字版本号，字典序会误判的场景如 1.10.0 > 1.9.0，Postgres 集成测试已覆盖）
- 桌面客户端接入协议见共识第 4 节（启动检查、弹窗提示、手动下载、不做静默更新）
- 下载源策略：版本发布支持 `github` / `oss_cdn` 两种 `sourceType`，API 统一返回 `downloadUrl`，客户端无感切换（`.scratch/version-delivery/`）
- 删除已发布版本：管理后台版本列表支持删除条目，`latest` 接口自动回退到次新版本（2026-08-25，`.scratch/version-delivery/`）
- 客户端检查更新接入文档：`docs/api-for-app/client-update.md`
- 修复管理后台发布新版本表单：版本号/平台/通道三列在窄卡片下不再溢出背景面板，窄屏自动切换为单列（`.scratch/admin-version-form-layout/`）

### 2.6 基础设施与验证

- **单二进制部署**：`web/dist` 与 `sql/schema.sql` 经 `go:embed` 打包，启动自动迁移建表 + 首启种子数据
- **Docker 开发数据库**：`docker-compose.yml` 拉起 PostgreSQL 16（数据卷持久化 + 健康检查）
- **双存储实现**：`STORE_DRIVER=memory`（联调）/ `postgres`（生产），接口一致
- **测试**：`internal/auth` 单测（TOTP 向量 + JWT 往返）；`internal/analytics` + `internal/api` 埋点测试；`internal/store` Postgres 集成测试（环境变量门控，见下）；`scripts/e2e-admin.ps1` 管理端全链路验证（8 步全绿，已在 PG 上跑通）；`scripts/totcp` TOTP 动态码打印工具
- **Postgres 集成测试**：`internal/store/postgres_test.go` 覆盖 NULL 拉黑字段扫描（397be1f 回归场景）、
  订单状态机、设备绑定上限与解绑、拉黑同事务解绑、版本数字分段排序、features 整体替换与图片 URL 往返、
  LicenseLevel CRUD。默认跳过，设置环境变量后运行（专用测试库 `softcandy_test`，每次重建，不碰开发库）：

  ```bash
  docker compose --env-file .env.dev up -d
  SC_TEST_DATABASE_URL=postgres://softcandy:softcandy_dev_password@localhost:5432/postgres?sslmode=disable \
    go test ./internal/store/ -count=1
  ```

### 2.7 应用埋点接收接口（基础版）

- `POST /api/v1/apps/:slug/analytics`：统一接收应用埋点，按 appSlug 分发到 `internal/analytics` 注册表
- 组件接口 `analytics.Component`：后续新应用只需注册自定义解析组件，无需改路由
- z-viewer 小组件：按现有会话统计负载解析，当前只打印日志，不落库
  （该专用组件后随 2.34 / 2.42 废弃，改统一 Session 组件落库）
- 首个接入方（看图王）已完成客户端实现并真实上报（见 2.16）
- 契约与错误码见 `docs/api-for-app/client-analytics.md`

### 2.8 激活码 + 邮箱双凭证鉴权

- **背景**：原激活鉴权只认激活码本身，泄露/转卖后无法区分持有者是否为购买者；购买邮箱本就存在于 `orders.email`，数据链路现成
- **激活**（`POST /api/v1/apps/:slug/activate`）：请求新增必填 `email`，须与激活码所属订单购买邮箱一致（大小写不敏感），不匹配返回 `403 EMAIL_MISMATCH`；所有激活一律强制（含已绑定设备重复激活）
- **续验**（`POST /api/v1/apps/:slug/verify`）：请求新增必填 `email`，须与 JWT 内 `email` claim 一致；旧版无邮箱令牌一律拒绝，需用购买邮箱重新激活
- **JWT**：`Claims` 新增 `email`（规范化小写），Ed25519 签名防篡改，离线验签可读
- **admin**：`/admin/apps/:slug/activations` 的 cdk 信息带出订单邮箱，便于客服核对
- **退款拉黑**：退款/补发作废时记录拉黑时间与原因（`revoked_at` / `revoke_reason`，`refund`=退款拉黑 / `replace`=补发换码），并**同步解绑该订单全部设备**（Postgres 单事务）；管理后台 activations 展示黑名单信息；被拉黑激活码激活被拒（`422 CDK_UNAVAILABLE`）、续验被拒（`401 CDK_REVOKED`）、注销激活被拒（`422 CDK_UNAVAILABLE`）；黑名单不可解除
- **注销激活**（`POST /api/v1/apps/:slug/deactivate`，双凭证扩展）：客户端提交 `code + deviceId + email`，邮箱匹配后解绑设备并释放可用次数；幂等返回 `200 { "unbound": true }`；解绑后该设备旧令牌在线续验被拒（`401 DEVICE_NOT_ACTIVATED`）
- **续验顺序**：先 Ed25519 验签再比对邮箱 claim，避免凭错误码差异探测伪造令牌内容
- **客户端接口文档**：`docs/api-for-app/client-license.md`（激活 / 验证 / 注销激活的请求、响应、错误码表、离线验签与接入流程，面向各桌面应用）
- **决策**：不支持激活码转赠（用户确认可接受）；存量已激活设备需重新激活一次（客户端升级时引导）
- 需求与过程记录见 `.scratch/activation-email-auth/spec.md`；双轴 code review（Standards/Spec）与修复记录见 `.scratch/activation-email-auth/code-review.md`；测试覆盖见 `internal/api/license_test.go`

### 2.9 ✅ 应用接入文档目录（docs/api-for-app/）

- **定位**：`docs/api-for-app/` 是**给需要上架到软糖铺的应用（桌面客户端，框架不限）准备的接入文档目录**，
  只描述客户端要调用的接口与行为约定；商店前后端之间的完整契约仍在 `docs/api.md`
- 原先散在 `docs/api.md` 4.1–4.5 节的客户端接口细节（检查更新、激活/续验/注销、埋点上报）
  迁出为独立文档，`docs/api.md` 改为一张索引表指向本目录
- 目录内容（均已与代码实现逐一核对）：
  - `README.md`：接入总览 —— 四组能力导航、通用约定（Base URL / 错误结构）、上架前准备
    （slug / 等级公钥 / 版本发布 / 埋点协议）、接入流程建议
  - `client-license.md`：授权激活 / 续验 / 注销（原 `docs/client-license.md` 迁入）
  - `client-update.md`：检查更新 `GET /apps/{slug}/latest`（新增，含参数表、错误码、
    「提示而非静默更新 / 失败不阻断启动」行为约定）
  - `client-analytics.md`：埋点上报 `POST /apps/{slug}/analytics`（新增，含 z-viewer
    负载示例、1MB 限制、错误码、「失败不影响应用功能」约定）
- 同步清理：文档索引中已删除的 `授权后端-Go多应用多Key方案.md` 条目用删除线标识；
  全部指向旧路径 `docs/client-license.md` 的引用改为新路径

### 2.10 ✅ 应用展示升级（可选封面 + 功能点配图）

- **需求**：封面原为 CSS 自动生成示意窗口、功能分区纯文字，展示能力不足；
  需求与验收记录见 `.scratch/app-showcase/spec.md`
- **图片上传**：新增管理端 `POST /api/v1/admin/media`（multipart，嗅探限 PNG/JPEG/WebP/GIF、
  ≤5MB、随机文件名），存本地 `UPLOAD_DIR`（默认 `uploads/`，环境变量可配），
  经 `/uploads` 静态服务（`Cache-Control: immutable` 永久缓存，文件名随机换图即换名）；
  数据库只存 URL，未来迁 OSS 只需改 URL 指向（用户确认本地磁盘方案）
- **数据模型**：`apps.cover_image_url` 与 `app_features.image_url`（幂等 ALTER 迁移），
  公开产品对象新增 `coverImageUrl` / `features[].imageUrl`
- **前台**：详情页首屏与首页卡片有封面时显示 `<img>`（加载失败自动回退示意窗口）；
  功能点有配图时升级为图文两栏交替布局（窄屏图上文下），无配图保持纯文字；
  前端本地回退 mock 数据同步补齐字段
- **管理后台**：产品表单新增封面区块（预览/上传/移除，未上传时提示前台将自动生成），
  功能点行支持配图（缩略图/上传/清除）；选中文件即上传拿 URL，保存只提交 URL
- **校验与测试**：封面/配图地址须为空或 `/uploads/`、`http(s)://` 前缀（`422 INVALID_IMAGE_URL`）；
  上传非图片 `415`、超 5MB `413`、未认证 `401`；`internal/api/admin_media_test.go` 覆盖以上场景
- **已知取舍**：换图/删图后旧文件留盘（孤儿文件不清理），后续随 OSS 迁移解决

### 2.11 ✅ 前台免费下载优先改版（2026-08-17）

- **需求**：商业模式为"免费下载 + 应用内解锁"，但旧详情页把价格、立即购买、购买须知放在最显眼处，
  与"先让用户乐意下载"相悖；需求与验收记录见 `.scratch/free-download-landing/spec.md`
- **详情页重写**：删除价格块/立即购买/购买须知卡；唯一主按钮「免费下载」（首屏 + 页底收尾卡各一个，
  较标准按钮放大一档）；按钮下方「无需注册 · Windows 10/11 · macOS 即将支持」；
  页底灰底收尾卡内保留一行小字购买入口「已是用户？获取完整授权 →」跳 `/buy/:slug`
- **版本信号**：详情页调 `GET /api/v1/apps/:slug/latest?platform=windows`，
  有已发布版本时显示「当前版本 vX.Y.Z · 日期 更新」，404/后端不可达（含前端 mock 模式）整行静默隐藏
- **浏览路径去付费感知**：首页卡片删 `¥ 价格 · 一次买断` 行；首页 Hero 副标题改
  「独立开发，免费下载，专注把一件事做好。」；页脚「激活后不支持退款/暂不提供发票」
  改为指向 FAQ 的「售后政策」链接
- **边界**：下单页勾选明示、订单结果页与 FAQ 的价格/售后条款不动（购买场景照旧明示，不虚假宣传）；
  后端 API、数据模型、管理后台不动
- **验证**：`npm run build` + `go build ./...` 通过；浏览器目检确认全站浏览路径无 ¥/购买字样、
  版本行显示与隐藏两态、移动端单列与全宽按钮正常

### 2.12 ✅ 仓库收尾与质量项（2026-08-22）

- **需求与实施记录**：`.scratch/repo-quality-pass/spec.md`（已 resolved）；本批共完成 5 项 + 3 个计划外发现
- **Postgres 集成测试**：`internal/store/postgres_test.go` 环境变量门控（`SC_TEST_DATABASE_URL`），
  7 用例覆盖 pgx NULL 扫描回归、订单状态机、绑定上限、拉黑解绑、版本排序、features 往返、等级 CRUD
  （运行方式见 2.6）；默认 `go test ./...` 不依赖 Docker
- **死代码清理**：删除零调用的 `GetCDKByOrder`（接口 + memory/postgres 双实现共三处）
- **verify 停用语义文档化**：`docs/api-for-app/client-license.md` §2 写明「等级停用仅阻止新激活，
  已激活设备续验照常续签」，风险备忘同步（有意设计，代码不动）
- **空下载地址防护**：详情页首屏与页底（`ProductDetail.vue`）、首页卡片（`ProductCard.vue`）在
  产品未配置 `downloadUrl` 时隐藏「免费下载」按钮，不渲染空 `href`；后端保持「先建产品后补地址」工作流
- **app-showcase 手动链路验证完成**（全仓库最后一个未勾选验收项）：上传封面/配图 → 前台首页卡片与
  详情页图文展示 → 移除后回退自动生成示意窗口，在 :8080 单二进制形态下浏览器全量验证；
  记录见 `.scratch/app-showcase/spec.md`
- **计划外修复 ①**：vite dev 只代理 `/api`，`/uploads` 命中 SPA fallback 返回 HTML，dev 前端看不到
  管理端上传的图片（app-showcase 验证当初走不通的原因）；`web/vite.config.js` 已补 `/uploads` 代理
- **计划外修复 ②**：修正 §2.5 版本比较错误示例「1.2.10 > 1.9.0」→「1.10.0 > 1.9.0」
  （数字分段语义下前者不成立，代码实现本来就正确，集成测试已覆盖）

### 2.13 ✅ 双轴 code review 修复（2026-08-22）

对 `f265173..4aeb96a`（smtp发信 → 仓库收尾共 7 个提交）跑 Standards / Spec 双轴 review，
修复全部可执行发现；需求与验收记录见 `.scratch/code-review-fixes/spec.md`。

- **SMTP 重复发信风险（Spec 轴最重）**：DATA 被服务端接受后 QUIT 失败不再报错——
  原 `return client.Quit()` 会把已送达邮件表现为发送失败，支付回调重试即重复发信；
  新增「DATA 接受后连接断开」集成测试覆盖
- **上传 413 预检可绕过**：Content-Length 未知（chunked）时 `MaxBytesReader` 在
  multipart 解析中兜底截断，`MaxBytesError` 映射 413；chunked 超大包测试覆盖
- **详情页两处边界**：`publishedAt` 为 Go 零值序列化（`0001-01-01T00:00:00Z`）时
  版本行不再渲染「0001-01-01 更新」；无 `downloadUrl` 时首屏隐藏整个按钮区容器
- **五处去重**：`admin.js` 抽 `handleResponse`（401 踢回 / 错误整形单份）；
  封面收敛为 `ProductCover.vue` 组件（卡片与详情页共用）；AdminApps 上传函数合并；
  上传子目录收敛为 `api.UploadAppSubdir` 常量（目录与 URL 前缀同源）；
  PG `CreateApp`/`UpdateApp` 的 features 写入循环收敛为 `insertAppFeatures`
- **文档**：frontend-design.md §3.4 补主按钮放大变体（50px 系免费下载改版已验收设计）；
  activation-email-auth spec 过期路径修正为 `docs/api-for-app/client-license.md`
- 验证：`go build / vet / test ./...` 全绿（含两个新测试）；`npm run build` 通过；
  PG 集成测试因本机 Docker 未运行跳过（`insertAppFeatures` 为等价搬运，SQL 未变，
  待 Docker 可用时随全量集成测试回归）

### 2.14 ✅ 邮件 SMTP 接入（加固 + 实测工具，2026-08-16 完成 / 08-22 修复收尾）

需求与验收记录见 `.scratch/smtp-mail/spec.md`（SMTP 骨架此前已就绪，本特性补齐实测前的可用性缺口）：

- `internal/mail/smtp.go` 重写：手工 SMTP 会话（DialContext 10s 连接超时 + 整会话 SetDeadline），
  最坏 10 秒报错；STARTTLS 按服务端扩展自动升级（校验证书）；逐阶段错误包裹，
  认证失败明确提示「检查授权码」
- `buildMessage` 纯函数：RFC 5322 报文，Subject 用 `mime.QEncoding`（RFC 2047）编码中文主题；
  `Sender` 接口与全部调用点零改动
- 测试 `internal/mail/smtp_test.go`：buildMessage 单测（头齐全 / RFC 2047 / CRLF / body 完整）
  + 最小假 SMTP 服务器集成测试（EHLO/AUTH/MAIL/RCPT/DATA/QUIT 完整对话与投递内容）
- `scripts/mailtest`：`go run ./scripts/mailtest <收件邮箱>` 一条命令验证 SMTP 授权码与送达率，
  未配置时打印指引；`.env.example` 补 SMTP_PASS 注释（授权码 ≠ 登录密码）
- **QUIT 语义修正（2026-08-22，随 2.13 code review）**：DATA 被服务端接受后 QUIT 失败不再报错，
  避免把已送达邮件表现为发送失败导致支付回调重试重复发信；新增「DATA 接受后直接断开」测试覆盖
- **真实授权码实测通过（2026-08-25 前用户侧完成）✅**：`.env` 配 `MAIL_PROVIDER=smtp` + `SMTP_USER`/`SMTP_PASS`
  后 `go run ./scripts/mailtest <收件邮箱>` 验证成功，QQ 邮箱邮件成功送达收件箱；
  失败重试的持久化队列已于 2026-08-26 完成（见 2.21）

### 2.15 ✅ 补写根目录 README（2026-08-23）

- 仓库此前无 README，对外可读性不足；本特性补写中文 `README.md` 作为仓库入口
- 内容：项目定位（免费下载 + 应用内解锁）、功能与技术栈、快速开始（`pwsh scripts/dev.ps1` 一键启停）、
  配置（`.env` 加载规则 + 全量环境变量表）、数据库（幂等自动迁移说明）、测试（单元 + `SC_TEST_DATABASE_URL`
  门控集成测试 + e2e 脚本）、单二进制构建、目录结构、实用脚本表、文档索引
- 全部事实核对自源码（`main.go`、`go.mod`、`internal/config/config.go`、`scripts/`、`docker-compose.yml`、
  `web/package.json`、`internal/store/postgres_test.go`）；本文档索引已同步加入条目

### 2.16 ✅ 首个真实客户端接入：看图王 z-viewer（2026-08-25）

z-viewer（看图王，**Tauri 2 + Rust**，仓库 `Z:\rust_workplace\z-viewer`）作为第一个真实桌面客户端接入
软糖铺，**激活与埋点两端闭环已实测通过**。注意其技术栈是 Tauri 2 而非共识第 1 节建议的 wails——
接口层（HTTP + Ed25519 JWT）与框架无关，本次接入同时验证了该前提（共识修订记录已同步，见 `docs/consensus.md`）。

- **产品配置**：管理后台创建产品 `z-viewer`（名称「看图王」）与授权等级 `pro`（专业版）；
  等级 Ed25519 公钥与客户端内置公钥一致（数据库存 SPKI DER，客户端 `tauri.conf.json` 存 raw 32 字节 base64，
  同一密钥两种编码，客户端会自动解包）
- **客户端授权**（`src-tauri/src/license.rs`）：完整实现激活 / 在线续验 / 注销激活 + 10s HTTP 超时；
  Ed25519 JWT 离线验签、`license.json` 本地持久化、启动异步在线续验、网络失败不影响已付费用户；
  「免费版门控」由许可证状态控制（跨文件夹浏览 + 预取缓存），dev 构建恒解锁便于调试
- **配置固化**：`tauri.conf.json → plugins.store` 编译期配置（`apiBase` / `product` / `licenseLevel` /
  `licensePublicKeys` / `activatePath` / `verifyPath` / `deactivatePath` / `analyticsPath`），
  公钥支持 raw base64 / SPKI DER base64 / PEM 三种形态
- **埋点**（`src-tauri/src/analytics.rs`）：会话统计，正常退出时上报（`RunEvent::ExitRequested` 阻塞发送 3s
  超时），**只上报聚合统计不上报任何路径**（隐私单测兜底）；负载与服务端 `internal/analytics` 的
  z-viewer 解析组件、`docs/api-for-app/client-analytics.md` 示例一致（客户端版本 0.5.0）
- **实测数据**（soft-candy 开发库）：z-viewer 订单 5 笔（1 paid + 4 refunded，退款链路顺带验证）、
  激活记录 1 条、产品与等级已配置
- ~~**未做**：z-viewer 尚未在管理后台发布版本（`GET /api/v1/apps/z-viewer/latest` 返回 404），
  客户端「检查更新」联调待版本发布后跟进~~ → 已随 **v0.5.2 正式发布**落地（2026-08-30，见 2.32）；
  自动更新最终走客户端自有 GitHub Releases 通道，soft-candy 管理后台版本条目已录入（2026-08-30）

### 2.17 ✅ 管理后台产品 / 订单删除（2026-08-25）

用户确认语义后落地（`.scratch/admin-delete-app-order/`）：

- **产品删除**（`DELETE /api/v1/admin/apps/{slug}`）：物理删除，功能点/授权等级/版本级联清理；
  已有订单或激活码引用时 `409 APP_HAS_ORDERS` 拒绝删除（保留交易审计），提示改用下架
- **订单删除**（`DELETE /api/v1/admin/orders/{orderNo}`）：`pending` / `expired` / `refunded`（未支付或已退款）可删，
  删除时连带清理该订单激活码与设备绑定记录；已支付未退款订单 `409 ORDER_NOT_DELETABLE` 保留用于售后与审计。
  已退款订单可手动删除为用户补充确认的需求
- Store 双实现（Postgres + Memory）语义一致；前端产品上架页与订单页分别新增删除按钮（confirm 确认）
- 测试 `TestAdminDeleteApp` / `TestAdminDeleteOrder` 覆盖成功、拒绝、404、列表更新

### 2.18 ✅ 应用埋点落库 + 管理端数据看板（2026-08-25）

需求与验收记录见 `.scratch/analytics-dashboard/spec.md`，设计演进见 `docs/tracking-design.md` 6.1：

- **canonical event 落库**：`sql/schema.sql` 新增 `tracking_events` 表（`app_id` 外键级联 +
  通用字段 + `payload JSONB` 保留应用原始负载）；Store 接口新增 `RecordTrackingEvent` /
  `TrackingSummary`，Postgres + Memory 双实现语义一致
- **接收链路升级**：`internal/analytics` 新增 canonical `Event` + `EventSink`；`receiveAnalytics`
  handler 校验产品后注入 `AppID`；z-viewer 组件解析后打印日志 → 产出 canonical Event → Sink 落库；
  **落库尽力而为**——解析失败 502，落库失败只记日志不阻塞客户端上报
- **管理后台看板**：`GET /api/v1/admin/analytics/summary?app=&days=`（app 缺省全量、days 1..365 默认 14）；
  前端新增 `/admin/analytics`「数据看板」页——概览卡片（会话/活跃设备/Pro/Free）+ 每日趋势
  纯 CSS 柱状图（零依赖、零值日期补齐）+ 按授权状态/版本/系统分布表
- **测试**：`TestMemoryTrackingSummary`（聚合/按 app 过滤/404/days 归一/窗口过滤）、
  `TestPGTrackingEvents`（落库/聚合/404/删除产品级联清理埋点，Docker 上 PG 集成测试全量通过）、
  `TestAnalyticsPostRecordsEvent` / `TestAnalyticsPostUnknownApp` / `TestAdminAnalyticsSummary`
  （上报→sink→落库→聚合全链路、404、401、非法 days 回退）
- **评审修复**：看板聚合结构体补 camelCase JSON tag，API 与前端/`docs/api.md` 契约一致；
  Memory `DeleteApp` 级联清理 `trackingEvents`，与 Postgres `ON DELETE CASCADE` 一致；
  概览/趋势/分组统一从本地自然日零点起算（新增 camelCase 原始 JSON 断言、Memory 删除级联测试、
  双实现跨日边界测试）
- **未做**：失败重试队列（后随 2.27 落地）、Web/Wails SDK、外部平台导出（见 4.7，明确不做）

### 2.19 ✅ 邮件异步发信 + 埋点鉴权与限流（2026-08-25）

- **邮件异步队列**（`internal/mail/queue.go`）：`mail.Queue` 包装底层 Sender，`Send` 只入队立即返回，
  后台 worker 串行发送，失败按指数退避重试（1s→2s→4s…，上限 5 分钟，最多 5 次）后丢弃并记日志；
  `main.go` 统一接入（`console` / `smtp` 均生效），支付回调、补发、退款邮件不再被 SMTP 阻塞；
  优雅关停时先 drain 队列再退出（独立 5s 预算，超时丢弃剩余；评审修复见 2.20）。
  **边界**：postgres 模式已改用持久化队列（Send 先落库 `mail_outbox`，进程退出/崩溃不丢未发邮件，见 2.21）；
  memory 模式仍走内存队列（本地联调，持久化无意义；后随 2.22 统一复用持久化队列语义）。邮件只是辅助送达通道（页面展示为主），
  即使落库后仍依赖 worker 最终送达。
- **埋点鉴权**：`apps.analytics_token` 列（幂等迁移）+ Store `SetAnalyticsToken`（双实现）；
  管理后台产品列表新增「埋点 Token」按钮，`POST /admin/apps/{slug}/analytics-token` 生成 32 字节随机
  hex（旧 token 立即失效），弹窗展示供复制到客户端；产品配置 token 后上报必须携带
  `Authorization: Bearer <token>`，缺失/错误 `401 UNAUTHORIZED`；token 为空不校验（兼容已接入客户端）；
  公开接口 `GET /apps`、`GET /apps/{slug}` 返回前剥离 token，仅管理端可见
- **埋点限流**：`ipLimiter` 增加 `AllowKey`（产品+IP 复合键），单产品单 IP 滑动窗口每分钟最多 60 次，
  超出 `429 RATE_LIMITED`；鉴权通过后才计数
- **测试**：`internal/mail/queue_test.go`（异步送达/重试成功/超限丢弃/Close drain 与拒收）；
  `internal/api/analytics_auth_test.go`（鉴权 401 三态、限流 429 与跨产品互不影响、
  管理端生成 token → 公开接口不暴露 → 客户端带新 token 上报、404）；`go build / vet / test ./...`
  全绿，`npm run build` 通过
- **文档**：`docs/tracking-design.md` §6/§6.1/§7、`docs/api-for-app/client-analytics.md`（鉴权与限流）、
  `docs/api.md`（埋点接口 + admin analytics-token 端点）同步更新

### 2.20 ✅ 邮件队列关停竞态修复（2026-08-25）

评审复现并修复两处优雅关停缺陷（需求仍记录在 `.scratch/mail-queue-analytics-auth/spec.md`）：

- **P1 关闭后重试 panic**：`internal/mail/queue.go` 原 `Close()` 直接 `close(q.ch)`，worker
  在 SMTP 发送失败后的重试入队会对已关闭 channel 非阻塞 send，Go 会选中 send case 并触发
  `send on closed channel` 进程 panic；`Send` 也存在 closed 检查与 close 之间的竞态窗口。
  新增 `sendMu` 串行化入队/重试与关闭，关闭后失败邮件以 `ErrQueueClosed` 丢弃，不再放回队列
- **P3 drain 与 HTTP 关停共用 5s 预算**：`main.go` 原复用 `shutdownCtx` 调 `q.Close`，
  慢 HTTP 请求耗尽预算后队列会零秒排空；现为 `q.Close` 单独创建 5s context
- **回归测试**：`internal/mail/queue_test.go` 新增
  `TestQueueRetryDuringCloseDropsWithoutPanic`（稳定复现关闭期间失败重试）与
  `TestQueueConcurrentSendAndCloseDoesNotPanic`（Send 与 Close 并发窗口）；
  `go test ./...`、`go vet ./...` 全绿

### 2.21 ✅ 邮件持久化队列（outbox，2026-08-26）

把邮件异步队列从内存升级为数据库持久化：postgres 模式下 `Send` 先落库，进程重启/崩溃不丢未发邮件，
邮件状态与重试历史可查。需求与验收记录见 `.scratch/mail-persistent-queue/spec.md`。

- **数据表**：`sql/schema.sql` 新增 `mail_outbox`（`to_addr` / `subject` / `body` / `attempts` /
  `status` / `next_at` / `last_error` / `sent_at`），索引 `(status, next_at)`；状态机 `pending → sent / dropped`
- **抽象**：`internal/mail/outbox.go` 定义 `mail.Outbox` 接口（`Enqueue` / `ClaimDue` / `MarkSent` /
  `MarkFailed`）+ `QueuedMail`；`internal/store/postgres_outbox.go` 用 `FOR UPDATE SKIP LOCKED` 原子认领
  并把 `next_at` 推进为租约——多 worker 不重复发、崩溃后租约到期可被重新认领，既不丢也不卡死
- **队列**：`internal/mail/persistent.go` 新增 `PersistentQueue`（实现 `Sender`）：`Send` 先 `Enqueue`
  落库立即返回并非阻塞唤醒 worker，后台周期性 `ClaimDue` → 发送 → `MarkSent` / `MarkFailed`（指数退避重试，
  超限置 `dropped` 并回调 `OnDropped`）；`Close` 停止接收、等待 worker 退出，未发邮件留库下次续发；
  退避/丢弃参数复用 `QueueConfig`（新增 `Lease` 默认 1 分钟、`PollInterval` 默认 1 秒，仅持久化队列使用）
- **装配**：`main.go` postgres 模式用 `NewPersistentQueue`（`PostgresStore` 作为 Outbox），
  memory 模式沿用内存 `NewQueue`；优雅关停 switch 处理两种队列
- **测试**：`internal/mail/persistent_test.go`（内存 Outbox 驱动送达/退避重试成功/超限丢弃/关闭拒收/
  重启续发）；`internal/store/postgres_outbox_test.go`（PG 集成：落库→认领→置 sent、租约防重复认领、
  失败退避与 dropped 终态）；`go test -race ./internal/mail/`、`go vet ./...`、PG 集成测试全绿
- **顺带修复既有缺陷**：`TestPGTrackingSummaryWindowStartsAtLocalDay` 漏设 `Payload` 触发
  `tracking_events.payload` 非空约束、按空 `appSlug` 聚合受其它用例残留影响、自建产品未 `OnSale` 导致按 slug
  校验返回 `ErrNotFound`——补 `Payload`、改按 `app.Slug` 过滤、产品设 `OnSale: true`；
  `TestQueueDropsAfterMaxAttempts` 与新队列丢弃用例的 `OnDropped` 回写 slice 存在数据竞争（`-race` 检出），加 `sync.Mutex` 保护
- **补充（2026-08-26）**：管理端查看/重放界面已随 2.22 落地（`.scratch/llm-next-backlog` A1 邮件队列管理后台）；
  真实 SMTP 授权码实测此前已由用户侧完成（成功送达收件箱，见 4.2）——本节原始「未完成」两项均已闭环

### 2.22 ✅ 大模型候选清单 A 类落地（2026-08-26）

需求与实施记录见 `.scratch/llm-next-backlog/spec.md`（`.scratch` 写权限受限时实际记录在
`docs/llm-next-backlog/spec.md`），本轮把可仓库内闭环的 A 类候选全部落地：

- **邮件 outbox 管理后台**：`ListMailOutbox` / `RetryMail` 双实现（Postgres + Memory），
  `GET /admin/mail/outbox` + `POST /admin/mail/outbox/:id/retry`，管理后台新增「邮件队列」页面；
  memory 模式也复用 `PersistentQueue` 语义便于本地联调
- **埋点看板导出/增强**：新增 `GET /admin/analytics/export` CSV 导出
  （totals/daily/license/version/os/arch/byFeature），看板新增「按架构」「按图片格式」维度，
  `byFeature` 从 z-viewer `formats` 负载聚合，前端「导出 CSV」按钮
  （「按架构」后随 2.49、「按图片格式」后随 2.43 / 2.45 整体移除）
- **安装包上传**：新增 `internal/storage.Uploader`（`LocalUploader` + 阿里云 OSS REST 签名上传器）、
  `POST /admin/binaries`、版本发布表单「上传安装包」；无 OSS 凭据时写 `UPLOAD_DIR/binaries` 经 `/uploads` 服务，
  真实 OSS 联调待 bucket / AccessKey / CDN 域名
- **生产部署模板**：`scripts/deploy/` 新增 systemd unit、Nginx 反代、install、backup、build-release
- **CI/smoke**：新增 `scripts/ci-check.ps1`（vet + test + npm build）与 `scripts/smoke-public.ps1`（前台路由 + 公开 API）
- **领域/架构文档**：新增根 `CONTEXT.md` 术语表与 `docs/adr/0001-0004`
- **占位信息配置**：支持邮箱/ICP 改为构建期 `VITE_SUPPORT_EMAIL` / `VITE_ICP_NO` 覆盖
- **验证**：`go test ./...` / `go vet ./...` / `npm run build` 全绿；PG 集成测试代码已补 outbox list/retry 用例

### 2.23 ✅ 邮件 outbox 评审修复（2026-08-26）

- **API 返回字段与前端契约**：`QueuedMail.ID` 补 `json:"id"`，`GET /admin/mail/outbox` 的列表项统一为
  前端读取的 `item.id`，修复 ID 列空白与重试按钮请求 `/outbox/undefined/retry` 后 422
- **重试竞态**：`RetryMail` 只能重试 `dropped`，或 `next_at` 尚未进入租约/退避的 `pending`；已认领或
  退避中的邮件返回 `404 MAIL_NOT_FOUND`，不会把在途邮件重置为立即可认领，避免 worker 在 SMTP 发送期间
  对同一封邮件重复投递
- **测试**：API raw JSON 断言 `id` 且无大写 `ID`；Memory / PG 集成测试新增「租约内手动重试拒绝且
  不再被认领」回归用例
- **文档同步**：`docs/api.md`、`docs/adr/0002-persistent-mail-outbox.md`、
  `docs/llm-next-backlog/spec.md`（`.scratch/mail-persistent-queue/spec.md` 写权限受限时沿用
  2.22 的记录位置）

### 2.24 ✅ uncommit 改动评审修复（2026-08-26）

对 uncommit 改动（2.22 的埋点看板导出、安装包上传等）跑评审，修复全部 3 个发现（P2×2 / P3×1）：

- **本地安装包上传返回相对 URL（P2）**：`LocalUploader` 默认只返回 `/uploads/binaries/...` 相对路径，
  桌面客户端无法解析为可下载地址。`LocalUploader` 新增 `BaseURL` 字段并由 `NewUploader` 注入
  `SiteBaseURL`，`POST /admin/binaries` 现在返回绝对 URL（如 `https://example.com/uploads/binaries/xxx.exe`），
  `GET /apps/{slug}/latest` 下发的 downloadUrl 可直接在系统浏览器打开
- **Postgres byFeature 聚合 int64 溢出（P2）**：`formats` 计数来自客户端，
  原 `SUM(f.value::bigint)` 对接近 int64 上限的值求和会溢出、超长数字字符串直接 cast 报错，
  导致 `/admin/analytics/summary` 与 `/export` 返回 500。聚合改为：正则限 9 位数字（单值 ≤ 10 亿，
  cast 必然安全）+ `LEAST(SUM(...), 9223372036854775807)` 钳制总和，恶意负载不再打挂看板
  （相关聚合代码后随 2.45 移除，钳制防御随之失效）
- **CSV 导出公式注入（P3）**：客户端可控的 licenseStatus / version / os / arch / formats 键
  原样写入 CSV，`=HYPERLINK(...)` 等会在 Excel/LibreOffice 中被当公式执行。
  新增 `csvSafe` 对以 `= + - @ tab CR` 开头的单元格加单引号前缀
- **验证**：新增回归用例 `TestLocalUploaderAbsoluteURLWithBaseURL`（storage）、`TestCSVSafe` 与
  `TestAdminAnalyticsExportSanitizesCells`（api）、`TestPGTrackingSummaryClampsFeatureCounts`（PG 集成）；
  `go test ./...`、`go vet ./...` 全绿
### 2.25 ✅ 发布脚本与 analytics 聚合回归修复（2026-08-26）

对上一轮 release/analytics 改动继续评审后修复 3 个缺陷（P2×2 / P3×1）：

- **发布脚本根路径过浅（P2）**：`scripts/deploy/build-release.ps1` 原来只 `Split-Path` 到
  `scripts`，导致 `web` 与 Go module 都从错误目录执行；改为上移两级到仓库根，脚本已实际跑通。
- **`formats: null` 导致看板 500（P2）**：`byFeature` 查询仅判断字段存在，未排除 JSON null；
  合法 z-viewer 负载可能带 `"formats": null`，使 `/admin/analytics/summary` 与
  `/admin/analytics/export` 同时失败。谓词增加
  `jsonb_typeof(te.payload -> 'formats') = 'object'`，并扩展 PG 集成测试覆盖。
  （相关 byFeature 查询后随 2.45 移除）
- **Memory featureCounts 聚合语义不一致（P3）**：原实现解码为 `map[string]int`，数字字符串或
  超 int64 值会让整条事件被跳过，重复求和还可能溢出。现改为按原始 JSON 值处理，只累加与
  Postgres 相同的 1..9 位十进制数字（含数字字符串），并在累加时钳制到 `MaxInt64`。
- **验证**：新增 `TestMemoryFeatureDistributionCoercesMalformedValues`、
  `TestFeatureFormatValueMirrorsPostgresCoercion`、`TestAddFeatureCountClampsAtMaxInt64`；
  扩展 `TestPGTrackingSummaryClampsFeatureCounts` 覆盖 null 与数字字符串。
  `go test ./...`、`go vet ./...`、`scripts/deploy/build-release.ps1` 均通过。

### 2.26 ✅ 前台下载入口改为自动指向最新 stable 版本（2026-08-26）

需求与验收记录见 `.scratch/storefront-download-latest/spec.md`。产品上架页的
「免费下载地址」手填栏与体系内已有的版本发布（stable/beta channel + latest 查询）重复，
手填地址不会随发版自动更新，容易过期/失配：

- **移除产品级 `download_url`**：`sql/schema.sql` 的 `apps` 表删除 `download_url` 列并加
  `ALTER TABLE apps DROP COLUMN IF EXISTS download_url` 迁移旧库；store 层
  `CreateApp`/`UpdateApp`/`queryApps`/种子 SQL、`adminAppReq` 同步移除，上架页删除该输入栏。
- **前台下载入口由版本表派生**：公开接口 `GET /api/v1/apps` 与 `GET /api/v1/apps/{slug}`
  返回的 `downloadUrl` 运行时取 `app_versions` 最新 `stable` + `windows` 版本安装包地址
  （`fillLatestDownloadURL`），随版本发布自动更新；产品未发布任何版本时为空字符串，
  前台（首页卡片 + 详情页）沿用既有 `v-if="downloadUrl"` 隐藏下载按钮。
- **文档**：`docs/api.md` §4 产品对象说明同步（downloadUrl 不再手填落库）。
- **验证**：新增 `TestStorefrontDownloadFromLatestStable`（API 层：无版本为空、
  列表/详情同步派生、beta 与 macos 不混入、新版本发布后自动跟随）；`go test ./...`、
  `go vet ./...`、PG 集成测试（`SC_TEST_DATABASE_URL`）、`npm run build` 全绿。

### 2.27 ✅ 埋点失败重试队列（analytics_outbox，2026-08-27）

补齐 `docs/tracking-design.md` §6.1 的纯代码缺口：`tracking_events` 落库失败不再只记日志忽略，
改为先写入持久化重试队列，worker 后台重放，管理端可查看/手动重试（模式对齐邮件 outbox 2.21）：

- **持久化抽象**：`internal/analytics/outbox.go` 定义 `QueuedEvent`（canonical 字段 + `attempts` /
  `status` / `next_at` / `last_error` / `sent_at`，`AppSlug` 仅列表返回）+ `analytics.Outbox` 接口
  （`EnqueueEvent` / `ClaimDueEvents` / `MarkEventSent` / `MarkEventFailed`）；
  `internal/analytics/persistent.go` 实现 worker（`PersistentQueue`）：入队唤醒、周期轮询、
  `FOR UPDATE SKIP LOCKED` 原子认领 + 租约、失败指数退避（1s→2s→4s…，上限 5 分钟，
  `MaxAttempts` 默认 5 超限置 `dropped`）、关停排空、重启续投遗留 pending。
- **存储双实现**：`sql/schema.sql` 新增 `analytics_outbox`（`app_id` 外键级联 + 认领索引）；
  `internal/store/analytics_outbox.go`（PG：认领/状态机/管理端列表 join apps 填 `appSlug`、
  不返回 payload 大字段/手动重试不重置在途租约）+ `MemoryStore` 同语义实现，
  `DeleteApp` 同步清理排队事件（与 tracking_events 级联语义一致）。
- **接线**：`main.go` 中 `directSink`（只写 `tracking_events`）失败 → `analyticsQueue.Enqueue`；
  入队也失败（同故障面）时与旧行为一致只记日志、不阻塞客户端上报；优雅关停时 `Close` 排空到期事件。
- **管理端**：`GET /api/v1/admin/analytics/outbox?status=&limit=&offset=` +
  `POST /admin/analytics/outbox/{id}/retry`（404 `ANALYTICS_EVENT_NOT_FOUND`）；
  管理后台新增「埋点队列」页面（`/admin/analytics-outbox`），展示产品/设备/版本/状态/尝试次数/
  最近错误并支持手动重试，交互与「邮件队列」页一致。
- **验证**：worker 单测（送达/退避重试/超限丢弃/关停拒绝/重启续投）+ API 测试（列表/筛选/重试/
  camelCase `id`）+ PG 集成测试 5 用例（认领/租约防重复/退避不重领/列表 join/手动重试不重置租约）
  全部通过；`go vet ./...`、`npm run build` 全绿。
- **文档**：`docs/tracking-design.md` §6.1/§7、`docs/api.md` 管理端接口表、新增
  `docs/adr/0005-analytics-outbox.md`。

### 2.28 ✅ 埋点 outbox 评审修复（2026-08-27）

对 2.27 做一轮评审后修复两个 P2 契约/统计正确性问题：

- **Memory 列表不再回传 payload（P2）**：`MemoryStore.ListAnalyticsOutbox` 原样拷贝
  `QueuedEvent` 导致 `STORE_DRIVER=memory` 管理端列表把原始负载序列化为 base64，违反
  `docs/api.md` 的「不返回 payload 大字段」契约；现追加前清空 `Payload`，与 Postgres 一致。
  新增 `TestMemoryListAnalyticsOutboxOmitsPayload`。
- **重放事件保留首次 received_at（P2）**：原 `QueuedEvent.Event()` 不还原 `ReceivedAt`，
  `directSink` 又总写 `time.Now()`，跨自然日边界失败后重放会落错统计日。现 `analytics.Event`
  增加 `ReceivedAt`，`QueuedEvent.Event()` / `PersistentQueue.Enqueue` 保留首次接收时间，
  `directSink` 仅在零值时回退 `time.Now()`（覆盖非排队路径）。新增
  `TestPersistentQueuePreservesReceivedAt`。
- **验证**：`go test ./internal/analytics ./internal/store ./internal/api` 全绿。

### 2.29 ✅ 埋点看板功能分布按产品隔离（2026-08-27）

（本节 byFeature 口径与「功能使用分布」卡片后随 2.43 / 2.45 整体移除，仅作历史记录）

评审发现「按图片格式」维度（`byFeature`）把 z-viewer 特有的 `formats` 负载当通用维度聚合：
未指定 `app`（全部应用）时所有产品的 `payload.formats` 混入同一个列表，不同产品同名格式键会被
静默相加；且各产品自定义功能维度语义本就不同（z-viewer 是图片格式浏览，速记鸭将来可能是
创建消息数），放进同一张看板卡片不可比。修复分两层：

- **API 口径（防混加）**：`TrackingSummary` 的 `byFeature` 在未指定 `app` 时键拼为 `appSlug/格式`
  （如 `z-viewer/jpg`），指定 `app` 时保持纯格式键（如 `jpg`）；Postgres（`CASE` +
  `GROUP BY 1`）与 Memory（`featureCounts` 增加 `slugByID`）双实现语义一致，全量导出 CSV 亦不再跨产品相加。
- **展示（隔离产品维度）**：管理端「功能使用分布」卡片仅在选定具体产品时展示该产品自己的
  功能数据（z-viewer 为图片格式），全部应用时隐藏并提示「各产品功能维度不可比」；
  卡片标题由「按图片格式」改为通用「功能使用分布」，空态提示「该产品暂未上报功能使用数据」。
- **验证**：新增 Memory / PG / API 三层拆桶回归用例（两个产品各报同名 `png` 键断言拆开
  不相加、不出现裸键、单产品时纯键），并更新 PG 全量聚合断言为带前缀键；
  `go test ./...`、PG 集成测试、`npm run build` 全绿。

### 2.30 ✅ 埋点留存分析（cohort = 设备首次活跃日，2026-08-28）

`docs/project-status.md` §4.5 最后一处看板未完成项落地：留存分析维度
（设计确认：z-viewer 只在退出时上报会话统计、无独立注册事件，故 cohort 采用**设备首次活跃日**
而非"首次会话/注册日"，即该设备在 `tracking_events` 中最早的 `received_at` 自然日）。

- **API**：`GET /api/v1/admin/analytics/retention?app=&days=`（`app`/`days` 参数与 summary 一致，
  默认 14 天窗口，1..365）；返回 `{ appSlug, days, cohorts }`，`cohorts` 窗口内每天一行
  `{ date, devices, retention }`（零 cohort 日期补齐）：`devices` 为该日首次活跃设备数，
  `retention` 为 `[{ day, devices, rate }]`（`day` ∈ 1/3/7/14/30，留存率百分数 1 位小数）
- **双实现**：Postgres（CTE `first_seen` 取每设备最早 received_at + `daily_active` 每日活跃集合，
  cohort 日 + N 天 `EXISTS` 判断留存，零 cohort 日期由 Go 侧补齐）与 Memory（同口径遍历实现）
  语义一致；未到期（cohort 日 + N 在未来）观察点不返回，前端显示 "—"；零 cohort 行
  统一返回空 `retention`（前端同样显示 "—"，不输出 "0 / 0.0%"）
- **前端**：看板页新增「留存分析」卡片（首次活跃日 / 新增设备 / 第 1/3/7/14/30 天
  设备数+留存率表格，横向滚动防窄屏挤压）
- **测试**：`TestMemoryTrackingRetention` + `TestPGTrackingRetention`（PG 集成）覆盖 cohort
  大小、第 1/3 天留存、未到期过滤、app 过滤/404、零值补齐；`TestAdminAnalyticsRetention`
  覆盖鉴权、camelCase 契约、404、非法 days 回退；
  `go test ./...`（含 PG 集成）、`go vet ./...`、`npm run build` 全绿
- **评审修复**：Memory / Postgres 零 cohort 行原先一个返回已到期 "0 / 0.0%" 观察点、一个返回空数组；
  现 `retentionPoints` 对 `cohortSize <= 0` 统一返回空 `retention`，并补 `TestRetentionPointsZeroCohortIsEmpty`
  与两个 store 级 parity 断言

### 2.31 ✅ 应用接入文档整理合并为单文件外发指南（2026-08-28）

`docs/api-for-app/` 原为 4 个文件（README 总览 + client-license / client-update / client-analytics），
通用约定、z-viewer 接入方说明、内部文档引用在多个文件间重复，且内部引用（`docs/api.md`、
`docs/tracking-design.md`、`docs/project-status.md`、内部仓库路径）不适合直接发给外部接入方。
整理合并为**单文件自包含接入指南** `docs/api-for-app/soft-candy-integration-guide.md`
（不沿用 README.md 命名避免与仓库内目录说明歧义；文件名自明，复制到接入方仓库后可交由
开发者或 AI 编码助手直接实施），按它即可快速完成授权 + 埋点 + 检查更新接入：

- **结构**：0 如何使用本文档（给接入方与 AI 编码助手：接入前参数收集表 / 实施顺序 /
  行为约定与契约约束）→ 1 接入总览与上架前对齐事项 → 2 通用约定（唯一一份）→ 3 授权激活
  （基本概念 / activate / verify / deactivate / 离线验签 JWT claims / 推荐流程 / 关键提醒）→
  4 埋点上报（请求 / 鉴权 / 负载示例 / 错误码 / 行为约定）→ 5 检查更新 →
  6 z-viewer 参考实现（去除内部路径，保留客户端配置字段与授权模块行为要点）→
  7 接入检查清单（新增，对外发布前逐项确认）。
- **去冗余**：通用约定（Base URL / 错误结构 / JSON）只写一次；接口契约、错误码、行为约定
  全部保留无删减；内部实现细节中性化（如埋点解析组件仅保留「自定义负载需先与软糖铺约定
  解析方式」的对接方视角表述）。
- **文件变更**：删除 `client-license.md` / `client-analytics.md` / `client-update.md`
  （内容已并入，git 历史可查）；根 `README.md` 与 `docs/api.md` §4.1、§7、
  `docs/tracking-design.md` 的活引用改为指向合并后文档的对应章节；
  `CONTEXT.md` 引用目录路径不变仍有效；历史条目中的旧文件名引用保留不改史实。

### 2.32 ✅ 首个产品正式发布：看图王 z-viewer v0.5.2（2026-08-30）

z-viewer（仓库 `Z:\rust_workplace\z-viewer`，origin `superMC5657/z-viewer`）**v0.5.2 已打 tag
并推送到 GitHub**，工作区干净。M5 发布范围全部落地（以下状态均在 z-viewer 仓库核实）：

- **NSIS 安装包**：自定义模板 `src-tauri/nsis/installer.nsi` + `installer-hooks.nsh`，
  `installMode: currentUser`，简体中文
- **文件关联**：通过 `installerHooks` 挂载的自定义钩子 `nsis/installer-hooks.nsh` 实现**非抢占式关联**——
  仅把 Image Viewer 注册为「打开方式」候选（`OpenWithProgids`，HKCU per-user，无需管理员），
  扩展名清单与 `src/browse/mod.rs COMMON_EXTS` + `src/decode/mod.rs RAW_EXTS` 保持同步；
  未配置 `bundle.fileAssociations`，NSI 模板里的占位符关联宏为空循环不生效
- **检查更新 / 自动更新**：`tauri_plugin_updater` 已接入（minisign 公钥内置，windows `installMode: passive`）。
  **更新通道为客户端自有 GitHub Releases**——endpoints 指向 `superMC5657/z-viewer-release` 仓库的
  `releases/latest/download/latest.json`（gh-proxy.com 镜像优先，GitHub 直连兜底），**不经过**
  soft-candy 的 `GET /api/v1/apps/z-viewer/latest`；soft-candy 版本 API 保留为商店侧/备用通道
- **埋点**：自 v0.5.1 起上报携带 Bearer token（per-app token 鉴权，见 2.19）

**soft-candy 侧状态**：v0.5.2 版本条目**已由人工在管理后台录入** `app_versions`（2026-08-30 确认），
前台「免费下载」按钮按最新 `stable` + `windows` 派生（见 2.26）正常展示下载入口；
后续版本迭代沿用同一发布流程（版本发布表单填 GitHub Release 安装包链接，sourceType=github）。

### 2.33 ✅ 埋点 Token 重新生成二次确认（2026-08-31）

原「埋点 Token」按钮点击即无条件重新生成，容易误触导致旧 token 失效、客户端上报 401。改为两段式：

- **无 token 的产品**：点击按钮直接生成并弹窗展示（行为不变）；
- **已有 token 的产品**：点击按钮先弹出确认弹窗，明确提示"旧 token 将立即失效、使用旧 token 的客户端上报返回 401、需更新客户端配置"，须在弹窗内手动点击「重新生成」才会调用生成接口，点「取消」/关闭弹窗不产生任何变更。

改动仅前端 `web/src/views/admin/AdminApps.vue`（`openTokenFlow` 分流 + 确认弹窗 + 生成成功后同步本地列表的 `analyticsToken`，保证下次点击走确认分支）；后端接口与测试不变。`npm run build` 与 `go test ./...` 全绿。
同日微调：token 展示弹窗「复制」按钮原来继承全局 `.btn` 尺寸（44px 高），与「完成」按钮（38px 高）不一致——
将弹窗按钮的尺寸覆盖规则同时应用到 `.token-row .btn`，两个按钮现在同尺寸且随 `.token-row` 纵向居中对齐。

### 2.34 ✅ z-ffmpeg 埋点接入通用 Session 组件，看板可见（2026-08-31）

z-ffmpeg 客户端已按接入指南真实上报，服务端日志能看到 payload，但数据看板查不到 z-ffmpeg 会话。
根因：`main.go` 只给 z-viewer 注册了组件，z-ffmpeg 走默认 Logger（只打印不落库 `tracking_events`）。

- 新增通用会话组件 `internal/analytics/session.go`（`analytics.Session`）：解析与 z-viewer
  一致的公共字段（deviceId / licenseStatus / version / os / arch / sessionStart / sessionEnd），
  打印 `[analytics][session]` 日志并产出 canonical Event，走与 z-viewer 共享的 Sink 链路
  （落库失败 → `analytics_outbox` 排队重试）；`main.go` 提取共享 sink 闭包并注册 `z-ffmpeg`。
- **自有字段只落库不聚合**：z-ffmpeg 的 `events` / `presets` / `ffmpegDownloaded` 等完整原始 payload
  原样存 `tracking_events.payload`（JSONB），后续按需分析；本次不改看板聚合 SQL，数据库 schema 零改动。
- 协议相同的新应用今后接入只需 `main.go` 注册一行 `Register("<slug>", analytics.NewSession())`。
- 单测 `session_test.go` 四组（日志字段 / canonical Event / 未知字段容忍 / 非法 JSON），
  `go test ./...` 全绿；客户端与看板前端零改动。设计说明见 `docs/tracking-design.md` §4.1、
  `.scratch/z-ffmpeg-analytics-session/spec.md`。

### 2.35 ✅ 全项目时间口径统一北京时间（2026-08-31）

问题：日志显示北京时间，但数据库里的 `timestamptz` 显示为 UTC，且看板 `DATE_TRUNC` 按日切分
比北京时间早 8 小时（每日趋势把北京时间 0:00–8:00 的会话算进前一天）。根因：postgres 容器
默认 UTC 时区；Go 进程本地时区依赖宿主机（生产部署可能不是北京时间）。

- `main.go`：启动时 `time.LoadLocation("Asia/Shanghai")` 并设置 `time.Local`（`import _ "time/tzdata"`
  内嵌时区库，精简 Linux 部署环境也可加载），日志、看板自然日窗口、outbox 退避等本地时间运算
  不再随宿主机漂移。
- `docker-compose.yml`：postgres 容器加 `TZ=Asia/Shanghai` + `PGTZ=Asia/Shanghai`，并加
  `command: postgres -c timezone=Asia/Shanghai -c log_timezone=Asia/Shanghai`。
  **踩坑记录（2026-08-31 补充）**：数据卷若在 UTC 时期初始化，`initdb` 会把 `timezone=UTC`
  写进数据目录里的 `postgresql.conf`，且换容器/设 `TZ` 环境变量都不会更新它（`TZ` 只在首次
  initdb 时生效）。当时的 `SHOW timezone` = `Asia/Shanghai` 其实是容器内 `PGTZ` 环境变量让
  psql 客户端在连接时自行上报的会话时区（pg_settings.source=client），掩盖了服务端默认仍为
  UTC 的事实；Go 后端连接不上报时区，看板 `DATE_TRUNC` 依旧按 UTC 切天（北京时间 0:00–8:00
  归前一天）。已对现有数据卷 `ALTER SYSTEM SET timezone/log_timezone = 'Asia/Shanghai'` +
  `pg_reload_conf()` 修复（写入卷内 `postgresql.auto.conf`，重启保持）；compose `command`
  参数优先级最高，保证未来换卷/重建也强制北京时区。
- 客户端显示注意：DataGrip/GoLand 的数据库面板从 2021.1 起故意把 JDBC 连接的 JVM 默认时区
  设为 UTC，pgjdbc 又会把客户端 JVM 时区写进启动包覆盖服务端默认（pgjdbc #2927），所以 IDE
  面板显示 UTC 与服务端无关，需在数据源 Options → Time zone 设 `Asia/Shanghai`（或 Advanced →
  vmOptions 加 `-Duser.timezone=Asia/Shanghai`）后重连。本机已直接在用户级
  `%APPDATA%\JetBrains\GoLand2026.1\goland64.exe.vmoptions` 追加该参数（2026-08-31），重启 GoLand 后生效。
- 存储层注释与文档口径同步（`tracking-design.md` §6.1）。**`timestamptz` 存的是绝对时刻，
  历史数据无需迁移**，只影响展示与按日切分。
- 生产部署要求（见 §4.4）：系统 PostgreSQL 配置 `timezone='Asia/Shanghai'`，Go 服务 systemd
  单元可加 `Environment=TZ=Asia/Shanghai`（代码已强制，双保险）。

### 2.36 ✅ 文档去冗余整理（2026-08-31）

全仓文档对照代码现状核查后做一轮去冗余，原则：同一信息只在一处维护，其余改为指针。

- **文档索引收敛到 README**：本文件头部与 README 各维护一份文档索引，内容高度重叠；本文件的索引表
  删除，改为指向 README「文档索引」。§5「仓库结构」同理与 README「目录结构」重复且已落后实际
  （缺 `internal/license/`、`internal/storage/`），一并删除改为指针。
- **README 补齐滞后事实**：数据库表清单补 `tracking_events` / `mail_outbox` / `analytics_outbox`；
  目录树补 `internal/storage/` 并更新 mail / analytics / store 注释；管理后台描述补数据看板与
  邮件/埋点队列页；文档索引补 `docs/llm-next-backlog/spec.md` 条目。
- **修正失效引用**：§4.5、§4.7、§6 中指向 2026-08-28 已合并删除的 `client-license.md` /
  `client-analytics.md` 的活引用改为 `docs/api-for-app/soft-candy-integration-guide.md` 对应章节；
  §2 历史条目中的旧文件名引用按 2.31 约定保留不改史实。
- 本文件头部更新日期同步为 2026-08-31。其余文档（api.md / tracking-design.md / integration-guide /
  CONTEXT.md / adr）已随 08-29 之后的代码提交更新，经核查无滞后，本次不动。

### 2.37 ✅ 激活令牌有效期（exp）按授权等级可配置（2026-08-31）

原 exp 硬编码为 30 天（`internal/license.TokenTTL`），现改为管理端按授权等级配置
`tokenTtlDays`（单位天，1~3650，默认 30），激活与在线续验签发时按所属等级计算：

- 存储：`app_license_levels` 新增 `token_ttl_days INT NOT NULL DEFAULT 30`（schema.sql 含
  `ADD COLUMN IF NOT EXISTS` 迁移，存量库重启后自动补列）；`store.LicenseLevel` 与
  postgres/memory 两套 CRUD 同步该字段。
- Admin API：`adminLicenseLevelReq` 增加 `tokenTtlDays`（`*int`），校验 1~3650
  （`INVALID_TOKEN_TTL`）；PUT 缺省时沿用数据库现有值（与公私钥留空沿用语义一致）。
- 签发：`internal/api/license.go` `signLicense` 改按 `level.TokenTTLDays` 计算，0/负值兜底回
  `license.TokenTTL`（30 天）防脏数据。客户端契约不变——响应中 `expiresAt` 本来就动态返回，
  客户端继续以 `expiresAt` 为准即可。
- 管理端：`AdminLicenses.vue` 表单新增「令牌有效期（天）」数字输入，等级列表新增「有效期」列。
- 文档：`docs/api.md`（license-level 请求体与 JWT exp 说明）、集成指南 3.4 离线策略建议
  （不再写死 30 天，提醒以 `expiresAt` 为准）同步。

### 2.38 ✅ 修复 activations.last_seen_at：插入即 NULL + verify 不刷新（2026-08-31）

**现象**：z-ffmpeg 在管理端「设备绑定」页的最近在线时间（lastSeenAt）始终为空，z-viewer 却正常显示。

**根因（两个叠加，与渠道无关）**：

- `last_seen_at TIMESTAMPTZ` 可空且无默认值，Postgres `BindDevice` 首次绑定的 INSERT 只写
  `(cdk_id, device_id)` → **新激活行落库即 NULL**；memory store 却在插入时写入 now，两套实现
  不一致，单测掩盖了问题。只有同设备**再次 activate** 走已绑定分支的 UPDATE 才会填上——
  z-viewer 有重复激活行为所以有值，z-ffmpeg 只激活一次后全走 verify，于是永远 NULL。
- verify（在线续验）对 activations 只读不写，成功续验也不刷新 last_seen_at。

**修复**：

- Schema：`last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now()`，存量库三条幂等迁移
  （SET DEFAULT → 回填 `last_seen_at = activated_at` → SET NOT NULL）。
- Postgres `BindDevice` INSERT 显式写 `last_seen_at = now()`，与 memory store 对齐。
- 新增 `Store.TouchActivation`（UPDATE last_seen_at = now()，0 行返回 ErrNotFound），
  verify 验签/双凭证/CDK 校验全通过后调用，替代原 `GetActivation` 只读检查（一条 SQL
  同时完成绑定校验 + 刷新）；activate 路径不变。
- 测试：store 层覆盖首次绑定非空 / Touch 刷新 / 未绑定 ErrNotFound；API 层断言 verify
  刷新 LastSeenAt。

### 2.39 ✅ 管理后台产品下拉选择刷新后不再跳回第一个（2026-08-31）

激活授权 / 版本发布 / 数据看板三页的产品下拉框选中状态原先只存内存，刷新即回落到第一个
产品（z-ffmpeg 因此每次都要重选）。修复：新增 `web/src/composables/useAppSlugParam.js`，
把选择与 URL `?app=` 参数双向同步（replace 不产生历史记录），刷新 / 分享链接 / 回退均保持
选中；URL 参数指向的产品不存在时回落默认值。数据看板为「空 = 全部应用」语义，传
`fallbackFirst: false` 不强制回落。URL 带参数使 slug 初始即选中时 watch 不触发，
AdminLicenses 在 onMounted 手动补一次列表加载。

数据看板「时间范围」同步持久化到 `?days=`，默认从 14 天改为 7 天（即第一个选项），
缺省/非法值回落 7，URL 中默认值不落参数保持简洁。

### 2.40 ✅ 授权等级「生成并保存」拆分为「生成」（2026-08-31）

管理端激活授权页原「生成并保存」按钮一键生成密钥并直接入库，与表单「保存」职责重叠且
无法在保存前检查密钥。拆分后：

- 新增 `POST /admin/license-keypairs/generate`：仅生成一对 Ed25519 密钥（PEM）返回，
  不落库（旧「生成并保存」接口 `POST /admin/apps/{slug}/license-levels/generate` 保留，
  作为 API 契约向后兼容，前端已不再调用）。
- 表单「生成」按钮：点击后密钥对填入公钥/私钥输入框，用户填完名称、能力等信息后自行
  「保存」入库，保存前可用「验证密钥对」核对。

### 2.41 ✅ 移除产品级默认授权等级，订单等级改由下单请求指定（2026-09-01）

为接入多等级（pro / ultra…）铺路：`defaultLicenseLevel` 只是下单链路的等级来源，
会掩盖「产品实际有哪些可购等级」。移除后等级语义完全收敛到授权等级表：

- **schema**：`apps.default_license_level` 列删除；`orders` 新增 `license_level` 列
  （下单请求 `level` 落库）。存量订单一次性回填 `'pro'`（历史上唯一等级来源即默认值 'pro'）。
- **下单**：`POST /api/v1/orders` 必填 `level`，服务端校验该产品下此等级存在且启用
  （`INVALID_LEVEL` / `LEVEL_NOT_FOUND` / `LEVEL_DISABLED`），写入订单；结算与补发
  卡密不再兜底 `'pro'`，等级缺失视为脏数据直接报错。
- **公开接口**：`GET /apps/{slug}` 新增 `licenseLevels` 摘要（仅启用项，只含
  name/label/description，不含密钥），下单页据此渲染等级选择；无启用等级时前端禁用下单。
- **前端**：BuyPage 新增授权等级选择（默认选中第一个可购等级，仅 UI 预选）；
  AdminApps 上架/编辑表单删除「默认授权等级」字段；`createOrder` 请求携带 `level`。
- **管理端**：应用创建/编辑请求体删除 `defaultLicenseLevel` 字段（API 不兼容变更）。
- **验证**：`internal/api/order_level_test.go` 覆盖缺 level / 等级不存在 / 等级停用 /
  成功下单落库 / 公开等级不泄密钥；`go test ./...` 全绿，`web` 构建通过；
  e2e-admin.ps1 调整为登录 → 生成等级 → 下单（带 level）顺序。
- **接入文档**：`docs/api-for-app/soft-candy-integration-guide.md` 同步更新（头部变更提示、
  上架对齐清单、3.2 `level` 字段多等级建议、3.4 离线验签按等级选公钥、第 7 节检查清单），
  并同步至 z-ffmpeg 仓库副本 `docs/soft-candy-integration-guide.md`。

后续（未做，已登记 `docs/llm-next-backlog/spec.md` C 节候选）：客户端（z-ffmpeg 等）侧
配合改造——激活请求传空 level 由服务端按激活码等级签发、离线验签按令牌内 level 查
`licensePublicKeys` 表选公钥。（属 z-ffmpeg 客户端仓库侧工作，本仓库服务端已支持空 level 回落）

### 2.42 ✅ 埋点全应用统一 Session 组件（slug 改名免疫）+ 看板全量视图精简（2026-09-01）

背景：产品 slug 是主键（管理接口不可改），运营中产品标识仍可能变更（如直接改库），
届时服务端按 slug 注册的组件会全部失配，上报退化为默认 Logger 只打印不落库，
数据静默丢失。改造后服务端对埋点 slug 完全无依赖：

- **后端**：删除按 slug 注册的专用组件；`analytics.Session`
  成为唯一内置组件，`main.go` 将其（带 Sink）注入 Registry 作为 fallback——任意 slug 上报
  都解析公共字段（deviceId / licenseStatus / version / os / arch / sessionStart / sessionEnd）
  并落库 `tracking_events`，落库失败仍走 `analytics_outbox` 排队重试。`api.Server` 默认
  Registry 的 fallback 同步改为 Session（无 Sink）；`Logger` 仅保留为 `NewRegistry(nil)`
  的最终兜底。自有字段不经组件解析、完整存 `payload JSONB`，byFeature（`payload->'formats'`）
  聚合与看板功能分布不受影响（后随 2.43 / 2.45 移除，应用专属看板口径见 2.44）。
- **行为变化**：公共字段类型不匹配（如 `deviceId` 传数字）从"Logger 静默吞掉"变为
  `502 ANALYTICS_PROCESSING_FAILED`，协议错误显式暴露。
- **前端**：数据看板全量视图移除右下角「功能使用分布」占位卡片；功能分布仍在选中具体
  产品后展示（即应用维度的看板视图，本次按要求未再拆独立页面）。
- **验证**：`go test ./...` 全绿（analytics / api 测试已同步：fixture 改 fallback=Session、
  slug 取 z-viewer / z-ffmpeg）；`web` vite 构建通过、改动组件 script 经 node --check 校验。
- **文档**：`docs/tracking-design.md` §2/§3/§4/§4.1/§5/§6/新增 §6.2、
  `docs/adr/0003-tracking-canonical-events.md` Amendment、
  `docs/api-for-app/soft-candy-integration-guide.md`（接入方 slug 说明）同步更新。
- **未做**：独立的「应用看板」页面（按应用拆分功能分布入口）暂不排期（用户确认不动），
  如后续需要可基于现有 `?app=` 单应用视图拆分。

### 2.43 ✅ 数据看板移除功能使用分布卡片（2026-09-01）

承接 2.42 的后续决策：未来会针对不同应用开发专属看板，功能使用分布（`byFeature`，各产品
自定义维度）不再放在通用数据看板里展示：

- **前端**：`AdminAnalytics.vue` 彻底移除「功能使用分布」卡片（含选中具体产品时的数据卡片
  与全量视图占位提示，2.42 曾保留前者）。数据看板页现展示：概览卡片、每日会话趋势、
  留存分析、按授权状态/版本/系统/架构四张分组表、CSV 导出。
  （「按架构」分组表后随 2.49 移除，现为按授权状态/版本/系统三张）
- **API 不变**：`/admin/analytics/summary` 与 `/export` 仍返回 `byFeature`（口径不变：
  指定 `app` 时纯格式名、全量时 `appSlug/格式` 拆桶防混加，含 int64 钳制防御），
  供未来应用专属看板直接复用；后端零改动。（后被 2.45 推翻：byFeature 整体移除）
- **验证**：vite 构建通过，改动组件 script 经 node --check 校验；后端无改动。
- **文档**：`docs/tracking-design.md` §6.1 与演进待办、`docs/api.md` summary 接口描述同步。

### 2.44 📋 应用专属看板（未来计划，未开始）

按应用开发专属看板：展示该应用的自定义功能分布等自有维度（如 z-viewer 的图片格式浏览、
z-ffmpeg 的页面访问 `events`）。数据基础已就绪——自有字段完整存于 `tracking_events.payload`
JSONB；`byFeature` 聚合已随 2.45 整体移除，届时需在 store 层重新实现（Postgres 实现可参考
git 历史中的 `jsonb_each_text(payload->'formats')` 口径：键按应用拆桶防混加、9 位数字钳制），
z-ffmpeg 等其他自有维度需新增对应聚合（`payload->'events'` 等）。

### 2.45 ✅ byFeature 功能使用分布后端整体移除（2026-09-01）

承接 2.43（前端卡片移除）：后端聚合代码一并删除，功能分布前后端均不再存在——

- **store**：`TrackingSummary.ByFeature` 字段删除（API 响应不再含 `byFeature`）；
  Postgres 的 `jsonb_each_text(payload->'formats')` 聚合 SQL 段、Memory 的
  `featureCounts` / `featureFormatValue` / `addFeatureCount` / `maxInt64` 均删除；
  CSV 导出（`/admin/analytics/export`）去掉 byFeature section。
- **测试**：memory 5 个 byFeature 用例、PG 2 个用例（钳制/拆桶）、api 契约字段与断言、
  CSV 断言全部清理；`TestAdminAnalyticsExportSanitizesCells` 保留 licenseStatus/version/
  os/arch 的公式注入转义覆盖（formats 键不再导出）。
- **数据不丢**：`tracking_events.payload` JSONB 中的 `formats` 等自有字段原样保留，
  未来应用专属看板（2.44）重新实现聚合即可。
- **验证**：`rg` 确认前后端无残留引用；`go test -count=1 ./...` 全绿。

### 2.46 ✅ 文档代号统一：全库抹除旧产品标识痕迹（2026-09-01）

产品标识定稿为 `z-viewer` / `z-ffmpeg` 后，部分文档残留旧代号或「新代号（原旧代号）」式备注，
冗余且易误读。本次清理后，全库文档一律只使用新代号：

- **范围**：README.md、CONTEXT.md、`docs/`（tracking-design、project-status、consensus、
  api-for-app/soft-candy-integration-guide、llm-next-backlog/spec、adr/0003）与 `.scratch/`
  相关 spec；客户端仓库引用统一为 `z-viewer` / `z-viewer-release` / `z-ffmpeg`
  （与 GitHub 仓库现名一致）。
- **改写**：「原 xxx」类备注全部删除；涉及改名历史叙事的段落（2.42 背景、ADR-0003 动因）
  改为通用表述「产品标识变更（如直接改库）」；已删除的专用组件在文档中的旧称统一改称
  「按 slug 注册的专用组件」；埋点接入 spec 工作目录重命名为 `.scratch/z-ffmpeg-analytics-session/`
  （2.34 引用同步）。
- **验证**：`rg` 全仓库（除 .git）按旧代号模式检索零匹配；抽样改写段落语义通顺。

### 2.47 ✅ 支持发布免费软件（新增产品价格允许为 0，2026-09-02）

- **背景与需求**：此前系统强制 `price > 0`（`adminAppReq.validate()` 校验 `a.Price <= 0` 拒绝；前端输入框限定 `min="0.01"`），导致管理端无法录入和上架完全免费的软件工具。
- **改动与防护**：
  - **后端校验放开**：`internal/api/admin.go` 将校验规则改为 `a.Price < 0`（`价格不能小于 0`），允许 `price == 0`；
  - **订单与支付防护**：`internal/api/api.go` 的 `createOrder` 增加拦截，若产品价格 `app.Price <= 0`，直接返回 422 `FREE_APP`（“该产品为免费软件，无需下单购买”），防止 0 元订单打入第三方支付网关；
  - **管理端体验**：`AdminApps.vue` 表单输入框下限调至 `min="0"`，标注 `(元，0 为免费)`；列表价格列若为 0 明确显示为「免费」；
  - **前台展示与购买页联动**：
    - `ProductDetail.vue`：详情页底部「已是用户？获取完整授权 →」文字链增加 `v-if="product.price > 0"`，免费软件不渲染购买入口；
    - `BuyPage.vue`：若访问免费产品，摘要展示「免费」与「免费软件 · 开箱即用」，隐藏购买表单并展示友好说明卡片与直接下载按钮；
  - **测试覆盖**：`internal/api/free_app_test.go` 覆盖创建 0 元产品成功、更新为 0 元成功、负价格拦截、免费产品下单拦截 422 `FREE_APP`。
- **文档**：同步更新 `docs/api.md`（补充 `FREE_APP` 错误码与价格语义）、`.scratch/free-software-support/spec.md`。
- **验证**：`go test -v ./...` 全通，`npm run build` 前端构建成功。

### 2.48 ✅ 全局下拉框状态持久化（刷新不重置为默认，2026-09-02）

- **背景与需求**：版本发布页「通道」与「下载源」等下拉框刷新后变回默认值，排查全仓共 12 处 `<select>` 下拉框，用户刷新或回退后容易丢失选择。
- **技术实现**：
  - 新建通用 Composable `web/src/composables/useParamSync.js`，按 `URL query > localStorage > defaultValue` 优先级初始化，并在变更时使用 `router.replace` 写入 URL query 与 localStorage（默认值移除 query，保持 URL 简洁且不产生浏览器历史压栈）；
  - `AdminVersions.vue`：通道 (`channel`)、下载源 (`sourceType`)、平台 (`platform`) 均接入 `useParamSync`，刷新页面或提交成功后保留通道与下载源偏好；
  - `AdminOrders.vue`、`AdminAnalyticsOutbox.vue`、`AdminMailOutbox.vue`：状态筛选下拉框接入 `useParamSync`，刷新不丢失过滤状态，切换时自动查询；
  - `AdminLicenses.vue`：设备绑定每页条数 `pageSize` 接入 `useParamSync`；
  - `useAppSlugParam.js`：产品下拉在 `?app=` 基础上补充 `localStorage` 记忆；
  - `AdminAnalytics.vue`：时间范围 `days` 接入 `useParamSync` 补充 localStorage 兜底；
  - `BuyPage.vue`：授权等级下拉框接入 URL `?level=` 与 localStorage 联动，刷新后保持选中等级。
- **文档与验证**：更新 `.scratch/select-dropdown-persistence/spec.md`；`npm run build` 打包成功，`go test ./...` 正常通过。

### 2.49 ✅ 数据看板系统归一化（Windows/Linux/Apple/Android/IOS）与按架构功能整体移除（2026-09-02）

- **背景与需求**：
  - 数据看板「按系统」维度屏蔽具体型号与构建版本，仅保留 5 大主流操作系统分类（`Windows`、`Linux`、`Apple`、`Android`、`IOS`）；
  - 彻底移除前后端按架构区分（`byArch`）的整体功能。
- **改动与实现**：
  - **系统正则归一化**：
    - `internal/store/store.go` 提供统一函数 `NormalizeOS`，采用正则对输入字符串进行大小写不敏感匹配：`IOS`（ios/ipados/iphone/ipad）、`Android`（android）、`Apple`（macos/darwin/apple/osx）、`Windows`（windows/win32/win64/win* 等）、`Linux`（linux 及常见发行版 debian/ubuntu/centos/arch 等），空白及未匹配系统统一归入 `Other`（`unknown` 与 `Other` 合并）；
    - MemoryStore 在 `TrackingSummary` 中使用 `NormalizeOS` 分组统计；PostgresStore 使用 SQL `CASE WHEN ... ~* ...` 进行同口径正则归一化后聚合（PostgreSQL POSIX 正则使用 `\y` 单词边界，修复原 `\b` 被解析为退格符 ASCII 8 导致所有 Windows 客户端被误识别为 `Other` 的问题）；
  - **按架构功能全量移除**：
    - 前端 `AdminAnalytics.vue` 移除「按架构」表格卡片；
    - `TrackingSummary` 模型删除 `ByArch` 字段；
    - MemoryStore / PostgresStore 删除架构分组逻辑；
    - `adminAnalyticsExport` CSV 导出移除 `byArch` 分组；
    - `docs/api.md`、`docs/tracking-design.md` 契约文档同步更新。
- **验证**：新增 `os_normalize_test.go` 覆盖各种系统命名与异常分支；`postgres_test.go` 增加真实 PG 查询断言（`Windows` 与 `Apple`）；`go test ./...` 与 PG 集成测试全通，`npm run build` 构建成功。

### 2.50 ✅ scripts 脚本索引文档（2026-09-02）

- 排查确认 `scripts/` 下 7 个脚本/目录职责独立、无冗余（共 403 行），决策保持现状不删减：
  `dev.ps1`（开发启停）、`ci-check.ps1`（本地 CI）、`e2e-admin.ps1`（管理端全流程 e2e）、
  `smoke-public.ps1`（公开侧冒烟）、`mailtest/`（SMTP 实测）、`totcp/`（TOTP 动态码，e2e 脚本内部依赖）、
  `deploy/`（生产部署模板）
- 新增 `scripts/README.md`：每个脚本的用途、用法、前置条件、依赖关系（totcp 密钥与
  `.env.dev` 的 `ADMIN_TOTP_SECRET` 需一致、e2e/smoke 需后端在跑）与典型流程
- 根 README「实用脚本」表补一行指向 `scripts/README.md`
- 需求与决策记录见 `.scratch/scripts-index/spec.md`

### 2.51 ✅ 清理历史遗留的库结构死对象（2026-09-02）

排查确认 dev 库存在两个服务端零读写的演进遗留对象，全部清除：

- **`license_devices` 表**（含 `license_devices_id_seq`）：早期产品级设备绑定设计的
  手工建库痕迹（字段还叫 `machine_id`），设备绑定实际唯一存储为 `activations`
  （`UNIQUE (cdk_id, device_id)`）；0 行数据、无视图/外键依赖，`DROP TABLE` 清除；
- **`apps.license_public_key` / `apps.license_private_key` 列**：早期产品级密钥设计
  遗留，密钥已收敛到 `app_license_levels` 每等级一对（Ed25519，签发/离线验签见
  `internal/license`）；git 全历史（`git log -S`）确认两列名从未进入代码与 schema，
  库内全为空值，`DROP COLUMN` 清除；
- `sql/schema.sql` 迁移段补 `DROP COLUMN IF EXISTS` 语句（幂等），防止其他历史库
  （如生产）带着同样死列运行；
- **验证**：删除后 dev 库 10 张表与 `schema.sql` 定义一一对应；迁移语句在已清理的
  dev 库重放不报错；`apps` 残留 13 列与代码模型一致；`license_devices` 与产品级
  密钥列均为服务端零读写，无代码改动，纯数据库/迁移维护。

### 2.52 ✅ 产品创建默认激活设备数 2 → 3（2026-09-02）

- **后端**：`internal/api/admin.go` 创建产品缺省值（`adminAppReq` 校验兜底）与
  `toStoreApp` 写入兜底 `2 → 3`；显式传值行为不变（1~100 校验不变）；
- **Schema**：`sql/schema.sql` 的 `apps.activation_limit` 列 DEFAULT `2 → 3`，迁移段补
  `ALTER COLUMN activation_limit SET DEFAULT 3`（幂等，存量库列默认同步更新）；
- **前端**：`AdminApps.vue` 新增产品表单默认 `activationLimit: 3`；`BuyPage.vue` /
  `OrderResult.vue` 的展示 fallback `|| 2 → || 3`（与后端新默认一致）；
- **文档**：`docs/consensus.md`（共识默认设备数）、`docs/api.md`（字段说明）、
  `docs/project-status.md`（1.x 概览）同步「默认 3」；
- **说明**：仅改"创建时默认"，存量产品与已发 CDK 的 `max_devices` 不受影响
  （快照语义，见 2.53 下单快照）；cdks.max_devices 发卡时仍显式跟随产品限额快照。

### 2.53 ✅ 激活码设备数运营三件套（2026-09-02）

落实 2.52 前后讨论定性的三项改进（快照语义保留，补齐运营能力与发卡窗口）：

- **单卡调整**：`store.UpdateCDKMaxDevices`（Postgres/Memory 双实现，已拉黑卡拒绝）+
  `PUT /admin/apps/:slug/cdks/:code/max-devices`（1-100 校验）；管理端「设备绑定」页
  查询到激活码后可内联调整；服务端 `log.Printf` 记审计（code / 旧值 → 新值）；
- **下单快照**：`orders` 加 `activation_limit` 列（`NOT NULL DEFAULT 0`，0=存量单无快照，
  幂等迁移），`CreateOrder` 落库快照；订单读路径改为
  `COALESCE(c.max_devices, NULLIF(o.activation_limit, 0), a.activation_limit)`
  ——卡值 > 下单快照 > 产品级实时值：正常发卡用快照堵住"下单→发卡"窗口内产品限额
  被改导致卡与购买页展示不一致；补发继承管理员调整过的旧卡值；存量单保持旧行为；
- **批量同步**：`store.SyncCDKMaxDevicesByApp`（只动未作废卡，返回影响行数）+
  `POST /admin/apps/:slug/cdks/sync-max-devices`（body 缺省用产品当前限额）；
  管理端「设备绑定」页标题旁按钮，双 confirm 显式发起，不做自动联动（不侵犯已购权益）；
- **顺带**：补发兜底 `maxUses <= 0 → 2` 改为 3（2.52 遗漏点）；
- **验证**：`TestPGOrderActivationLimitSnapshot`（PG 集成：快照三场景优先级）、
  `TestAdminCDKMaxDevices`（单卡调整/校验拒绝/拉黑拒绝/批量同步）全绿；
  `go test ./...` 全绿、`npm run build` 成功、dev 库迁移生效。

### 2.54–2.58 ✅ 激活码设备数运营 UI 打磨（2026-09-02）

2.53 的两个运营入口经四轮迭代后的最终形态（中间过程见 git log 2.54–2.58，不赘述）：

- **单卡调整行内编辑**（AdminLicenses「设备绑定」页）：查询激活码后，「已用：n / x」
  的分母是可编辑输入框（34px 高 / 72px 宽，与「每页 N 条」下拉框同规格），行尾 34px
  小号 `btn-primary`「保存」；值未改动或越界（非 1-100 整数）时禁用；作废卡不可编辑；
- **全局同步移至产品编辑页**（AdminApps）：批量同步的对象是产品下全部激活码，入口从
  激活码页标题栏（已连带清理 `doSyncLimit` 旧实现与死样式）迁到编辑表单
  「单个激活码可用次数」行（`.limit-row` 三列 grid）：输入框第一列，橙色
  （Apple `#ff9500`）胶囊按钮「全局同步」第二列左对齐、底部与输入框对齐；
  仅编辑态显示，取表单当前值 + confirm 确认；激活码页标题行恢复纯 `<h2>`；
- **表单网格三列对齐**（AdminApps）：`.grid` 固定 `repeat(3, 1fr)`（≤720px 回落
  单列）；修复 checkbox 被全局 input padding 顶偏的问题，勾选框左缘与输入框对齐；
- **验证**：`npm run build` 成功。

### 2.59 ✅ 迭代冗余清理（2026-09-02）

- AdminLicenses：移除行内编辑遗留的单子节点包裹 span，`v-if` 直接挂「保存」按钮；
- AdminApps：删除 `.link-btn.as-btn` 与基础 `.link-btn` 重复的 `cursor: pointer` 规则
  （改动前遗留）；
- 本文档：2.54–2.58 五个小节合并为上方的单一小节，只保留最终状态；
- **验证**：`npm run build` 成功。

### 2.60 ✅ 全库文档一致性审计与失效内容清理（2026-09-02）

对全部文档（project-status / consensus / CONTEXT / api / tracking-design /
frontend-design / llm-next-backlog / .scratch）做一次对照代码的通读审计：

- **project-status.md**：为 9 处「后文推翻前文但前文无标注」的 changelog 表述补上
  「后随 2.xx」指针（2.7 z-viewer 专用组件废弃、2.18 未做清单、2.19 memory 队列、
  2.22 byArch/byFeature、2.24/2.25 聚合修复随 2.45 失效、2.29/2.42/2.43 byFeature 口径）；
  修正 2.52/2.53 误引「2.51 讨论」的交叉引用（该讨论未成文，改为指向 2.53 下单快照）；
  概览联系邮箱补 `VITE_SUPPORT_EMAIL` 口径、2.41 客户端侧未做项补归属说明、
  4.5 的 byFeature 措辞改为应用专属看板口径；
- **consensus.md**：补 2.47（免费软件）与 2.52/2.53（默认 3 + 设备数快照语义）两条修订行；
- **CONTEXT.md**：术语表与核心流补齐 level 回落、免费软件、订单/激活码设备数快照、
  埋点 outbox 等 2.41–2.53 引入的概念；
- **tracking-design.md**：看板分组描述移除已删的「架构」维度（补 2.49 移除说明）；
- **api.md**：订单/产品示例 `activationLimit` 2 → 3；**frontend-design.md**：草图
  「2 台设备」→ 3，删除无代码对应的「卡片网格区 1024px」；
- **llm-next-backlog/spec.md**：头部更新日期 2026-08-30 → 2026-09-02；
- **.scratch/z-ffmpeg-analytics-session**：补「方案已被 2.42 统一 Session 取代」后记；
- **顺带代码口径修正**：支付回调结算的设备数兜底 `maxUses = 2 → 3`（与 2.52/2.53
  「默认 3」一致，2.53 只改了补发兜底的同类遗漏点）；`sql/schema.sql` 的
  `cdks.max_devices` 列注释更新并补 `SET DEFAULT 3` 幂等迁移（发卡始终显式传值，
  DEFAULT 仅为兜底）；
- **验证**：`go build` / `go test ./...` 全绿。

## 3. 当前本地运行方式

**一键脚本**（推荐）：

```bash
pwsh scripts/dev.ps1         # 启动：PostgreSQL(Docker) + Go 后端(:8080) + 前端(:5173)
pwsh scripts/dev.ps1 -Stop   # 停止全部（数据卷保留，下次启动数据仍在）
```

脚本自动完成：环境检查（docker/go/node、端口占用预检）→ 拉起容器并等 healthy →
先 `go build -o .dev/backend.exe .` 再启动该二进制 → 首次自动 `npm install` → 启动 vite → HTTP 探测就绪。
日志在 `.dev/`（backend.log / web.log），进程 PID 记录在同目录供 `-Stop` 清除。

手动启动（等价操作）：

```powershell
# 生产：复制模板并填写
Copy-Item .env.example .env.release

# 本地开发：无 .env.dev 时手工创建（.env.example 是 release 模板，不要直接用于 dev）
@'
APP_ENV=dev
PORT=8080
SITE_BASE_URL=http://localhost:5173
STORE_DRIVER=postgres
POSTGRES_DB=softcandy
POSTGRES_USER=softcandy
POSTGRES_PASSWORD=softcandy_dev_password
DATABASE_URL=postgres://softcandy:softcandy_dev_password@localhost:5432/softcandy?sslmode=disable
PAYMENT_PROVIDER=mock
MAIL_PROVIDER=console
ADMIN_PASSWORD=devpassword
ADMIN_TOTP_ENABLED=false
ADMIN_TOTP_SECRET=JBSWY3DPEHPK3PXP
ADMIN_JWT_SECRET=dev-jwt-secret
'@ | Set-Content .env.dev

# dev：自动加载 .env.dev
docker compose --env-file .env.dev up -d      # PostgreSQL :5432
cd web; npm install; npm run dev              # 前端 :5173（/api 代理到 :8080）
$env:APP_ENV='dev'
go build -o .dev/backend.exe .
./.dev/backend.exe                            # :8080

# release：先填写 .env.release，再自动加载
# 如用 Docker PostgreSQL：docker compose --env-file .env.release up -d
$env:APP_ENV='release'
go build -o .dev/backend.exe .
./.dev/backend.exe
```

管理后台登录：`/admin/login`，密码 `devpassword`；TOTP 按 `ADMIN_TOTP_ENABLED` 决定，release 默认开启
（绑定器录入 `otpauth://totp/软糖铺:admin?secret=JBSWY3DPEHPK3PXP&issuer=软糖铺&digits=6&period=30`，
或 `go run ./scripts/totcp JBSWY3DPEHPK3PXP`；`ADMIN_TOTP_ENABLED=false` 时仅密码登录）。

## 4. 规划中工作（未完成）

### 4.1 ✅ 客户端接入激活系统（首个 demo 已完成）

看图王 z-viewer 已作为**首个客户端**完成激活 / 续验 / 注销接入与实测（见 2.16）：
应用公钥已配置进客户端、激活请求带 `code + deviceId + level + email`、本地 JWT 离线验签 +
启动在线续验、旧令牌（无 email claim）重新激活路径均已落地。此前的接入清单对 z-viewer 全部完成；
**v0.5.2 已于 2026-08-30 正式发布**（见 2.32）。
其余产品（速记鸭、剪贴侠）客户端尚未开发，接入随真实产品一并推进（见 4.3）。

### 4.2 第三方服务真实接入

| 事项 | 说明 |
|---|---|
| 虎皮椒商户号 | 下单参数、回调验签、退款接口均按公开文档编写，须小额订单实测后切换 `PAYMENT_PROVIDER=hupijiao` |
| 腾讯 QQ 邮箱 SMTP | ✅ 已实测 | `MAIL_PROVIDER=smtp` + `SMTP_USER`/`SMTP_PASS`（授权码，非登录密码）已配置并实测通过（`go run ./scripts/mailtest <收件邮箱>`，成功送达收件箱，2026-08-25 前）；实现含 10s 超时与 RFC 2047 中文主题编码 |
| OSS + CDN 直传 | 安装包上传已支持 local / OSS REST 签名并接入后台表单（见 2.22）；真实 bucket / AccessKey / CDN 域名实测待人工提供 |
| 占位信息替换 | 支持邮箱/ICP 已改为构建期 `VITE_SUPPORT_EMAIL` / `VITE_ICP_NO` 覆盖（见 `web/src/config.js`）；真实邮箱、备案号、截图与下载地址仍待人工提供 |

### 4.3 真实产品

- **看图王 z-viewer**：✅ **已发布 v0.5.2**（2026-08-30：NSIS 安装包、文件关联、自动更新
  （走自有 GitHub Releases 通道）均已落地，见 2.32；仓库 `Z:\rust_workplace\z-viewer`）；
  soft-candy 激活 + 埋点接入早已完成（见 2.16）。后续版本迭代按发布流程滚动更新
- 速记鸭、剪贴侠：目前仅有种子数据描述，wails 桌面应用本体尚未开发
- 需产出安装包、真实截图、版本号，并接入激活系统

### 4.4 生产部署（共识第 5 节）

- 已备案域名 + Nginx 反代 + acme 自动 HTTPS
- PostgreSQL 系统服务（配置 `timezone='Asia/Shanghai'`，与全项目北京时间口径一致，见 2.35）、systemd 托管
- Go 服务 systemd 单元建议加 `Environment=TZ=Asia/Shanghai`（main.go 已强制北京时间，双保险）
- 环境变量固化（管理员凭据、JWT 密钥、支付与 SMTP 凭据）
- 单二进制构建流水线：`cd web && npm run build` → `go build`

### 4.5 应用埋点（接口 + 落库 + 看板 + 鉴权限流 + 失败重试队列已完成，后续演进见 tracking-design.md 6.1）

- 设计稿：`docs/tracking-design.md`
- 已完成：`/api/v1/apps/:slug/analytics` 路由、`internal/analytics` 组件注册表、
  首个客户端（看图王）会话统计真实上报（见 2.16）、canonical event 落库 `tracking_events` +
  管理端数据看板（见 2.18）、per-app token 埋点鉴权与频率限制（见 2.19）、
  落库失败重试队列 analytics_outbox（见 2.27）、按日留存分析（见 2.30）、
  第二个接入方 z-ffmpeg 走通用 Session 组件落库（见 2.34）、
  全应用统一 Session 组件（slug 改名免疫，见 2.42）
- 未完成：~~更丰富看板维度（留存分析）~~（已随 2.30 完成：cohort = 设备首次活跃日的每日留存表）；
  ~~Web/Wails SDK、外部平台导出~~（已明确不做，
  见 4.7：客户端直接按接入指南埋点章节上报，埋点仅服务本店看板）；
  z-ffmpeg 自有字段（events 页面访问 / presets 等）进看板暂不做（原 byFeature 机制已随 2.45 移除，
  数据保留在 payload JSONB 中按需可查，应用专属看板口径见 2.44）；
  功能使用分布已前后端整体移除（见 2.43 / 2.45），应用专属看板列入未来计划（见 2.44，未开始）

### ~~4.6 仓库收尾与质量项（2026-08-17 排查成文，计划待审阅）~~

已于 2026-08-22 全部完成并超出计划范围（另修复 vite `/uploads` 代理缺失与首页卡片空 `href`），
完成记录见 2.12 与 `.scratch/repo-quality-pass/spec.md`。

### 4.7 明确不做（MVP 后重估）

| 项目 | 重估条件 |
|---|---|
| 开放平台（商户入驻/分成） | 有稳定流水后 |
| macOS 版 | 采购 Apple Developer 证书后 |
| 多规格定价 / 优惠码 | 用户增长后数据驱动 |
| 7 天无理由退货 | 虚拟商品，人工特殊退款已覆盖 |
| 商店桌面客户端（wails 打包前台） | 架构预留，不进 MVP |
| 代码签名 | 证书采购后，消除 SmartScreen 警告 |
| Web/Wails 埋点 SDK | 客户端按 `docs/api-for-app/soft-candy-integration-guide.md` 埋点章节协议直接 HTTP 上报（z-viewer 已按此接入），不再封装 SDK |
| 外部平台 / Webhook 埋点投递（外部 Sink） | 埋点仅服务本店管理看板（`tracking_events` + 看板 + 失败重试队列），无第三方分析诉求 |

### 4.8 大模型下一步候选清单（2026-08-26 A 类已落地）

仓库内可直接闭环的 A 类候选已全部落地（见 2.22），明细与验收口径见
`docs/llm-next-backlog/spec.md`。剩余任务为真实支付/OSS/域名联调，均需人工提供凭据
（z-viewer M5 发布已于 2026-08-30 完成，见 2.32；QQ SMTP 真实授权码实测已于 2026-08-25 前完成，见 4.2）。

## 5. 仓库结构

统一见根 [README.md](../README.md) 的「目录结构」一节，此处不再重复维护。

## 6. 风险备忘

共识第 7 节风险（虎皮椒平台风险、SmartScreen 转化率、个人 SMTP 限额）继续有效；
新增：虎皮椒**退款接口**参数按文档推断，实测前不可用于真实资金操作；
管理端凭据目前以开发值运行，上生产前必须全部替换为环境变量固化的强凭据；
授权等级「停用」仅阻止新激活（activate 返回 403 `LEVEL_DISABLED`），已激活设备续验照常用该等级密钥续签——**有意设计而非遗漏**，语义已写入 `docs/api-for-app/soft-candy-integration-guide.md` 授权激活章节。
