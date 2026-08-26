package store

import (
	"context"
	"time"

	"soft-candy/internal/mail"
)

// 以下方法实现 mail.Outbox（邮件持久化队列的 PostgreSQL 存储，schema 见 sql/schema.sql 的 mail_outbox 表）。

// Enqueue 落库一封待发邮件。
func (s *PostgresStore) Enqueue(ctx context.Context, m mail.QueuedMail) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO mail_outbox (to_addr, subject, body) VALUES ($1, $2, $3)`,
		m.To, m.Subject, m.Body)
	return err
}

// ClaimDue 原子领取 next_at <= now 的待发邮件（最多 limit 条），并把其 next_at 推进到
// now + lease 作为租约：多 worker 用 FOR UPDATE SKIP LOCKED 互斥，崩溃后租约到期可被重新认领，
// 既不重复发送也不永久卡死。
func (s *PostgresStore) ClaimDue(ctx context.Context, now time.Time, limit int, lease time.Duration) ([]mail.QueuedMail, error) {
	if limit <= 0 {
		limit = 1
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	rows, err := tx.Query(ctx, `
		SELECT id, to_addr, subject, body, attempts, next_at
		FROM mail_outbox
		WHERE status = 'pending' AND next_at <= $1
		ORDER BY next_at, id
		LIMIT $2
		FOR UPDATE SKIP LOCKED`, now, limit)
	if err != nil {
		return nil, err
	}
	var out []mail.QueuedMail
	var ids []int64
	for rows.Next() {
		var m mail.QueuedMail
		if err := rows.Scan(&m.ID, &m.To, &m.Subject, &m.Body, &m.Attempts, &m.NextAt); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, m)
		ids = append(ids, m.ID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, tx.Commit(ctx)
	}
	// 推进租约，防止本批邮件在发送期间被其他 worker 或崩溃后立即重复认领
	leaseAt := now.Add(lease)
	for _, id := range ids {
		if _, err := tx.Exec(ctx, `UPDATE mail_outbox SET next_at = $2 WHERE id = $1`, id, leaseAt); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

// MarkSent 标记邮件已成功发送。
func (s *PostgresStore) MarkSent(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE mail_outbox SET status = 'sent', sent_at = now() WHERE id = $1`, id)
	return err
}

// MarkFailed 记录一次发送失败：更新累计尝试次数、下次重试时间与错误信息；
// dropped 为 true 时置为终态 dropped（不再重试），否则保持 pending 等待重试。
func (s *PostgresStore) MarkFailed(ctx context.Context, id int64, attempts int, nextAt time.Time, dropped bool, errMsg string) error {
	status := "pending"
	if dropped {
		status = "dropped"
	}
	_, err := s.pool.Exec(ctx,
		`UPDATE mail_outbox SET attempts = $2, next_at = $3, status = $4, last_error = $5 WHERE id = $1`,
		id, attempts, nextAt, status, errMsg)
	return err
}
