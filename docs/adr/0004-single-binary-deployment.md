# ADR-0004: 单二进制部署形态

Status: Accepted
Date: 2026-08-26

## Context

项目是个人自营商店，希望部署和备份尽量简单；前端 SPA、API 与静态上传需要由同一个进程提供。

## Decision

- 前端产物与 `sql/schema.sql` 通过 `go:embed` 打进单个 Go 二进制。
- 启动时自动执行幂等 schema 建表/补列，再服务 API、`/uploads` 与 SPA fallback。
- 生产为 PostgreSQL 系统服务 + systemd 托管二进制 + Nginx 反代 + acme HTTPS。

## Consequences

- 部署物只有二进制、环境文件和 PostgreSQL；升级时替换二进制并重启即可。
- 上传文件仍需随 `uploads/` 一起备份；未来 OSS 模式改为外部存储。
- 多实例扩展时需把内存限流/队列等单机假设替换为共享存储（当前 MVP 不需要）。
