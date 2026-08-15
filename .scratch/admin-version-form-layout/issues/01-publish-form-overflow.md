# 01 发布新版本表单溢出面板

Type: task
Status: resolved
Blocked by:

## 需求

管理后台“发布新版本”面板中，版本号、平台、通道合并为一行时，
行内控件宽度超过白色卡片背景，页面出现横向溢出。

## 答案

已修复 `AdminVersions.vue`：

- 三列网格改为 `repeat(3, minmax(0, 1fr))`
- 表单控件设置 `width: 100%` 和 `min-width: 0`
- ≤720px 视口下自动切换为单列

前端 `npm run build` 通过。
