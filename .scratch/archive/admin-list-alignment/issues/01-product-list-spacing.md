# 01 产品上架页列表间距

Type: task
Status: resolved
Blocked by:

## 需求

产品上架页列表和上方文字距离过近，需和激活授权、版本发布列表对齐。

## 答案

在 `AdminApps.vue` 的 `.table-card` 上增加 `margin-top: 24px`，与其余管理页列表保持一致的起始高度。
