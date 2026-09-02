# 全局下拉框状态持久化（刷新不重置为默认） ✅

> 状态：已实现
> 更新日期：2026-09-02

## 需求

用户反馈版本发布页的「通道」与「下载源」下拉框在刷新后变回了默认值。需要全面排查并检索整个项目的所有下拉框（`<select>`），确保用户刷新页面后不要恢复到默认值。

## 全局下拉框排查清单

全仓共检索到 12 处 `<select>` 标签，排查与改造结果如下：

| 文件 | 下拉框 | 选项内容 | 原状态 | 改造方案 |
|---|---|---|---|---|
| `AdminVersions.vue` | 通道 (`channel`) | `stable` / `beta` | 刷新重置为 `stable` | ✅ `useParamSync('channel', 'stable')` 同步 URL 与 localStorage |
| `AdminVersions.vue` | 下载源 (`sourceType`) | `oss_cdn` / `github` | 刷新重置为 `oss_cdn` | ✅ `useParamSync('sourceType', 'oss_cdn')` 同步 URL 与 localStorage |
| `AdminVersions.vue` | 平台 (`platform`) | `windows` | 刷新重置为 `windows` | ✅ `useParamSync('platform', 'windows')` 同步 URL 与 localStorage |
| `AdminVersions.vue` | 产品 (`slug`) | 已录入产品列表 | 已使用 `useAppSlugParam` | ✅ 补充 localStorage 降级兜底 |
| `AdminOrders.vue` | 订单状态 (`filter.status`) | 全部 / `pending` / `paid` / `expired` / `refunded` | 刷新重置为空 | ✅ `useParamSync('status', '')` 同步 URL 与 localStorage，`@change` 自动查询 |
| `AdminAnalyticsOutbox.vue` | 埋点重试状态 (`filter.status`) | 全部 / `pending` / `sent` / `dropped` | 刷新重置为空 | ✅ `useParamSync('status', '')` 同步 URL 与 localStorage，`@change` 自动查询 |
| `AdminMailOutbox.vue` | 邮件队列状态 (`filter.status`) | 全部 / `pending` / `sent` / `dropped` | 刷新重置为空 | ✅ `useParamSync('status', '')` 同步 URL 与 localStorage，`@change` 自动查询 |
| `AdminLicenses.vue` | 分页大小 (`pageSize`) | 10 / 20 / 50 / 100 | 刷新重置为 20 | ✅ `useParamSync('pageSize', 20)` 同步 URL 与 localStorage |
| `AdminLicenses.vue` | 产品 (`slug`) | 已录入产品列表 | 已使用 `useAppSlugParam` | ✅ 补充 localStorage 降级兜底 |
| `AdminAnalytics.vue` | 时间范围 (`days`) | 7 / 14 / 30 | 原仅同步 URL ?days= | ✅ 接入 `useParamSync` 补充 localStorage 兜底 |
| `AdminAnalytics.vue` | 产品 (`slug`) | 全部应用 / 单个产品 | 已使用 `useAppSlugParam` | ✅ 补充 localStorage 降级兜底 |
| `BuyPage.vue` | 授权等级 (`level`) | 各产品已启用等级列表 | 刷新重置为第一个等级 | ✅ 同步 URL `?level=` 与 localStorage，刷新优先读取候选等级 |

## 技术决策

1. **统一封装 Composable `useParamSync`**：
   - 优先级：URL Query 参数 > `localStorage` > `defaultValue`
   - 监听写回：当状态变动时，静默使用 `router.replace` 写入 URL 参数（不产生前进后退历史压栈，避免浏览器后退困难），同时落库 `localStorage`；
   - 过滤默认值：当值为默认值或空时移除 URL query，保持链接简洁；
   - 类型与校验保护：支持 `isNumber` 转换和 `validator` 校验函数，防止非法字符串注入。

2. **升级 `useAppSlugParam`**：
   - 在 URL `?app=` 的基础上，增加 `localStorage` 读取与保存，即使从无 query 的侧边栏直接点击进入也能恢复上一次选中的应用。

## 已完成

- 新建 `web/src/composables/useParamSync.js`，实现 URL query 与 localStorage 统一持久化逻辑；
- 改造 `AdminVersions.vue`：通道 (`channel`)、下载源 (`sourceType`)、平台 (`platform`) 全量持久化；
- 改造 `AdminOrders.vue`：状态筛选持久化，选择后自动触发搜索；
- 改造 `AdminAnalyticsOutbox.vue`：状态筛选持久化，选择后自动触发搜索；
- 改造 `AdminMailOutbox.vue`：状态筛选持久化，选择后自动触发搜索；
- 改造 `AdminLicenses.vue`：设备绑定最近记录每页条数 (`pageSize`) 持久化；
- 改造 `AdminAnalytics.vue`：时间范围 (`days`) 接入 `useParamSync`；
- 改造 `useAppSlugParam.js`：产品下拉补充 `localStorage` 记忆；
- 改造 `BuyPage.vue`：授权等级选择记忆并在 URL `?level=` 与 `localStorage` 双向同步；
- 前端测试通过：`npm run build` 构建成功；全仓 Go 测试 `go test ./...` 正常。

## 未完成

- 无（全仓下拉框已全部完成持久化改造并验证通过）
