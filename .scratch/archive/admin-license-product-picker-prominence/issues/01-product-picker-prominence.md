# 01 激活授权页产品选择器位置调整

Type: task
Status: resolved
Blocked by:

## 需求

激活授权页的产品标签与下拉选择器不应贴紧页面最右侧，需要从整行右侧向左缩进约 10%。

## 答案

在 `AdminLicenses.vue` 的 `.head-select` 上增加 `margin-right: 10%`，使产品+下拉选择器从右侧往左缩进，右侧保留约 10% 余量。
