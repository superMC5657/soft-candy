# Spec: ✅ scripts 脚本索引（保持现状 + 补 scripts/README.md）

Status: resolved
Feature: scripts-index
Created: 2026-09-02

## 背景

用户日常只用 `dev.ps1`，询问 `scripts/` 下其他脚本是否可以精简。排查确认 7 个
脚本/目录职责独立且总量仅 403 行，无真正冗余；关键依赖约束：

- `e2e-admin.ps1` 第 19 行调用 `go run ./scripts/totcp` 生成登录动态码，
  删 totcp 会弄断 e2e 脚本；其硬编码密钥 `JBSWY3DPEHPK3PXP` 即 `.env.dev`
  的 `ADMIN_TOTP_SECRET`，两处需保持一致。
- `e2e-admin.ps1` 是唯一覆盖「登录→下单→支付→补发→激活→续验→上下架→版本发布→退款」
  全链路的自动化回归；`mailtest` 是 SMTP 送达率实测的唯一工具。
- 根 README「实用脚本」表已引用各脚本，删任何一项需同步改文档。

## 已确认决策（2026-09-02 用户拍板）

保持现状不删减，补一份 `scripts/README.md` 索引让各脚本用途可查
（decision_id: dec-c1093b6aaf09240f）。备选方案「删两个边缘脚本」「冒烟并入 e2e」未采纳。

## 验收标准与结果

- [x] ✅ `scripts/README.md` 存在，覆盖 7 个脚本/目录的用途、用法、前置条件、
      依赖关系与典型流程（内容与源码核对一致）
- [x] ✅ 根 README「实用脚本」表后补一行指向 `scripts/README.md`
- [x] ✅ `docs/project-status.md` 新增 2.50 条目记录本次工作与决策
