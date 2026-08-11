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
    download_url TEXT NOT NULL DEFAULT '',
    on_sale      BOOLEAN NOT NULL DEFAULT TRUE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS app_features (
    id       BIGSERIAL PRIMARY KEY,
    app_id   BIGINT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    position INT NOT NULL DEFAULT 0,
    title    TEXT NOT NULL,
    text     TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS orders (
    id         BIGSERIAL PRIMARY KEY,
    order_no   TEXT UNIQUE NOT NULL,
    app_id     BIGINT NOT NULL REFERENCES apps(id),
    email      TEXT NOT NULL,
    price      NUMERIC(10, 2) NOT NULL,
    status     TEXT NOT NULL DEFAULT 'pending', -- pending | paid | expired | refunded
    paid_at    TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_orders_status_created ON orders(status, created_at);
CREATE INDEX IF NOT EXISTS idx_orders_email ON orders(email);

CREATE TABLE IF NOT EXISTS cdks (
    id          BIGSERIAL PRIMARY KEY,
    code        TEXT UNIQUE NOT NULL,
    order_id    BIGINT NOT NULL REFERENCES orders(id),
    app_id      BIGINT NOT NULL REFERENCES apps(id),
    max_devices INT NOT NULL DEFAULT 2, -- 共识：1 CDK = 2 台设备
    revoked     BOOLEAN NOT NULL DEFAULT FALSE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS app_versions (
    id           BIGSERIAL PRIMARY KEY,
    app_id       BIGINT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    version      TEXT NOT NULL,
    platform     TEXT NOT NULL DEFAULT 'windows', -- MVP 仅 windows（共识第 4 节）
    channel      TEXT NOT NULL DEFAULT 'stable',
    download_url TEXT NOT NULL,
    notes        TEXT NOT NULL DEFAULT '',
    force_update BOOLEAN NOT NULL DEFAULT FALSE, -- 后台发布表单"强制更新"标记
    published_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (app_id, platform, channel, version)
);
