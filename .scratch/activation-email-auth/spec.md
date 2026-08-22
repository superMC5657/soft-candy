# 激活码 + 邮箱双凭证鉴权 ✅

> 状态：已实现（含 code-review 修复，见 `code-review.md`）
> 更新日期：2026-08-17

## 需求

当前产品激活码鉴权只校验激活码本身（`code + deviceId`），激活码一旦泄露或转卖，拿到 code 的人即可绑定新设备激活，无法区分持有者是否为购买者。需要把订单购买邮箱（`orders.email`）拉进鉴权：

- **激活**：客户端提交 `code + deviceId + email`，邮箱必须与激活码所属订单的购买邮箱一致，否则拒绝；
- **续验**：客户端提交 `deviceId + license + email`，令牌内邮箱必须与请求邮箱一致；旧版无邮箱令牌一律拒绝；
- 所有激活一律强制邮箱校验（含已绑定设备的重复激活）；
- 不支持激活码转赠（用户已确认可接受）。

## 已完成

- `CDK` 结构体新增 `Email` 字段；`GetCDKByCode`（Postgres + Memory）JOIN orders 带出 `o.email`，无需建表/迁移
- 激活接口 `POST /api/v1/apps/:slug/activate`：`email` 必填，邮箱格式校验（复用 `emailRe`），与订单购买邮箱大小写不敏感匹配，不匹配返回 `403 EMAIL_MISMATCH`「激活码与邮箱不匹配」
- 续验接口 `POST /api/v1/apps/:slug/verify`：`email` 必填，`claims.Email` 非空且与请求邮箱一致（`strings.EqualFold`），否则 `403 EMAIL_MISMATCH`
- Ed25519 JWT `Claims` 新增 `Email` 字段（规范化小写写入），`signLicense` 签发时携带
- 注销激活 `POST /api/v1/apps/:slug/deactivate`：客户端提交 `code + deviceId + email`，邮箱与订单购买邮箱匹配后解绑设备并释放可用次数；幂等返回 `200 { "unbound": true }`；解绑后该设备旧令牌在线续验被拒（`401 DEVICE_NOT_ACTIVATED`）
- 管理后台 `GET /api/v1/admin/apps/:slug/activations` 的 cdk 信息带出订单邮箱，便于客服核对
- 测试覆盖：邮箱匹配激活成功且 claims 内嵌邮箱 / 不匹配 403 / 大小写与空格规范化匹配 / 重复激活强制校验 / 第二台设备超限 / verify 匹配与不匹配 / 旧令牌拒绝 / deactivate 邮箱不匹配 403 / 正确双凭证解绑成功 / 解绑后重新激活 / 幂等重复解绑 / 解绑释放次数后新设备可激活
- 客户端接入文档 `docs/api-for-app/client-license.md`（激活 / 验证 / 注销激活纯接口文档，含错误码表、离线验签与接入流程；2026-08-22 随 docs 重组由 `docs/client-license.md` 迁入并修正此处引用）
- **退款拉黑**：退款后激活码进入黑名单——`cdks` 表新增 `revoked_at`（拉黑时间）+ `revoke_reason`（`refund`=退款拉黑 / `replace`=补发换码，schema.sql 幂等 ALTER 迁移）；管理后台 activations 展示黑名单信息；被拉黑激活码激活被拒（`422 CDK_UNAVAILABLE`）、已激活设备在线续验被拒（`401 CDK_REVOKED`）；黑名单不可解除（用户确认）；测试覆盖退款拉黑/补发换码/拦截行为
- `docs/api.md` 4.2 / 4.3 / 4.4 节同步更新
- **Code Review 修复（2026-08-16，详见 `code-review.md`）** ✅：
  - 退款/补发作废时同步解绑该订单全部设备绑定（`RevokeCDKsByOrder` 语义扩展，Postgres 单事务 UPDATE+DELETE；补全共识「作废 CDK + 解绑设备」串联）
  - verify 调整为**先 Ed25519 验签再比对邮箱**，避免凭 403/401 差异探测伪造令牌 claim
  - deactivate 拒绝已拉黑/非 paid 的激活码（`422 CDK_UNAVAILABLE`，与「黑名单不可解除」语义对齐）
  - `TestDeactivateLicense` 补上此前缺失的「解绑后旧令牌续验 401 DEVICE_NOT_ACTIVATED」断言
  - 重构：抽取 `requireCDKCode` / `requireDeviceID` / `requireEmail` / `cdkOwnedBy` helper；新增 `store.RevokeReason` 类型与常量；请求结构体共有字段收敛为 `licenseIdentity`；测试脚手架收敛为 `setupLicenseFixture` / `enableAdminAuth`
- **线上 Bug 修复（2026-08-17）** ✅：未拉黑激活码在线续验（检查更新前置的 verify）报 500——`can't scan into dest[8] (col: revoke_reason): cannot scan NULL into *string`。原因：`revoke_reason` 列可空（无 NOT NULL DEFAULT，未拉黑的码该列为 NULL），而 `GetCDKByCode` 直接扫进 `CDK.RevokeReason string`。修复：`GetCDKByCode` SELECT 改为 `COALESCE(c.revoke_reason, '')`（与 `GetOrderByNo`/`ListOrders` 既有惯例一致）；MemoryStore 不走数据库扫描所以测试未暴露此问题

## 未完成

- 客户端应用需升级：激活与续验请求带上购买邮箱，注销激活调用 `POST /apps/:slug/deactivate`（提交 code + deviceId + email）；旧令牌首次续验会被拒绝，用户需用购买邮箱重新激活一次（服务端无需迁移数据）
- 存量已激活设备无感迁移不适用（按用户决策采用最严格模式，所有激活一律强制邮箱）
