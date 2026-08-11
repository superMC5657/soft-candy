package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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
			`INSERT INTO apps (slug, name, category, tagline, description, price, accent, download_url)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
			app.Slug, app.Name, app.Category, app.Tagline, app.Description,
			app.Price, app.Accent, app.DownloadURL,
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
		SELECT a.id, a.slug, a.name, a.category, a.tagline, a.description, a.price, a.accent, a.download_url, a.on_sale
		FROM apps a %s`, where), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var apps []App
	ids := make([]int64, 0)
	for rows.Next() {
		var a App
		if err := rows.Scan(&a.ID, &a.Slug, &a.Name, &a.Category, &a.Tagline, &a.Description, &a.Price, &a.Accent, &a.DownloadURL, &a.OnSale); err != nil {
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
		`SELECT app_id, title, text FROM app_features WHERE app_id = ANY($1) ORDER BY app_id, position`, ids)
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
		if err := frows.Scan(&appID, &f.Title, &f.Text); err != nil {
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
		`INSERT INTO orders (order_no, app_id, email, price, status)
		 VALUES ($1, $2, $3, $4, 'pending') RETURNING id, created_at`,
		o.OrderNo, o.AppID, o.Email, o.Price,
	).Scan(&o.ID, &o.CreatedAt)
	return err
}

func (s *PostgresStore) GetOrderByNo(ctx context.Context, orderNo string) (*Order, error) {
	var o Order
	err := s.pool.QueryRow(ctx,
		`SELECT o.id, o.order_no, o.app_id, a.slug, a.name, o.email, o.price, o.status, o.created_at, o.paid_at,
		        COALESCE(c.code, '')
		 FROM orders o
		 JOIN apps a ON a.id = o.app_id
		 LEFT JOIN cdks c ON c.order_id = o.id AND c.revoked = FALSE
		 WHERE o.order_no = $1`, orderNo,
	).Scan(&o.ID, &o.OrderNo, &o.AppID, &o.AppSlug, &o.AppName, &o.Email, &o.Price, &o.Status, &o.CreatedAt, &o.PaidAt, &o.CDK)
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

func (s *PostgresStore) CreateCDK(ctx context.Context, orderID, appID int64, code string) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO cdks (code, order_id, app_id, max_devices) VALUES ($1, $2, $3, 2)`,
		code, orderID, appID)
	return err
}

func (s *PostgresStore) GetCDKByOrder(ctx context.Context, orderID int64) (string, error) {
	var code string
	err := s.pool.QueryRow(ctx,
		`SELECT code FROM cdks WHERE order_id = $1 AND revoked = FALSE`, orderID).Scan(&code)
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return code, nil
}

// ---------- 管理后台 ----------

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func (s *PostgresStore) CreateApp(ctx context.Context, app *App) error {
	err := s.pool.QueryRow(ctx,
		`INSERT INTO apps (slug, name, category, tagline, description, price, accent, download_url, on_sale)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id`,
		app.Slug, app.Name, app.Category, app.Tagline, app.Description,
		app.Price, app.Accent, app.DownloadURL, app.OnSale,
	).Scan(&app.ID)
	if isUniqueViolation(err) {
		return ErrDuplicate
	}
	if err != nil {
		return err
	}
	for i, f := range app.Features {
		if _, err := s.pool.Exec(ctx,
			`INSERT INTO app_features (app_id, position, title, text) VALUES ($1, $2, $3, $4)`,
			app.ID, i, f.Title, f.Text); err != nil {
			return err
		}
	}
	return nil
}

func (s *PostgresStore) UpdateApp(ctx context.Context, app *App) error {
	err := s.pool.QueryRow(ctx,
		`UPDATE apps SET name=$2, category=$3, tagline=$4, description=$5, price=$6, accent=$7, download_url=$8, on_sale=$9
		 WHERE slug=$1 RETURNING id`,
		app.Slug, app.Name, app.Category, app.Tagline, app.Description,
		app.Price, app.Accent, app.DownloadURL, app.OnSale,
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
	for i, f := range app.Features {
		if _, err := s.pool.Exec(ctx,
			`INSERT INTO app_features (app_id, position, title, text) VALUES ($1, $2, $3, $4)`,
			app.ID, i, f.Title, f.Text); err != nil {
			return err
		}
	}
	return nil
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
		       COALESCE(c.code, '')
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
		if err := rows.Scan(&o.ID, &o.OrderNo, &o.AppID, &o.AppSlug, &o.AppName, &o.Email, &o.Price, &o.Status, &o.CreatedAt, &o.PaidAt, &o.CDK); err != nil {
			return nil, 0, err
		}
		orders = append(orders, o)
	}
	return orders, total, rows.Err()
}

func (s *PostgresStore) RevokeCDKsByOrder(ctx context.Context, orderID int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE cdks SET revoked = TRUE WHERE order_id = $1`, orderID)
	return err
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

// ---------- 版本分发 ----------

func (s *PostgresStore) PublishVersion(ctx context.Context, v *Version) error {
	err := s.pool.QueryRow(ctx,
		`INSERT INTO app_versions (app_id, version, platform, channel, download_url, notes, force_update)
		 SELECT id, $2, $3, $4, $5, $6, $7 FROM apps WHERE slug = $1
		 RETURNING published_at`,
		v.AppSlug, v.Version, v.Platform, v.Channel, v.DownloadURL, v.Notes, v.ForceUpdate,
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
		SELECT v.version, v.platform, v.channel, v.download_url, v.notes, v.force_update, v.published_at
		FROM app_versions v JOIN apps a ON a.id = v.app_id
		WHERE a.slug = $1 AND v.platform = $2 AND v.channel = $3
		ORDER BY string_to_array(v.version, '.')::int[] DESC
		LIMIT 1`,
		slug, platform, channel,
	).Scan(&v.Version, &v.Platform, &v.Channel, &v.DownloadURL, &v.Notes, &v.ForceUpdate, &v.PublishedAt)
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
		SELECT v.version, v.platform, v.channel, v.download_url, v.notes, v.force_update, v.published_at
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
		if err := rows.Scan(&v.Version, &v.Platform, &v.Channel, &v.DownloadURL, &v.Notes, &v.ForceUpdate, &v.PublishedAt); err != nil {
			return nil, err
		}
		v.AppSlug = slug
		versions = append(versions, v)
	}
	return versions, rows.Err()
}
