# 01 产品上架页编辑面板间距

Type: task
Status: resolved
Blocked by:

## 需求

产品上架页从列表切换到编辑页面后，表单面板和上方文字距离过近，需与原本的页面列表对齐起始高度。

## 答案

在 `AdminApps.vue` 的 `.form-card` 上增加 `margin-top: 24px`，与列表模式 `.table-card` 的顶部间距保持一致。
