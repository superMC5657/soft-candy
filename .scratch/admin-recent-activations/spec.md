# 激活授权页设备绑定：未查询状态显示最近激活并分页 ✅

> 状态：已实现
> 更新日期：2026-08-26

## 需求

激活授权页「设备绑定」在未输入激活码查询的状态下，也能显示该产品最近激活的前 100 条记录；每 N 条做分页，每页条数 N 可设置（10 / 20 / 50 / 100）。

## 已完成

- 后端新增 `GET /api/v1/admin/apps/:slug/recent-activations?limit=100`：按激活时间倒序返回该应用最近激活记录（默认/上限 100 条）
- `store.Store` 新增 `ListRecentActivations`（Postgres 按 slug + activated_at DESC + LIMIT；Memory 过滤排序取前 N 条）
- 前端设备绑定区在未查询状态自动加载最近激活并分页：上一页/下一页 + 每页条数选择（10/20/50/100，默认 20）
- 输入激活码查询仍按原逻辑展示该码的绑定设备；清空输入提交即回到最近激活列表；解绑后按当前模式刷新
- 新增后端测试 `TestAdminListRecentActivations`（倒序、limit、401 鉴权）

## 未完成

无
