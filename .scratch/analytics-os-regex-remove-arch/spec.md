# 数据看板系统分类正则归一化与按架构功能整体移除 ✅

> 状态：已实现
> 更新日期：2026-09-02

## 需求描述

1. **按系统分类正则归一化**：在数据看板页面，按操作系统维度只需知道 `Windows` / `Linux` / `Apple` / `Android` / `IOS` 5 大类，不需要知道具体型号与子版本号（如 `Windows 11 Pro (build 26100)`、`Ubuntu 22.04`、`macOS 14.5` 等）。
2. **按架构区分整体功能移除**：前后端全量删除按架构区分（`byArch`）的整体功能。

## 实现明细

### 1. 系统分类正则归一化

- **归一化规则**（Go 函数 `NormalizeOS` 与 PostgreSQL 聚合 SQL CASE 保持严格一致）：
  - `IOS`: 匹配 `(?i)\b(ios|ipados|iphone|ipad)`
  - `Android`: 匹配 `(?i)\bandroid`（含 `Android 14`、`Android14`、`android-arm64` 等）
  - `Apple`: 匹配 `(?i)\b(macos|darwin|apple|osx|macintosh)\b|\bos[\s\-_]?x\b|\bmac[\s\-_/]?os|\bmac\b`（含 `macOS`、`OS X`、`OSX`、`Darwin`、`Apple Mac` 等）
  - `Windows`: 匹配 `(?i)\b(windows|win32|win64|win10|win11|win7|win8|win)\b|\bwin[\s\-_]?(32|64|\d+|x86|x64|arm64)`（含 `Windows 10/11`、`Win10`、`win-x64`、`win_x64`、`win32` 等）
  - `Linux`: 匹配 `(?i)linux|\b(ubuntu|debian|fedora|arch|centos|redhat|rhel|mint|gentoo|suse|opensuse|manjaro|alpine|deepin|kylin|uos|openeuler|rocky|alma|kali|nixos)\b`（含 `Linux`、`Ubuntu`、`CentOS`、`Deepin`、`统信UOS`、`麒麟Kylin`、`openEuler`、`AlmaLinux` 等主流发行版）
  - 缺省/空白/未匹配其他系统: 统一归入 `Other`（`unknown` 与 `Other` 合并）
- **实现位置**：
  - `internal/store/store.go`：新增公共函数 `NormalizeOS(raw string) string` 及编译后的正则表达式（支持 `win-x64`/`win_x64`/`win32`/`win64`/`windows` 等各种变体）；
  - `internal/store/memory.go`：`TrackingSummary` 中 `ByOS` 聚合使用 `NormalizeOS(e.OS)` 计数；
  - `internal/store/postgres.go`：`TrackingSummary` 中使用 SQL `CASE WHEN ... ~* ...` 对 `os` 字段正则归一化后执行 `GROUP BY 1 ORDER BY 2 DESC`。**注意**：PostgreSQL POSIX 正则表达式的单词边界为 `\y`（`\b` 在 PG 正则中为退格符 ASCII 8，误用会导致任何正常系统名均匹配失败退化为 `Other`），已统一使用 `\y` 单词边界。

### 2. 按架构区分（byArch）全量移除

- **前端**：
  - `web/src/views/admin/AdminAnalytics.vue`：删除「按架构」的 `<div class="table-card">` 表格，其余表格网格自动平铺适配。
- **后端模型与聚合**：
  - `internal/store/store.go`：从 `TrackingSummary` 结构体中彻底移除 `ByArch []CountBy` 字段；
  - `internal/store/memory.go`：删除 `sum.ByArch = countBy(...)`；
  - `internal/store/postgres.go`：删除 `sum.ByArch = group("arch")`。
- **导出与契约**：
  - `internal/api/admin_analytics_export.go`：从 CSV 导出循环中删除 `{"byArch", summary.ByArch}`；
  - `docs/api.md` & `docs/tracking-design.md`：文档中同步移除 `byArch` 契约声明，补充 `byOS` 归一化说明。
- **测试用例**：
  - `internal/store/os_normalize_test.go`：新增归一化专项单元测试，覆盖 5 大系统各种命名、版本后缀与异常情况（含 `Windows 10 (19045)`、`win-x64`、`win_x64`、`win32` 等）；
  - `internal/store/postgres_test.go`：在 `TestPGTrackingEvents` 中严格断言归一化后的 `ByOS` 分组键（`Windows` 与 `Apple`）及数量，确保 PostgreSQL 真实 SQL 执行结果与 Go `NormalizeOS` 严格一致；
  - `internal/api/admin_analytics_test.go`：更新 summary 响应结构体断言，确认不再包含 `byArch`，更新 CSV 导出断言。

## 验证结果

- `go test -v ./internal/store/ -run TestNormalizeOS`：通过（覆盖 Windows/Linux/Apple/Android/IOS/空白/Other 全分支）。
- `SC_TEST_DATABASE_URL=... go test -v ./internal/store -run TestPGTrackingEvents`：PostgreSQL 真实执行通过，正确识别 `Windows`。
- `go test ./...`：全仓通过。
- `cd web && npm run build`：编译打包通过。
