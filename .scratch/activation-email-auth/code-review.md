# Code Review：激活码+邮箱双凭证鉴权 & 退款拉黑

> 对比基准：`1fe2d46...HEAD`（commit `385518a` 激活验证重写 + `7dc63f2` 退款功能，15 files，+893/−35）
> 审查日期：2026-08-16，双轴并行子代理审查（Standards / Spec）
> Spec 来源：`.scratch/activation-email-auth/spec.md` + `docs/consensus.md`

## Standards 轴

仓库无成文编码规范（无 CODING_STANDARDS.md / CONTRIBUTING.md / CONTEXT.md / docs/adr/），故无硬违规；以下全部为 Fowler smell baseline 的 judgement call。无 linter 配置，仅 gofmt 由工具强制（已排除）。

### S1 Duplicated Code — `internal/api/license.go` 【🔴】→ ✅ 已修复

邮箱规范化+校验块在 activate / verify / deactivate 三处复制粘贴；deviceId 长度检查 3 处；归属检查（email vs 订单邮箱）2 处；`deactivateLicense` 整体克隆 activate 的校验级联。
**修复**：抽取 `requireCDKCode` / `requireDeviceID` / `requireEmail` / `cdkOwnedBy` helper，三个 handler 复用。

### S2 Primitive Obsession — `internal/store/store.go` `RevokeCDKsByOrder(reason string)` 【🟡】→ ✅ 已修复

「拉黑原因」以裸字符串 `"refund"` / `"replace"` 传递，拼错可编译。
**修复**：新增 `store.RevokeReason` 类型 + `RevokeReasonRefund` / `RevokeReasonReplace` 常量，接口签名收紧。

### S3 Data Clumps — `internal/api/license.go` 请求结构体 【🟡】→ ✅ 已修复

`code/deviceId/email` 在 activate 与 deactivate 两个请求结构体中重复声明、结伴旅行。
**修复**：抽取 `licenseIdentity`（code+deviceId+email）嵌入两个请求结构体；verify 结构不同（license 无 code）保持独立。

### S4 Duplicated Code — 测试脚手架 【🟢】→ ✅ 已修复

`GetAppBySlug → GenerateKeyPair → CreateLicenseLevel → CreateOrder → MarkOrderPaid → CreateCDK → NewServer → Register` 脚手架在测试间重复。
**修复**：抽取 `setupLicenseFixture` / `enableAdminAuth` helper。

## Spec 轴

### P1 退款链缺「解绑设备」环节 【🔴】→ ✅ 已修复

consensus §2 售后规则要求"一键串联：渠道退款 + 作废 CDK + **解绑设备**"，但 `adminRefund` 只调 `RevokeCDKsByOrder`，activations 记录原样保留（后台仍显示已退款 CDK 的绑定设备数）。
**修复**：`RevokeCDKsByOrder` 语义扩展为"作废 + 解绑该订单全部设备绑定"（Postgres 单事务 UPDATE+DELETE；Memory 同步清理 activations）。补发换码（replace）路径同样受益：旧码绑定一并清退。

### P2 `TestDeactivateLicense` 测试声称与实际不符 【🟡】→ ✅ 已修复

spec 承诺"解绑后该设备旧令牌在线续验被拒（401 DEVICE_NOT_ACTIVATED）"，但测试第 3 步跳过 verify 直接重新激活，从未断言 401。
**修复**：捕获预激活令牌，解绑后立即用旧令牌 verify 断言 `401 DEVICE_NOT_ACTIVATED`，再走重新激活流程。

### Q1 verify 中 Email 比对先于签名校验 【🟡】→ ✅ 已修复

`claims.Email` 比对发生在 `license.Verify` 验签之前，攻击者可借 403/401 差异探测伪造令牌的 claim 内容。
**修复**：verify 顺序调整为 解析 → slug/deviceId 匹配 → 取等级 → **Ed25519 验签** → 邮箱比对 → CDK/绑定检查。

### Q2 已拉黑 CDK 仍可被 deactivate 【🟡】→ ✅ 已修复

`deactivateLicense` 不检查 `cdkRecord.Revoked`，与「黑名单不可解除」语义不符。
**修复**：deactivate 在 slug 校验后增加 `Revoked || OrderStatus != "paid"` 检查，返回 `422 CDK_UNAVAILABLE`；测试补充退款后 deactivate 被拒断言。

### 已核实达标项（无需改动）

激活/续验双凭证强制校验、旧令牌（无 email claim）拒绝、大小写/空格规范化、`Claims.Email` 字段、`revoked_at`+`revoke_reason` 幂等 ALTER（`sql/schema.sql`）、refund/replace 语义区分、后台带出黑名单信息、黑名单无解除路径（全库 grep 确认）、拉黑/补发/拦截测试。无实质 scope creep。

## 修复记录

- 2026-08-16：S1-S4 / P1 / P2 / Q1 / Q2 全部修复，`go test ./...` 通过；详见 git log 对应提交。
