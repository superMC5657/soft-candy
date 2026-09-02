# 邮件 SMTP 接入（实测就绪）✅

> 状态：代码完成（加固 + 实测工具），**真实授权码实测已通过（成功送达收件箱，2026-08-25 前用户侧实测确认）**
> 更新日期：2026-08-26

## 需求

共识第 5 节：MVP 用 QQ SMTP 发送邮件（CDK 发卡「页面展示 + 邮件双送达」、补发、退款通知），默认 console 打印供本地联调，日后可切阿里云邮件推送。

探索发现 SMTP 骨架（`Sender` 抽象 / `SMTPSender` / 6 个 SMTP 环境变量 / `main.go` smtp-console 切换 / `.env.example`）此前已全部就绪，本特性补齐**实测前的可用性缺口**：

1. `smtp.SendMail` 无超时——发邮件在支付回调路径是同步调用（`api.go` 发卡邮件），网络故障会无限阻塞回调；
2. 中文 Subject 未做 RFC 2047 编码，主题显示依赖客户端容错；
3. 实测只能走全链路下单，缺一条命令的连通性验证工具。

## 已完成 ✅

- `internal/mail/smtp.go` 重写：手工 SMTP 会话（DialContext 10s 连接超时 + 整会话 SetDeadline），最坏 10 秒报错；STARTTLS 按服务端扩展自动升级（`tls.Config{ServerName}` 校验证书）；逐阶段错误包裹（连接 / 握手 / STARTTLS / 认证 / MAIL / RCPT / DATA / 提交），认证失败明确提示「检查授权码」
- `buildMessage` 纯函数：RFC 5322 报文，Subject `mime.QEncoding`（RFC 2047）编码中文主题；`Sender` 接口与全部调用点零改动
- 测试 `internal/mail/smtp_test.go`：buildMessage 单测（头齐全 / RFC 2047 / CRLF / body 完整）+ 最小假 SMTP 服务器集成测试（EHLO/AUTH/MAIL/RCPT/DATA/QUIT 完整明文对话与投递内容）
- `scripts/mailtest`：`go run ./scripts/mailtest <收件邮箱>`，按 `.env` 配置发测试邮件；未配置时打印指引；打印 host/user（密码脱敏）
- `.env.example` SMTP_PASS 补注释（授权码 ≠ 登录密码 + mailtest 用法）
- **QUIT 语义修正（2026-08-22 code review）**：`w.Close()` 成功即邮件已被服务端接受，其后
  QUIT 失败只忽略不再报错——原先 `return client.Quit()` 会把已送达邮件表现为发送失败，
  调用方（支付回调发卡）重试即重复发信；新增「假服务器 DATA 接受后直接断开」集成测试覆盖
- **真实授权码实测（2026-08-25 前用户侧完成）✅**：配置 `MAIL_PROVIDER=smtp` + `SMTP_USER`（QQ 邮箱）/
  `SMTP_PASS`（授权码）后 `go run ./scripts/mailtest <收件邮箱>` 验证通过，**成功送达收件箱**，
  邮件内容与中文主题（RFC 2047）显示正常

## 未完成

- 支付回调异步发信 / 失败重试队列（当前同步发送，超时兜底已消除阻塞风险；量大后再演进。注：持久化失败重试队列已于 2026-08-26 完成，见 `.scratch/mail-persistent-queue/`）
- 阿里云邮件推送（共识「日后可切」，暂不动）
