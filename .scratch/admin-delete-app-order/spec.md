# 产品上架与订单删除功能 ✅

> 状态：已实现
> 更新日期：2026-08-25

## 需求

管理后台「产品上架」与「订单」两个列表缺少删除能力，需要补充：

- 产品上架：可以删除已经上架的产品条目
- 订单：可以删除订单条目

## 决策（用户确认）

- **产品删除**：物理删除；已有订单或激活码引用的产品拒绝删除（保留交易审计），提示改用下架
- **订单删除**：未支付订单（`pending` / `expired`）与已退款订单（`refunded`）可删；
  已支付未退款订单保留用于售后与审计
- **补充确认（2026-08-25）**：已退款的订单可以由用户手动删除，删除时连带清理该订单的激活码与设备绑定记录

## 已完成

- Store 接口新增 `DeleteApp(ctx, slug)` 与 `DeleteOrder(ctx, orderNo)`，Postgres + Memory 双实现
  - `DeleteApp`：检查 orders / cdks 引用，有引用返回 `ErrAppHasReferences`；无引用物理删除
    （`app_features` / `app_license_levels` / `app_versions` 级联清理，与 Postgres `ON DELETE CASCADE` 语义一致）
  - `DeleteOrder`：`pending` / `expired` / `refunded` 可删，其余返回 `ErrOrderNotDeletable`；不存在返回 `ErrNotFound`。
    refunded 订单删除时事务内先删 cdks（activations 级联清理）再删订单，Memory 同步清理
    `cdkByCode` / `cdkByOrder` / `activations`，避免孤儿数据
- 管理后台 API：
  - `DELETE /api/v1/admin/apps/{slug}` → 成功 `200`；不存在 `404 APP_NOT_FOUND`；有交易记录 `409 APP_HAS_ORDERS`
  - `DELETE /api/v1/admin/orders/{orderNo}` → 成功 `200`；不存在 `404 ORDER_NOT_FOUND`；状态不允许 `409 ORDER_NOT_DELETABLE`
- 管理后台前端：
  - 产品上架页操作列新增「删除」按钮（confirm 确认、删除中禁用、失败提示）
  - 订单页对 `pending` / `expired` / `refunded` 订单显示「删除」按钮，已支付未退款订单不显示；
    已退款订单删除前二次确认并提示激活码与设备绑定记录将一并删除
- 测试 `TestAdminDeleteApp` / `TestAdminDeleteOrder` 覆盖：删除成功、有引用/有支付拒绝、
  列表更新、404、重复删除、refunded 删除后 cdk 记录清理

## 未完成

- 无（功能按确认语义完整落地）
