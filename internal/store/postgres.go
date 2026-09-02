package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStore 是生产存储实现（共识第 5 节：PostgreSQL）
type PostgresStore struct {
	pool *pgxpool.Pool
}

func NewPostgresStore(ctx context.Context, databaseURL, schemaSQL string) (*PostgresStore, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("连接 PostgreSQL 失败: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		return nil, fmt.Errorf("PostgreSQL ping 失败: %w", err)
	}
	// 幂等迁移：schema 全部为 IF NOT EXISTS
	if _, err := pool.Exec(ctx, schemaSQL); err != nil {
		return nil, fmt.Errorf("执行 schema 失败: %w", err)
	}
	s := &PostgresStore{pool: pool}
	if err := s.seedIfEmpty(ctx); err != nil {
		return nil, fmt.Errorf("种子数据初始化失败: %w", err)
	}
	return s, nil
}

func (s *PostgresStore) seedIfEmpty(ctx context.Context) error {
	var count int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM apps`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	for _, app := range SeedApps {
		var appID int64
		err := s.pool.QueryRow(ctx,
			`INSERT INTO apps (slug, name, category, tagline, description, price, accent, activation_limit)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
			app.Slug, app.Name, app.Category, app.Tagline, app.Description,
			app.Price, app.Accent, app.ActivationLimit,
		).Scan(&appID)
		if err != nil {
			return err
		}
		for i, f := range app.Features {
			if _, err := s.pool.Exec(ctx,
				`INSERT INTO app_features (app_id, position, title, text) VALUES ($1, $2, $3, $4)`,
				appID, i, f.Title, f.Text,
			); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *PostgresStore) ListApps(ctx context.Context) ([]App, error) {
	apps, err := s.queryApps(ctx, `WHERE a.on_sale ORDER BY a.id`)
	if err != nil {
		return nil, err
	}
	return apps, nil
}

func (s *PostgresStore) ListAllApps(ctx context.Context) ([]App, error) {
	apps, err := s.queryApps(ctx, `ORDER BY a.id`)
	if err != nil {
		return nil, err
	}
	return apps, nil
}

func (s *PostgresStore) GetAppBySlug(ctx context.Context, slug string) (*App, error) {
	apps, err := s.queryApps(ctx, `WHERE a.slug = @slug AND a.on_sale`, pgx.NamedArgs{"slug": slug})
	if err != nil {
		return nil, err
	}
	if len(apps) == 0 {
		return nil, ErrNotFound
	}
	return &apps[0], nil
}

func (s *PostgresStore) queryApps(ctx context.Context, where string, args ...any) ([]App, error) {
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT a.id, a.slug, a.name, a.category, a.tagline, a.description, a.price, a.accent, a.cover_image_url, a.on_sale,
		       a.activation_limit, a.analytics_token
		FROM apps a %s`, where), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var apps []App
	ids := make([]int64, 0)
	for rows.Next() {
		var a App
		if err := rows.Scan(&a.ID, &a.Slug, &a.Name, &a.Category, &a.Tagline, &a.Description, &a.Price, &a.Accent, &a.CoverImageURL, &a.OnSale, &a.ActivationLimit, &a.AnalyticsToken); err != nil {
			return nil, err
		}
		a.Features = []Feature{}
		apps = append(apps, a)
		ids = append(ids, a.ID)
	}
	if len(apps) == 0 {
		return apps, rows.Err()
	}

	frows, err := s.pool.Query(ctx,
		`SELECT app_id, title, text, image_url FROM app_features WHERE app_id = ANY($1) ORDER BY app_id, position`, ids)
	if err != nil {
		return nil, err
	}
	defer frows.Close()
	byID := make(map[int64]int, len(apps))
	for i, a := range apps {
		byID[a.ID] = i
	}
	for frows.Next() {
		var appID int64
		var f Feature
		if err := frows.Scan(&appID, &f.Title, &f.Text, &f.ImageURL); err != nil {
			return nil, err
		}
		if idx, ok := byID[appID]; ok {
			apps[idx].Features = append(apps[idx].Features, f)
		}
	}
	return apps, frows.Err()
}

func (s *PostgresStore) CreateOrder(ctx context.Context, o *Order) error {
	err := s.pool.QueryRow(ctx,
		`INSERT INTO orders (order_no, app_id, email, price, status, license_level, activation_limit)
		 VALUES ($1, $2, $3, $4, 'pending', $5, $6) RETURNING id, created_at`,
		o.OrderNo, o.AppID, o.Email, o.Price, o.LicenseLevel, o.ActivationLimit,
	).Scan(&o.ID, &o.CreatedAt)
	return err
}

func (s *PostgresStore) GetOrderByNo(ctx context.Context, orderNo string) (*Order, error) {
	var o Order
	err := s.pool.QueryRow(ctx,
		`SELECT o.id, o.order_no, o.app_id, a.slug, a.name, o.email, o.price, o.status, o.created_at, o.paid_at,
		        COALESCE(c.code, ''), COALESCE(c.max_devices, NULLIF(o.activation_limit, 0), a.activation_limit),
		        COALESCE(c.license_level, o.license_level)
		 FROM orders o
		 JOIN apps a ON a.id = o.app_id
		 LEFT JOIN cdks c ON c.order_id = o.id AND c.revoked = FALSE
		 WHERE o.order_no = $1`, orderNo,
	).Scan(&o.ID, &o.OrderNo, &o.AppID, &o.AppSlug, &o.AppName, &o.Email, &o.Price, &o.Status, &o.CreatedAt, &o.PaidAt, &o.CDK, &o.ActivationLimit, &o.LicenseLevel)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &o, nil
}

func (s *PostgresStore) MarkOrderPaid(ctx context.Context, orderNo string) error {
	return s.transition(ctx, orderNo, "paid", `paid_at = now()`)
}

func (s *PostgresStore) MarkOrderExpired(ctx context.Context, orderNo string) error {
	return s.transition(ctx, orderNo, "expired", "")
}

func (s *PostgresStore) transition(ctx context.Context, orderNo, status, extra string) error {
	set := fmt.Sprintf(`status = '%s'`, status)
	if extra != "" {
		set += ", " + extra
	}
	tag, err := s.pool.Exec(ctx,
		fmt.Sprintf(`UPDATE orders SET %s WHERE order_no = $1 AND status = 'pending'`, set), orderNo)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		// 区分"不存在"与"状态不符"
		var exists bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM orders WHERE order_no = $1)`, orderNo).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		return ErrNotPending
	}
	return nil
}

func (s *PostgresStore) CountRecentOrdersByEmail(ctx context.Context, email string, since time.Duration) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM orders WHERE email = $1 AND created_at > now() - $2::interval`,
		email, since.String(),
	).Scan(&n)
	return n, err
}

// DeleteOrder 删除订单条目：pending / expired / refunded（未支付或已退款、无有效发卡服务）可删。
// 已支付（未退款）订单保留用于售后，返回 ErrOrderNotDeletable。
// refunded 订单仍可能留有（已作废的）cdks 记录，事务内先删 cdks（activations 级联清理）再删订单，
// 避免 orders 外键 RESTRICT 与孤儿记录。
func (s *PostgresStore) DeleteOrder(ctx context.Context, orderNo string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var orderID int64
	err = tx.QueryRow(ctx, `SELECT id FROM orders WHERE order_no = $1`, orderNo).Scan(&orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}

	var status string
	if err := tx.QueryRow(ctx, `SELECT status FROM orders WHERE id = $1`, orderID).Scan(&status); err != nil {
		return err
	}
	if status != "pending" && status != "expired" && status != "refunded" {
		return ErrOrderNotDeletable
	}

	if _, err := tx.Exec(ctx, `DELETE FROM cdks WHERE order_id = $1`, orderID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM orders WHERE id = $1`, orderID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) CreateCDK(ctx context.Context, orderID, appID int64, code, licenseLevel string, maxUses int) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO cdks (code, order_id, app_id, license_level, max_devices) VALUES ($1, $2, $3, $4, $5)`,
		code, orderID, appID, licenseLevel, maxUses)
	return err
}

func (s *PostgresStore) GetCDKByCode(ctx context.Context, code string) (*CDK, error) {
	var c CDK
	err := s.pool.QueryRow(ctx, `
		SELECT c.id, c.code, c.app_id, a.slug, c.license_level, c.max_devices, c.revoked, c.revoked_at, COALESCE(c.revoke_reason, ''), o.status, o.email
		FROM cdks c
		JOIN apps a ON a.id = c.app_id
		JOIN orders o ON o.id = c.order_id
		WHERE c.code = $1`, code,
	).Scan(&c.ID, &c.Code, &c.AppID, &c.AppSlug, &c.LicenseLevel, &c.MaxUses, &c.Revoked, &c.RevokedAt, &c.RevokeReason, &c.OrderStatus, &c.Email)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// ---------- 管理后台 ----------

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// insertAppFeatures 按位置全量写入产品的功能点（CreateApp / UpdateApp 共用）
func (s *PostgresStore) insertAppFeatures(ctx context.Context, app *App) error {
	for i, f := range app.Features {
		if _, err := s.pool.Exec(ctx,
			`INSERT INTO app_features (app_id, position, title, text, image_url) VALUES ($1, $2, $3, $4, $5)`,
			app.ID, i, f.Title, f.Text, f.ImageURL); err != nil {
			return err
		}
	}
	return nil
}

func (s *PostgresStore) CreateApp(ctx context.Context, app *App) error {
	err := s.pool.QueryRow(ctx,
		`INSERT INTO apps (slug, name, category, tagline, description, price, accent, cover_image_url, on_sale, activation_limit, analytics_token)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING id`,
		app.Slug, app.Name, app.Category, app.Tagline, app.Description,
		app.Price, app.Accent, app.CoverImageURL, app.OnSale, app.ActivationLimit,
		app.AnalyticsToken,
	).Scan(&app.ID)
	if isUniqueViolation(err) {
		return ErrDuplicate
	}
	if err != nil {
		return err
	}
	return s.insertAppFeatures(ctx, app)
}

func (s *PostgresStore) UpdateApp(ctx context.Context, app *App) error {
	err := s.pool.QueryRow(ctx,
		`UPDATE apps SET name=$2, category=$3, tagline=$4, description=$5, price=$6, accent=$7, cover_image_url=$8, on_sale=$9,
		 activation_limit=$10
		 WHERE slug=$1 RETURNING id`,
		app.Slug, app.Name, app.Category, app.Tagline, app.Description,
		app.Price, app.Accent, app.CoverImageURL, app.OnSale, app.ActivationLimit,
	).Scan(&app.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM app_features WHERE app_id = $1`, app.ID); err != nil {
		return err
	}
	return s.insertAppFeatures(ctx, app)
}

// SetAnalyticsToken 设置产品的埋点上报鉴权 token（空 = 关闭鉴权）。
func (s *PostgresStore) SetAnalyticsToken(ctx context.Context, slug, token string) error {
	var id int64
	err := s.pool.QueryRow(ctx,
		`UPDATE apps SET analytics_token = $2 WHERE slug = $1 RETURNING id`, slug, token).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// DeleteApp 物理删除产品。orders / cdks 无 ON DELETE CASCADE，有引用时拒绝删除以保留交易审计；
// app_features / app_license_levels / app_versions / tracking_events 级联清理。
func (s *PostgresStore) DeleteApp(ctx context.Context, slug string) error {
	var id int64
	err := s.pool.QueryRow(ctx, `SELECT id FROM apps WHERE slug = $1`, slug).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	var refs int
	if err := s.pool.QueryRow(ctx,
		`SELECT (SELECT COUNT(*) FROM orders WHERE app_id = $1) + (SELECT COUNT(*) FROM cdks WHERE app_id = $1)`,
		id).Scan(&refs); err != nil {
		return err
	}
	if refs > 0 {
		return ErrAppHasReferences
	}
	_, err = s.pool.Exec(ctx, `DELETE FROM apps WHERE id = $1`, id)
	return err
}

func (s *PostgresStore) ListOrders(ctx context.Context, f OrderFilter) ([]Order, int, error) {
	where := `WHERE ($1 = '' OR o.status = $1) AND ($2 = '' OR o.email ILIKE '%' || $2 || '%')`
	args := []any{f.Status, f.Email}

	var total int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM orders o `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	limit, offset := f.Limit, f.Offset
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}

	rows, err := s.pool.Query(ctx, `
		SELECT o.id, o.order_no, o.app_id, a.slug, a.name, o.email, o.price, o.status, o.created_at, o.paid_at,
		       COALESCE(c.code, ''), COALESCE(c.max_devices, NULLIF(o.activation_limit, 0), a.activation_limit),
		       COALESCE(c.license_level, o.license_level)
		FROM orders o
		JOIN apps a ON a.id = o.app_id
		LEFT JOIN cdks c ON c.order_id = o.id AND c.revoked = FALSE
		`+where+` ORDER BY o.id DESC LIMIT $3 OFFSET $4`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	orders := []Order{}
	for rows.Next() {
		var o Order
		if err := rows.Scan(&o.ID, &o.OrderNo, &o.AppID, &o.AppSlug, &o.AppName, &o.Email, &o.Price, &o.Status, &o.CreatedAt, &o.PaidAt, &o.CDK, &o.ActivationLimit, &o.LicenseLevel); err != nil {
			return nil, 0, err
		}
		orders = append(orders, o)
	}
	return orders, total, rows.Err()
}

func (s *PostgresStore) RevokeCDKsByOrder(ctx context.Context, orderID int64, reason RevokeReason) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 作废即解绑：单事务内作废订单下所有激活码并清掉其全部设备绑定（退款串联第 6 节）。
	if _, err := tx.Exec(ctx,
		`UPDATE cdks SET revoked = TRUE, revoke_reason = $2, revoked_at = now() WHERE order_id = $1`,
		orderID, string(reason)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx,
		`DELETE FROM activations WHERE cdk_id IN (SELECT id FROM cdks WHERE order_id = $1)`,
		orderID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) MarkOrderRefunded(ctx context.Context, orderNo string) error {
	tag, err := s.pool.Exec(ctx,
		`UPDATE orders SET status = 'refunded' WHERE order_no = $1 AND status = 'paid'`, orderNo)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var exists bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM orders WHERE order_no = $1)`, orderNo).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		return ErrNotPaid
	}
	return nil
}

// ---------- Ed25519 授权 ----------

type rowScanner interface {
	Scan(dest ...any) error
}

func scanLicenseLevel(scanner rowScanner, l *LicenseLevel) error {
	var features string
	if err := scanner.Scan(&l.ID, &l.AppSlug, &l.Name, &l.Label, &l.Description,
		&l.PublicKey, &l.PrivateKey, &features, &l.TokenTTLDays, &l.Enabled, &l.CreatedAt); err != nil {
		return err
	}
	l.Features = splitFeatureNames(features)
	return nil
}

func joinFeatureNames(features []string) string {
	cleaned := make([]string, 0, len(features))
	for _, f := range features {
		if f = strings.TrimSpace(f); f != "" {
			cleaned = append(cleaned, f)
		}
	}
	return strings.Join(cleaned, ",")
}

func splitFeatureNames(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (s *PostgresStore) ListLicenseLevels(ctx context.Context, appSlug string) ([]LicenseLevel, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT l.id, a.slug, l.name, l.label, l.description, l.public_key, l.private_key,
		       l.features, l.token_ttl_days, l.enabled, l.created_at
		FROM app_license_levels l
		JOIN apps a ON a.id = l.app_id
		WHERE a.slug = $1
		ORDER BY l.id`, appSlug)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	levels := []LicenseLevel{}
	for rows.Next() {
		var l LicenseLevel
		if err := scanLicenseLevel(rows, &l); err != nil {
			return nil, err
		}
		levels = append(levels, l)
	}
	return levels, rows.Err()
}

func (s *PostgresStore) GetLicenseLevel(ctx context.Context, appSlug, name string) (*LicenseLevel, error) {
	var l LicenseLevel
	err := scanLicenseLevel(s.pool.QueryRow(ctx, `
		SELECT l.id, a.slug, l.name, l.label, l.description, l.public_key, l.private_key,
		       l.features, l.token_ttl_days, l.enabled, l.created_at
		FROM app_license_levels l
		JOIN apps a ON a.id = l.app_id
		WHERE a.slug = $1 AND l.name = $2`, appSlug, name), &l)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &l, nil
}

func (s *PostgresStore) GetLicenseLevelByID(ctx context.Context, id int64) (*LicenseLevel, error) {
	var l LicenseLevel
	err := scanLicenseLevel(s.pool.QueryRow(ctx, `
		SELECT l.id, a.slug, l.name, l.label, l.description, l.public_key, l.private_key,
		       l.features, l.token_ttl_days, l.enabled, l.created_at
		FROM app_license_levels l
		JOIN apps a ON a.id = l.app_id
		WHERE l.id = $1`, id), &l)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &l, nil
}

func (s *PostgresStore) CreateLicenseLevel(ctx context.Context, level *LicenseLevel) error {
	err := s.pool.QueryRow(ctx, `
		INSERT INTO app_license_levels (app_id, name, label, description, public_key, private_key, features, token_ttl_days, enabled)
		SELECT id, $2, $3, $4, $5, $6, $7, $8, $9 FROM apps WHERE slug = $1
		RETURNING id, created_at`,
		level.AppSlug, level.Name, level.Label, level.Description,
		level.PublicKey, level.PrivateKey, joinFeatureNames(level.Features), level.TokenTTLDays, level.Enabled,
	).Scan(&level.ID, &level.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if isUniqueViolation(err) {
		return ErrDuplicate
	}
	return err
}

func (s *PostgresStore) UpdateLicenseLevel(ctx context.Context, level *LicenseLevel) error {
	err := s.pool.QueryRow(ctx, `
		UPDATE app_license_levels l
		SET name = $2, label = $3, description = $4, public_key = $5, private_key = $6,
		    features = $7, token_ttl_days = $8, enabled = $9
		FROM apps a
		WHERE l.id = $1 AND l.app_id = a.id
		RETURNING l.id, a.slug, l.created_at`,
		level.ID, level.Name, level.Label, level.Description,
		level.PublicKey, level.PrivateKey, joinFeatureNames(level.Features), level.TokenTTLDays, level.Enabled,
	).Scan(&level.ID, &level.AppSlug, &level.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if isUniqueViolation(err) {
		return ErrDuplicate
	}
	return err
}

func (s *PostgresStore) DeleteLicenseLevel(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM app_license_levels WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) BindDevice(ctx context.Context, cdkID int64, deviceID string) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var maxUses int
	var revoked bool
	if err := tx.QueryRow(ctx,
		`SELECT max_devices, revoked FROM cdks WHERE id = $1 FOR UPDATE`, cdkID,
	).Scan(&maxUses, &revoked); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, ErrNotFound
		}
		return false, err
	}
	if revoked {
		return false, ErrRevoked
	}

	var exists bool
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM activations WHERE cdk_id = $1 AND device_id = $2)`,
		cdkID, deviceID,
	).Scan(&exists); err != nil {
		return false, err
	}
	if exists {
		if _, err := tx.Exec(ctx,
			`UPDATE activations SET last_seen_at = now() WHERE cdk_id = $1 AND device_id = $2`,
			cdkID, deviceID); err != nil {
			return false, err
		}
		if err := tx.Commit(ctx); err != nil {
			return false, err
		}
		return false, nil
	}

	var count int
	if err := tx.QueryRow(ctx,
		`SELECT COUNT(*) FROM activations WHERE cdk_id = $1`, cdkID,
	).Scan(&count); err != nil {
		return false, err
	}
	if count >= maxUses {
		return false, ErrLimitExceeded
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO activations (cdk_id, device_id, last_seen_at) VALUES ($1, $2, now())`,
		cdkID, deviceID); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// TouchActivation 刷新设备最近在线时间；未绑定时返回 ErrNotFound。
func (s *PostgresStore) TouchActivation(ctx context.Context, cdkID int64, deviceID string) error {
	tag, err := s.pool.Exec(ctx,
		`UPDATE activations SET last_seen_at = now() WHERE cdk_id = $1 AND device_id = $2`,
		cdkID, deviceID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) GetActivation(ctx context.Context, cdkID int64, deviceID string) (*Activation, error) {
	var a Activation
	err := s.pool.QueryRow(ctx, `
		SELECT act.id, act.cdk_id, c.code, a.slug, c.license_level, act.device_id,
		       act.activated_at, act.last_seen_at
		FROM activations act
		JOIN cdks c ON c.id = act.cdk_id
		JOIN apps a ON a.id = c.app_id
		WHERE act.cdk_id = $1 AND act.device_id = $2`,
		cdkID, deviceID,
	).Scan(&a.ID, &a.CDKID, &a.Code, &a.AppSlug, &a.LicenseLevel, &a.DeviceID, &a.ActivatedAt, &a.LastSeenAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *PostgresStore) ListActivationsByCDK(ctx context.Context, cdkID int64) ([]Activation, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT act.id, act.cdk_id, c.code, a.slug, c.license_level, act.device_id,
		       act.activated_at, act.last_seen_at
		FROM activations act
		JOIN cdks c ON c.id = act.cdk_id
		JOIN apps a ON a.id = c.app_id
		WHERE act.cdk_id = $1
		ORDER BY act.activated_at DESC`, cdkID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	activations := []Activation{}
	for rows.Next() {
		var a Activation
		if err := rows.Scan(&a.ID, &a.CDKID, &a.Code, &a.AppSlug, &a.LicenseLevel,
			&a.DeviceID, &a.ActivatedAt, &a.LastSeenAt); err != nil {
			return nil, err
		}
		activations = append(activations, a)
	}
	return activations, rows.Err()
}

func (s *PostgresStore) ListRecentActivations(ctx context.Context, appSlug string, limit int) ([]Activation, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		SELECT act.id, act.cdk_id, c.code, a.slug, c.license_level, act.device_id,
		       act.activated_at, act.last_seen_at
		FROM activations act
		JOIN cdks c ON c.id = act.cdk_id
		JOIN apps a ON a.id = c.app_id
		WHERE a.slug = $1
		ORDER BY act.activated_at DESC
		LIMIT $2`, appSlug, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	activations := []Activation{}
	for rows.Next() {
		var a Activation
		if err := rows.Scan(&a.ID, &a.CDKID, &a.Code, &a.AppSlug, &a.LicenseLevel,
			&a.DeviceID, &a.ActivatedAt, &a.LastSeenAt); err != nil {
			return nil, err
		}
		activations = append(activations, a)
	}
	return activations, rows.Err()
}

func (s *PostgresStore) UnbindActivation(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM activations WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateCDKMaxDevices 调整单张激活码的可用设备数；已拉黑卡拒绝（ErrRevoked），
// 不存在的卡返回 ErrNotFound。
func (s *PostgresStore) UpdateCDKMaxDevices(ctx context.Context, cdkID int64, maxDevices int) error {
	tag, err := s.pool.Exec(ctx,
		`UPDATE cdks SET max_devices = $1 WHERE id = $2 AND revoked = FALSE`, maxDevices, cdkID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var revoked bool
		if err := s.pool.QueryRow(ctx,
			`SELECT revoked FROM cdks WHERE id = $1`, cdkID).Scan(&revoked); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if revoked {
			return ErrRevoked
		}
		return ErrNotFound
	}
	return nil
}

// SyncCDKMaxDevicesByApp 将产品下所有未拉黑激活码的 max_devices 批量同步为 maxDevices，
// 返回受影响卡数。显式运营操作：存量卡的快照语义由管理员主动发起同步才会覆盖。
func (s *PostgresStore) SyncCDKMaxDevicesByApp(ctx context.Context, appID int64, maxDevices int) (int64, error) {
	tag, err := s.pool.Exec(ctx,
		`UPDATE cdks SET max_devices = $1 WHERE app_id = $2 AND revoked = FALSE`, maxDevices, appID)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func (s *PostgresStore) UnbindDevice(ctx context.Context, cdkID int64, deviceID string) error {
	tag, err := s.pool.Exec(ctx,
		`DELETE FROM activations WHERE cdk_id = $1 AND device_id = $2`, cdkID, deviceID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------- 版本分发 ----------

func (s *PostgresStore) PublishVersion(ctx context.Context, v *Version) error {
	if v.SourceType == "" {
		v.SourceType = DownloadSourceOSSCDN
	}
	err := s.pool.QueryRow(ctx,
		`INSERT INTO app_versions (app_id, version, platform, channel, download_url, source_type, notes, force_update)
		 SELECT id, $2, $3, $4, $5, $6, $7, $8 FROM apps WHERE slug = $1
		 RETURNING published_at`,
		v.AppSlug, v.Version, v.Platform, v.Channel, v.DownloadURL, v.SourceType, v.Notes, v.ForceUpdate,
	).Scan(&v.PublishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if isUniqueViolation(err) {
		return ErrDuplicate
	}
	return err
}

func (s *PostgresStore) LatestVersion(ctx context.Context, slug, platform, channel string) (*Version, error) {
	var v Version
	// 版本号按点分段转整数数组比较（MVP 约定纯数字版本号，如 1.2.10）
	err := s.pool.QueryRow(ctx, `
		SELECT v.version, v.platform, v.channel, v.source_type, v.download_url, v.notes, v.force_update, v.published_at
		FROM app_versions v JOIN apps a ON a.id = v.app_id
		WHERE a.slug = $1 AND v.platform = $2 AND v.channel = $3
		ORDER BY string_to_array(v.version, '.')::int[] DESC
		LIMIT 1`,
		slug, platform, channel,
	).Scan(&v.Version, &v.Platform, &v.Channel, &v.SourceType, &v.DownloadURL, &v.Notes, &v.ForceUpdate, &v.PublishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	v.AppSlug = slug
	return &v, nil
}

func (s *PostgresStore) ListVersions(ctx context.Context, slug string) ([]Version, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT v.version, v.platform, v.channel, v.source_type, v.download_url, v.notes, v.force_update, v.published_at
		FROM app_versions v JOIN apps a ON a.id = v.app_id
		WHERE a.slug = $1
		ORDER BY v.published_at DESC`, slug)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	versions := []Version{}
	for rows.Next() {
		var v Version
		if err := rows.Scan(&v.Version, &v.Platform, &v.Channel, &v.SourceType, &v.DownloadURL, &v.Notes, &v.ForceUpdate, &v.PublishedAt); err != nil {
			return nil, err
		}
		v.AppSlug = slug
		versions = append(versions, v)
	}
	return versions, rows.Err()
}

func (s *PostgresStore) DeleteVersion(ctx context.Context, slug, platform, channel, version string) error {
	tag, err := s.pool.Exec(ctx, `
		DELETE FROM app_versions v USING apps a
		WHERE a.id = v.app_id AND a.slug = $1 AND v.platform = $2 AND v.channel = $3 AND v.version = $4`,
		slug, platform, channel, version)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// RecordTrackingEvent 落库一条 canonical 埋点事件。
// payload 以 JSONB 保留应用原始负载；event_at / received_at 分别取自客户端上报与服务端接收。
func (s *PostgresStore) RecordTrackingEvent(ctx context.Context, e *TrackingEvent) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO tracking_events (app_id, event_type, device_id, license_status, version, os, arch, event_at, received_at, payload)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		e.AppID, e.EventType, e.DeviceID, e.LicenseStatus, e.Version, e.OS, e.Arch,
		e.EventAt, e.ReceivedAt, e.Payload)
	return err
}

// TrackingSummary 聚合埋点看板数据。appSlug 为空统计全部应用；days 为自然日窗口（>=1）。
// 时区以应用进程本地时区切分自然日，概览、趋势与分组共用同一窗口起点。
func (s *PostgresStore) TrackingSummary(ctx context.Context, appSlug string, days int) (*TrackingSummary, error) {
	if days < 1 {
		days = 1
	}
	// 按应用过滤时先校验存在（与 Memory 实现一致返回 ErrNotFound）
	if appSlug != "" {
		if _, err := s.GetAppBySlug(ctx, appSlug); err != nil {
			return nil, err
		}
	}
	start := trackingWindowStart(days)
	appFilter := `TRUE`
	args := []any{start}
	if appSlug != "" {
		appFilter = `a.slug = $2`
		args = append(args, appSlug)
	}
	where := fmt.Sprintf(`FROM tracking_events te JOIN apps a ON a.id = te.app_id WHERE %s AND received_at >= $1`, appFilter)

	var sum TrackingSummary
	sum.AppSlug = appSlug
	sum.Days = days

	// 顶部概览
	row := s.pool.QueryRow(ctx, `
		SELECT COUNT(*),
		       COUNT(DISTINCT te.device_id),
		       COUNT(*) FILTER (WHERE te.license_status = 'pro'),
		       COUNT(*) FILTER (WHERE te.license_status = 'free')
		`+where, args...)
	if err := row.Scan(&sum.Totals.Sessions, &sum.Totals.ActiveDevices,
		&sum.Totals.PaidSessions, &sum.Totals.FreeSessions); err != nil {
		return nil, err
	}

	// 每日会话趋势（补齐窗口内零值日期）
	dailyRows, err := s.pool.Query(ctx, `
		SELECT to_char(DATE_TRUNC('day', te.received_at), 'YYYY-MM-DD') AS day, COUNT(*)
		`+where+`
		GROUP BY 1 ORDER BY 1`, args...)
	if err != nil {
		return nil, err
	}
	defer dailyRows.Close()
	byDay := map[string]int64{}
	for dailyRows.Next() {
		var d string
		var n int64
		if err := dailyRows.Scan(&d, &n); err != nil {
			return nil, err
		}
		byDay[d] = n
	}
	if err := dailyRows.Err(); err != nil {
		return nil, err
	}
	// 从窗口起点到今日补齐零值（本地时区自然日），保证趋势图连续
	for i := 0; i < days; i++ {
		day := start.AddDate(0, 0, i).Format("2006-01-02")
		sum.Daily = append(sum.Daily, DailyCount{Date: day, Sessions: byDay[day]})
	}

	// 分组计数
	group := func(column string) ([]CountBy, error) {
		rows, err := s.pool.Query(ctx, `
			SELECT COALESCE(NULLIF(te.`+column+`, ''), '(unknown)') AS k, COUNT(*)
			`+where+`
			GROUP BY 1 ORDER BY 2 DESC`, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []CountBy{}
		for rows.Next() {
			var c CountBy
			if err := rows.Scan(&c.Key, &c.Count); err != nil {
				return nil, err
			}
			out = append(out, c)
		}
		return out, rows.Err()
	}
	if sum.ByLicense, err = group("license_status"); err != nil {
		return nil, err
	}
	if sum.ByVersion, err = group("version"); err != nil {
		return nil, err
	}
	osRows, err := s.pool.Query(ctx, `
		SELECT
			CASE
				WHEN te.os ~* '(^|[^A-Za-z0-9])(ios|ipados|iphone|ipad)' THEN 'IOS'
				WHEN te.os ~* '(^|[^A-Za-z0-9])android' THEN 'Android'
				WHEN te.os ~* '(^|[^A-Za-z0-9])(macos|darwin|apple|osx|macintosh)([^A-Za-z0-9]|$)|(^|[^A-Za-z0-9])os[ \t\n\f\r\-_]?x([^A-Za-z0-9]|$)|(^|[^A-Za-z0-9])mac[ \t\n\f\r\-_/]?os|(^|[^A-Za-z0-9])mac([^A-Za-z0-9]|$)' THEN 'Apple'
				WHEN te.os ~* '(^|[^A-Za-z0-9])(windows|win32|win64|win10|win11|win7|win8|win)([^A-Za-z0-9]|$)|(^|[^A-Za-z0-9])win[ \t\n\f\r\-_]?(32|64|[0-9]+|x86|x64|arm64)' THEN 'Windows'
				WHEN te.os ~* 'linux|(^|[^A-Za-z0-9])(ubuntu|debian|fedora|arch|centos|redhat|rhel|mint|gentoo|suse|opensuse|manjaro|alpine|deepin|kylin|uos|openeuler|rocky|alma|kali|nixos)([^A-Za-z0-9]|$)' THEN 'Linux'
				ELSE 'Other'
			END AS k,
			COUNT(*)
		`+where+`
		GROUP BY 1 ORDER BY 2 DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer osRows.Close()
	sum.ByOS = []CountBy{}
	for osRows.Next() {
		var c CountBy
		if err := osRows.Scan(&c.Key, &c.Count); err != nil {
			return nil, err
		}
		sum.ByOS = append(sum.ByOS, c)
	}
	if err := osRows.Err(); err != nil {
		return nil, err
	}
	return &sum, nil
}

// TrackingRetention 聚合埋点留存分析（口径与 TrackingSummary 一致）：
//   - cohort 日 = 设备首次活跃日（该设备在 tracking_events 中最早的 received_at 自然日）；
//   - cohort 大小 = 首次活跃于该日的去重设备数；
//   - 留存点 = cohort 日 + retentionDays[N] 当天仍活跃（有事件）的设备数与留存率。
//
// 窗口限制为 cohort 日 >= trackingWindowStart(days)（只看窗口内新增设备）；
// 未到期的留存点（cohort 日 + N 在未来）由 retentionPoints 过滤不返回。
func (s *PostgresStore) TrackingRetention(ctx context.Context, appSlug string, days int) (*TrackingRetention, error) {
	if days < 1 {
		days = 1
	}
	// 按应用过滤时先校验存在（与 Memory 实现一致返回 ErrNotFound）
	if appSlug != "" {
		if _, err := s.GetAppBySlug(ctx, appSlug); err != nil {
			return nil, err
		}
	}
	start := trackingWindowStart(days)
	appFilter := `TRUE`
	args := []any{start}
	if appSlug != "" {
		appFilter = `a.slug = $2`
		args = append(args, appSlug)
	}
	// first_day 用 DATE_TRUNC 取数据服务的自然日（与 TrackingSummary 的日口径一致）；
	// 留存观察点对 cohort 日做 date + N 运算，直接比对每天活跃设备集合。
	// FILTER 子句行数与 store.retentionDays 一一对应（1/3/7/14/30 天）。
	rows, err := s.pool.Query(ctx, `
		WITH first_seen AS (
			SELECT te.device_id,
			       DATE_TRUNC('day', MIN(te.received_at))::date AS first_day
			FROM tracking_events te
			JOIN apps a ON a.id = te.app_id
			WHERE `+appFilter+` AND te.device_id <> ''
			GROUP BY te.device_id
		),
		daily_active AS (
			SELECT DISTINCT te.device_id, DATE_TRUNC('day', te.received_at)::date AS day
			FROM tracking_events te
			JOIN apps a ON a.id = te.app_id
			WHERE `+appFilter+` AND te.device_id <> ''
		)
		SELECT to_char(fs.first_day, 'YYYY-MM-DD') AS day,
		       COUNT(*) AS cohort_size,
		       COUNT(*) FILTER (WHERE EXISTS (
		           SELECT 1 FROM daily_active da
		           WHERE da.device_id = fs.device_id AND da.day = fs.first_day + 1)),
		       COUNT(*) FILTER (WHERE EXISTS (
		           SELECT 1 FROM daily_active da
		           WHERE da.device_id = fs.device_id AND da.day = fs.first_day + 3)),
		       COUNT(*) FILTER (WHERE EXISTS (
		           SELECT 1 FROM daily_active da
		           WHERE da.device_id = fs.device_id AND da.day = fs.first_day + 7)),
		       COUNT(*) FILTER (WHERE EXISTS (
		           SELECT 1 FROM daily_active da
		           WHERE da.device_id = fs.device_id AND da.day = fs.first_day + 14)),
		       COUNT(*) FILTER (WHERE EXISTS (
		           SELECT 1 FROM daily_active da
		           WHERE da.device_id = fs.device_id AND da.day = fs.first_day + 30))
		FROM first_seen fs
		WHERE fs.first_day >= $1
		GROUP BY fs.first_day
		ORDER BY fs.first_day`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	ret := &TrackingRetention{AppSlug: appSlug, Days: days, Cohorts: []RetentionCohort{}}
	byDay := map[string]RetentionCohort{}
	for rows.Next() {
		var (
			dayStr               string
			cohortSize           int64
			d1, d3, d7, d14, d30 int64
			retained             = map[int]int64{}
		)
		if err := rows.Scan(&dayStr, &cohortSize, &d1, &d3, &d7, &d14, &d30); err != nil {
			return nil, err
		}
		retained[1], retained[3], retained[7], retained[14], retained[30] = d1, d3, d7, d14, d30
		byDay[dayStr] = RetentionCohort{
			Date:      dayStr,
			Devices:   cohortSize,
			Retention: retentionPoints(dayStr, cohortSize, retained),
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// 补齐窗口内零 cohort 日期（与 Memory 实现一致，保证表格连续）。
	// 这里也调用 retentionPoints，使零 cohort 行的 retention 契约与 Memory 完全一致。
	for i := 0; i < days; i++ {
		day := start.AddDate(0, 0, i).Format("2006-01-02")
		if c, ok := byDay[day]; ok {
			ret.Cohorts = append(ret.Cohorts, c)
		} else {
			ret.Cohorts = append(ret.Cohorts, RetentionCohort{
				Date:      day,
				Retention: retentionPoints(day, 0, nil),
			})
		}
	}
	return ret, nil
}
