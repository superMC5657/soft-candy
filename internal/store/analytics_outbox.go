package store

import (
	"context"
	"time"

	"soft-candy/internal/analytics"
)

// 以下方法实现 analytics.Outbox（埋点失败重试队列的 PostgreSQL 存储，schema 见
// sql/schema.sql 的 analytics_outbox 表；设计见 docs/tracking-design.md §6.1）。

// EnqueueEvent 入队一条待重试埋点事件。
func (s *PostgresStore) EnqueueEvent(ctx context.Context, e analytics.QueuedEvent) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO analytics_outbox (app_id, event_type, device_id, license_status, version, os, arch, event_at, received_at, payload)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		e.AppID, e.EventType, e.DeviceID, e.LicenseStatus, e.Version, e.OS, e.Arch,
		e.EventAt, e.ReceivedAt, e.Payload)
	return err
}

// ClaimDueEvents 原子领取 next_at <= now 的待重试事件（最多 limit 条），并把其 next_at
// 推进到 now + lease 作为租约：多 worker 用 FOR UPDATE SKIP LOCKED 互斥，崩溃后租约
// 到期可被重新认领，既不重复投递也不永久卡死。
func (s *PostgresStore) ClaimDueEvents(ctx context.Context, now time.Time, limit int, lease time.Duration) ([]analytics.QueuedEvent, error) {
	if limit <= 0 {
		limit = 1
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	rows, err := tx.Query(ctx, `
		SELECT id, app_id, event_type, device_id, license_status, version, os, arch, event_at, received_at, payload, attempts, next_at
		FROM analytics_outbox
		WHERE status = 'pending' AND next_at <= $1
		ORDER BY next_at, id
		LIMIT $2
		FOR UPDATE SKIP LOCKED`, now, limit)
	if err != nil {
		return nil, err
	}
	var out []analytics.QueuedEvent
	var ids []int64
	for rows.Next() {
		var e analytics.QueuedEvent
		if err := rows.Scan(&e.ID, &e.AppID, &e.EventType, &e.DeviceID, &e.LicenseStatus,
			&e.Version, &e.OS, &e.Arch, &e.EventAt, &e.ReceivedAt, &e.Payload, &e.Attempts, &e.NextAt); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, e)
		ids = append(ids, e.ID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, tx.Commit(ctx)
	}
	// 推进租约，防止本批事件在投递期间被其他 worker 或崩溃后立即重复认领
	leaseAt := now.Add(lease)
	for _, id := range ids {
		if _, err := tx.Exec(ctx, `UPDATE analytics_outbox SET next_at = $2 WHERE id = $1`, id, leaseAt); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

// MarkEventSent 标记事件已成功落库。
func (s *PostgresStore) MarkEventSent(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE analytics_outbox SET status = 'sent', sent_at = now() WHERE id = $1`, id)
	return err
}

// MarkEventFailed 记录一次投递失败：更新累计尝试次数、下次重试时间与错误信息；
// dropped 为 true 时置为终态 dropped（不再重试），否则保持 pending 等待重试。
func (s *PostgresStore) MarkEventFailed(ctx context.Context, id int64, attempts int, nextAt time.Time, dropped bool, errMsg string) error {
	status := "pending"
	if dropped {
		status = "dropped"
	}
	_, err := s.pool.Exec(ctx,
		`UPDATE analytics_outbox SET attempts = $2, next_at = $3, status = $4, last_error = $5 WHERE id = $1`,
		id, attempts, nextAt, status, errMsg)
	return err
}

// ListAnalyticsOutbox 按状态分页返回排队事件（status 为空返回全部），供管理端查看。
// 不返回 payload 大字段；顺带 join apps 填 AppSlug 便于管理端识别产品。
func (s *PostgresStore) ListAnalyticsOutbox(ctx context.Context, status string, limit, offset int) ([]analytics.QueuedEvent, int, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	where := `WHERE ($1 = '' OR o.status = $1)`
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM analytics_outbox o `+where, status).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := s.pool.Query(ctx, `
		SELECT o.id, a.slug, o.event_type, o.device_id, o.license_status, o.version, o.os, o.arch,
		       o.event_at, o.received_at, o.attempts, o.status, o.next_at, o.last_error, o.created_at, o.sent_at
		FROM analytics_outbox o JOIN apps a ON a.id = o.app_id `+where+`
		ORDER BY o.id DESC
		LIMIT $2 OFFSET $3`, status, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := []analytics.QueuedEvent{}
	for rows.Next() {
		var e analytics.QueuedEvent
		if err := rows.Scan(&e.ID, &e.AppSlug, &e.EventType, &e.DeviceID, &e.LicenseStatus,
			&e.Version, &e.OS, &e.Arch, &e.EventAt, &e.ReceivedAt, &e.Attempts, &e.Status,
			&e.NextAt, &e.LastError, &e.CreatedAt, &e.SentAt); err != nil {
			return nil, 0, err
		}
		out = append(out, e)
	}
	return out, total, rows.Err()
}

// RetryAnalyticsEvent 手动重试事件：dropped 随时可重试；pending 仅在尚未被 worker
// 认领（next_at 未进入租约或退避）时允许重试，避免重置在途租约造成重复投递。
func (s *PostgresStore) RetryAnalyticsEvent(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx,
		`UPDATE analytics_outbox SET status = 'pending', attempts = 0, next_at = now(), last_error = ''
		 WHERE id = $1 AND (status = 'dropped' OR (status = 'pending' AND next_at <= now()))`,
		id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
