-- 商店数据库 schema（PostgreSQL）
-- 启动时自动执行（CREATE TABLE IF NOT EXISTS，幂等）

CREATE TABLE IF NOT EXISTS apps (
    id           BIGSERIAL PRIMARY KEY,
    slug         TEXT UNIQUE NOT NULL,
    name         TEXT NOT NULL,
    category     TEXT NOT NULL DEFAULT '',
    tagline      TEXT NOT NULL DEFAULT '',
    description  TEXT NOT NULL DEFAULT '',
    price        NUMERIC(10, 2) NOT NULL,
    accent       TEXT NOT NULL DEFAULT '#0071E3',
    cover_image_url TEXT NOT NULL DEFAULT '', -- 封面图，空=前台自动生成示意窗口
    on_sale      BOOLEAN NOT NULL DEFAULT TRUE,
    activation_limit     INT NOT NULL DEFAULT 3,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 迁移：产品级手填下载地址已废弃（2026-08-26），前台下载入口统一由
-- app_versions 最新 stable 版本派生，不再落库于 apps。
ALTER TABLE apps DROP COLUMN IF EXISTS download_url;

ALTER TABLE apps ADD COLUMN IF NOT EXISTS activation_limit INT NOT NULL DEFAULT 3;
-- 迁移：产品创建默认激活设备数 2 → 3（2026-09-02），存量库列 DEFAULT 同步更新
ALTER TABLE apps ALTER COLUMN activation_limit SET DEFAULT 3;
-- 迁移：产品级默认授权等级已废弃（2026-08-27），订单等级改由下单请求 level 指定并落库于 orders.license_level。
ALTER TABLE apps DROP COLUMN IF EXISTS default_license_level;
ALTER TABLE apps ADD COLUMN IF NOT EXISTS cover_image_url TEXT NOT NULL DEFAULT '';
-- 埋点上报鉴权 token：空 = 不校验（兼容已接入客户端）；管理后台生成后，
-- 客户端上报须携带 Authorization: Bearer <token>，否则 401（见 docs/tracking-design.md）
ALTER TABLE apps ADD COLUMN IF NOT EXISTS analytics_token TEXT NOT NULL DEFAULT '';
-- 迁移：产品级授权密钥已废弃，密钥收敛到 app_license_levels 每等级一对
-- （Ed25519 签发/离线验签见 internal/license），清理 apps 上的历史遗留列
ALTER TABLE apps
    DROP COLUMN IF EXISTS license_public_key,
    DROP COLUMN IF EXISTS license_private_key;

CREATE TABLE IF NOT EXISTS app_features (
    id       BIGSERIAL PRIMARY KEY,
    app_id   BIGINT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    position INT NOT NULL DEFAULT 0,
    title    TEXT NOT NULL,
    text     TEXT NOT NULL,
    image_url TEXT NOT NULL DEFAULT '' -- 功能点配图，空=纯文字展示
);

ALTER TABLE app_features ADD COLUMN IF NOT EXISTS image_url TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS orders (
    id         BIGSERIAL PRIMARY KEY,
    order_no   TEXT UNIQUE NOT NULL,
    app_id     BIGINT NOT NULL REFERENCES apps(id),
    email      TEXT NOT NULL,
    price      NUMERIC(10, 2) NOT NULL,
    status     TEXT NOT NULL DEFAULT 'pending', -- pending | paid | expired | refunded
    license_level TEXT NOT NULL DEFAULT '', -- 授权等级，下单请求 level 指定（服务端校验存在且启用）
    activation_limit INT NOT NULL DEFAULT 0, -- 下单时快照产品级 activation_limit，0=存量单无快照（发卡回退产品级实时值）
    paid_at    TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 迁移：订单等级改由下单请求指定（2026-08-27）。存量订单均产生于
-- default_license_level='pro' 时期（唯一等级来源），回填 'pro' 保持可结算。
ALTER TABLE orders ADD COLUMN IF NOT EXISTS activation_limit INT NOT NULL DEFAULT 0;
-- 迁移：下单时快照产品级 activation_limit（2026-09-02），堵住"下单→发卡"窗口内
-- 产品限额被修改导致卡与购买页展示不一致；0=存量单无快照，发卡回退产品级实时值。
ALTER TABLE orders ADD COLUMN IF NOT EXISTS license_level TEXT NOT NULL DEFAULT '';
UPDATE orders SET license_level = 'pro' WHERE license_level = '';

CREATE INDEX IF NOT EXISTS idx_orders_status_created ON orders(status, created_at);
CREATE INDEX IF NOT EXISTS idx_orders_email ON orders(email);

CREATE TABLE IF NOT EXISTS cdks (
    id          BIGSERIAL PRIMARY KEY,
    code        TEXT UNIQUE NOT NULL,
    order_id    BIGINT NOT NULL REFERENCES orders(id),
    app_id      BIGINT NOT NULL REFERENCES apps(id),
    license_level TEXT NOT NULL DEFAULT 'pro',
    max_devices INT NOT NULL DEFAULT 3, -- 共识：默认 3 台设备（2.52）；发卡时始终显式传快照值，DEFAULT 仅为兜底
    revoked     BOOLEAN NOT NULL DEFAULT FALSE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

ALTER TABLE cdks ADD COLUMN IF NOT EXISTS license_level TEXT NOT NULL DEFAULT 'pro';
-- 迁移：cdks.max_devices 列默认与产品默认设备数对齐（2026-09-02，2.52 口径）。
-- 发卡时始终显式传快照值，SET DEFAULT 仅为兜底，存量行不受影响。
-- 必须放在 CREATE TABLE cdks 之后，否则空库按顺序执行整份 schema 会先报表不存在。
ALTER TABLE cdks ALTER COLUMN max_devices SET DEFAULT 3;
-- 激活码黑名单信息：revoked_at 拉黑时间，revoke_reason 拉黑原因（refund=退款 / replace=补发换码）
ALTER TABLE cdks ADD COLUMN IF NOT EXISTS revoked_at TIMESTAMPTZ;
ALTER TABLE cdks ADD COLUMN IF NOT EXISTS revoke_reason TEXT;

CREATE TABLE IF NOT EXISTS app_license_levels (
    id          BIGSERIAL PRIMARY KEY,
    app_id      BIGINT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    label       TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    public_key  TEXT NOT NULL,
    private_key TEXT NOT NULL,
    features    TEXT NOT NULL DEFAULT '',
    token_ttl_days INT NOT NULL DEFAULT 30, -- 激活/续验签发的 JWT 有效期（天）
    enabled     BOOLEAN NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (app_id, name)
);

CREATE INDEX IF NOT EXISTS idx_license_levels_app ON app_license_levels(app_id);

ALTER TABLE app_license_levels ADD COLUMN IF NOT EXISTS token_ttl_days INT NOT NULL DEFAULT 30;

CREATE TABLE IF NOT EXISTS activations (
    id          BIGSERIAL PRIMARY KEY,
    cdk_id      BIGINT NOT NULL REFERENCES cdks(id) ON DELETE CASCADE,
    device_id   TEXT NOT NULL,
    activated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(), -- 最近一次成功激活/在线续验时间
    UNIQUE (cdk_id, device_id)
);

-- 存量库：last_seen_at 曾为可空且首次绑定不写入（插入即 NULL），补默认值并回填
ALTER TABLE activations ALTER COLUMN last_seen_at SET DEFAULT now();
UPDATE activations SET last_seen_at = activated_at WHERE last_seen_at IS NULL;
ALTER TABLE activations ALTER COLUMN last_seen_at SET NOT NULL;

CREATE INDEX IF NOT EXISTS idx_activations_device ON activations(device_id);
CREATE INDEX IF NOT EXISTS idx_activations_cdk ON activations(cdk_id);

CREATE TABLE IF NOT EXISTS app_versions (
    id           BIGSERIAL PRIMARY KEY,
    app_id       BIGINT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    version      TEXT NOT NULL,
    platform     TEXT NOT NULL DEFAULT 'windows', -- MVP 仅 windows（共识第 4 节）
    channel      TEXT NOT NULL DEFAULT 'stable',
    download_url TEXT NOT NULL,
    source_type  TEXT NOT NULL DEFAULT 'oss_cdn', -- github | oss_cdn
    notes        TEXT NOT NULL DEFAULT '',
    force_update BOOLEAN NOT NULL DEFAULT FALSE, -- 后台发布表单"强制更新"标记
    published_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (app_id, platform, channel, version)
);

ALTER TABLE app_versions ADD COLUMN IF NOT EXISTS source_type TEXT NOT NULL DEFAULT 'oss_cdn';

-- 应用埋点（canonical event 落库，设计见 docs/tracking-design.md）。
-- payload 保留应用原始负载 JSON，通用字段供看板聚合，后续应用可继续扩展。
CREATE TABLE IF NOT EXISTS tracking_events (
    id             BIGSERIAL PRIMARY KEY,
    app_id         BIGINT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    event_type     TEXT NOT NULL DEFAULT 'session',
    device_id      TEXT NOT NULL DEFAULT '',
    license_status TEXT NOT NULL DEFAULT '', -- pro | free
    version        TEXT NOT NULL DEFAULT '',
    os             TEXT NOT NULL DEFAULT '',
    arch           TEXT NOT NULL DEFAULT '',
    event_at       TIMESTAMPTZ NOT NULL DEFAULT now(), -- 事件发生时间（客户端上报）
    received_at    TIMESTAMPTZ NOT NULL DEFAULT now(), -- 服务端接收时间
    payload        JSONB NOT NULL DEFAULT '{}'::jsonb
);

CREATE INDEX IF NOT EXISTS idx_tracking_events_app_received ON tracking_events(app_id, received_at);
CREATE INDEX IF NOT EXISTS idx_tracking_events_device ON tracking_events(device_id);

-- 埋点投递失败重试队列（analytics outbox，设计见 docs/tracking-design.md §6.1）。
-- tracking_events 落库失败时事件先入队立即返回，后台 worker 领取重新投递、失败指数退避；
-- 进程重启/崩溃不丢排队中事件（区别于早期「落库失败只记日志、无重试」）。
CREATE TABLE IF NOT EXISTS analytics_outbox (
    id             BIGSERIAL PRIMARY KEY,
    app_id         BIGINT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    event_type     TEXT NOT NULL DEFAULT 'session',
    device_id      TEXT NOT NULL DEFAULT '',
    license_status TEXT NOT NULL DEFAULT '', -- pro | free
    version        TEXT NOT NULL DEFAULT '',
    os             TEXT NOT NULL DEFAULT '',
    arch           TEXT NOT NULL DEFAULT '',
    event_at       TIMESTAMPTZ NOT NULL DEFAULT now(), -- 事件发生时间（客户端上报）
    received_at    TIMESTAMPTZ NOT NULL DEFAULT now(), -- 服务端接收时间
    payload        JSONB NOT NULL DEFAULT '{}'::jsonb, -- 应用原始负载
    attempts       INT NOT NULL DEFAULT 0,
    status         TEXT NOT NULL DEFAULT 'pending',    -- pending | sent | dropped
    next_at        TIMESTAMPTZ NOT NULL DEFAULT now(), -- 最早可重试时间（认领租约 + 失败退避）
    last_error     TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    sent_at        TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_analytics_outbox_pending ON analytics_outbox(status, next_at);

-- 邮件异步发送持久化队列（outbox）。支付回调/补发/退款等路径 Send 先落库立即返回，
-- 后台 worker 领取发送、失败退避重试；进程重启/崩溃不丢未发邮件（区别于早期内存队列）。
CREATE TABLE IF NOT EXISTS mail_outbox (
    id         BIGSERIAL PRIMARY KEY,
    to_addr    TEXT NOT NULL,
    subject    TEXT NOT NULL DEFAULT '',
    body       TEXT NOT NULL DEFAULT '',
    attempts   INT NOT NULL DEFAULT 0,
    status     TEXT NOT NULL DEFAULT 'pending', -- pending | sent | dropped
    next_at    TIMESTAMPTZ NOT NULL DEFAULT now(), -- 最早可发送时间（认领租约 + 失败退避）
    last_error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    sent_at    TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_mail_outbox_pending ON mail_outbox(status, next_at);
