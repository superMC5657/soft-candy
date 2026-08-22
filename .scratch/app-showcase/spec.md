# Spec: ✅ 应用展示升级（可选封面 + 功能点配图）

Status: resolved
Feature: app-showcase
Created: 2026-08-16

## 背景

详情页封面为 CSS 自动生成的示意窗口（`AppWindowMock`），功能分区只有纯文字标题，
管理员上架时无法上传真实产品图，展示能力不足。

## 需求

1. 管理员上架/编辑产品时可**选择上传封面图**；未上传则前台保留现有自动生成的示意窗口。
2. 功能点支持**配图**：详情页功能分区从纯文字升级为图文两栏交替布局（无配图的功能点保持纯文字）。
3. 图片存**本地磁盘**（`UPLOAD_DIR`，默认 `uploads/`），数据库只存 URL；未来迁 OSS 只改 URL 指向。

## 明确不做（用户确认）

- 截图画廊 + 灯箱
- 详情页 description 段落渲染
- OSS 直传（与安装包直传一起后置）
- 孤儿图片文件清理（换图/删图后旧文件留存磁盘，后续随 OSS 迁移解决）

## 实现要点

- 数据模型：`apps.cover_image_url`、`app_features.image_url`（幂等 ALTER 迁移）；
  公开 API 产品对象新增 `coverImageUrl`，features 新增 `imageUrl`。
- 上传：`POST /api/v1/admin/media`（multipart `file`，嗅探限 PNG/JPEG/WebP/GIF，≤5MB，
  随机文件名落 `{UPLOAD_DIR}/apps/`，返回 `/uploads/apps/<name>`）。
- 静态服务：`/uploads/*filepath` 从磁盘服务，`Cache-Control: immutable` 永久缓存
  （文件名随机、换图即换名）。
- 校验：cover 与功能点 imageUrl 为空或以 `/uploads/`、`http(s)://` 开头且 ≤2048 字符，
  否则 `422 INVALID_IMAGE_URL`。
- 前台：详情页首屏与首页卡片 `<img v-if="coverImageUrl">`（`@error` 回退示意窗口）；
  功能分区有图时两栏交替、窄屏图上文下。
- 管理后台：封面区块（预览/上传/移除）+ 功能点行内配图（缩略图/上传/清除），
  选中文件即上传，保存只提交 URL。

## 验收

- [x] 上传成功落盘并返回 URL；非图片 415、超 5MB 413、未认证 401
- [x] 创建/更新产品携带 coverImageUrl 与 features[].ImageUrl 往返一致；清空回退
- [x] 非法图片地址 422 INVALID_IMAGE_URL
- [x] `go test ./...` 全绿；前端 `npm run build` 通过
- [x] dev 环境手动链路：上传封面/配图 → 前台展示 → 移除后回退自动生成窗口

## 手动链路验证记录（2026-08-22，随 repo-quality-pass 完成）

- 环境：`pwsh scripts/dev.ps1`（Docker PG + 后端 :8080 + 前端 :5173）。
- 链路在 **:8080（go:embed 单二进制形态）** 下走通：上传两张测试 PNG（走 `POST /api/v1/admin/media`，
  与表单「选中文件即上传」调用同一接口）→ 配置到速记鸭（`PUT /api/v1/admin/apps/sujiya`，
  与表单保存提交同一接口）→ 浏览器确认首页卡片 `<img alt="速记鸭 封面">`、
  详情页封面 + 第一个功能分区图文两栏 → 移除封面与配图（同一 PUT）→
  前台确认回退 `AppWindowMock`（alt 恢复「应用界面示意」）与纯文字功能布局。
- **环境限制说明**：会话内浏览器（IAB）无法触发文件选择对话框与部分按钮点击事件，
  故「上传/移除」步骤以等价 API 调用完成；管理后台登录、列表、版本发布页 UI 渲染均正常目检。
- **发现并修复（随本批）**：dev 前端（:5173）此前看不到上传图片——vite 只代理 `/api`，
  `/uploads` 命中 SPA fallback 返回 HTML 导致图片解码失败回退；已在 `web/vite.config.js`
  补 `/uploads` 代理（重启 dev 生效）。
