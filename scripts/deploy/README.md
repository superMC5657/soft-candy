# 软糖铺生产部署模板

本目录是单机部署模板：PostgreSQL 系统服务 + 单二进制 + Nginx 反代 + acme HTTPS。
实际域名、证书和凭据必须由管理员替换，模板不写死真实密钥。

## 文件

| 文件 | 用途 |
|---|---|
| `soft-candy.service` | systemd unit，加载 `/etc/soft-candy/.env.release` 并托管商店二进制 |
| `nginx-soft-candy.conf` | Nginx 反代：`/` → `127.0.0.1:8080`，WebSocket/API 同源 |
| `install.sh` | 把二进制和配置模板放到 `/opt/soft-candy`，示例化 systemd 环境文件 |
| `backup.sh` | 备份 PostgreSQL 数据库与 `uploads/` 到 `/var/backups/soft-candy/` |
| `build-release.ps1` | 本地构建发布产物：前端构建 + Go 单二进制 |

## 上架步骤

1. 准备已备案域名与 DNS，配置 `SITE_BASE_URL=https://<domain>`。
2. 按 `.env.example` 填写真实环境文件，放入 `/etc/soft-candy/.env.release`。
3. `sudo bash scripts/deploy/install.sh /path/to/soft-candy`
4. 启用 systemd：`sudo systemctl enable --now soft-candy`
5. 使用 acme 申请证书并把 `nginx-soft-candy.conf` 中证书路径替换为实际路径，`sudo nginx -t && sudo systemctl reload nginx`。
6. 配置备份定时任务：`sudo crontab -e` 增加
   `30 3 * * * /opt/soft-candy/backup.sh`

## 安全提示

- `ADMIN_PASSWORD`、`ADMIN_TOTP_SECRET`、`ADMIN_JWT_SECRET`、支付和 SMTP 凭据必须改为强随机值。
- `UPLOAD_DIR` 需要被备份脚本覆盖；OSS 模式下二进制不落本地，但仍需备份数据库。
- 首次接真实支付前，先用小额订单实测虎皮椒下单、回调验签与退款接口。
