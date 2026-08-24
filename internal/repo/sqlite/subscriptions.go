package sqlite

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"mihomo-proxy/internal/domain"
	"mihomo-proxy/internal/service"
)

func (r *NodeRepository) ListSubscriptions(ctx context.Context, filter service.SubscriptionListFilter) ([]domain.Subscription, error) {
	var sb strings.Builder
	sb.WriteString(`
SELECT
  s.id,
  s.name,
  s.url,
  COUNT(n.id) AS node_count,
  s.enabled,
  s.port_start,
  s.port_end,
  s.last_imported_at,
  s.created_at,
  s.updated_at
FROM subscriptions s
LEFT JOIN nodes n ON n.source_subscription_id = s.id
WHERE 1=1`)

	args := make([]any, 0, 3)
	if keyword := strings.TrimSpace(filter.Keyword); keyword != "" {
		sb.WriteString(` AND (s.name LIKE ? OR s.url LIKE ?)`)
		like := "%" + keyword + "%"
		args = append(args, like, like)
	}
	if filter.Enabled != nil {
		sb.WriteString(` AND s.enabled=?`)
		if *filter.Enabled {
			args = append(args, 1)
		} else {
			args = append(args, 0)
		}
	}
	sb.WriteString(`
GROUP BY
  s.id,
  s.name,
  s.url,
  s.enabled,
  s.port_start,
  s.port_end,
  s.last_imported_at,
  s.created_at,
  s.updated_at
ORDER BY
  CASE WHEN s.id = ? THEN 0 ELSE 1 END,
  s.created_at DESC,
  s.name ASC`)

	args = append(args, service.ManualSubscriptionID)

	rows, err := r.db.QueryContext(ctx, sb.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.Subscription, 0)
	for rows.Next() {
		sub, err := scanSubscription(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

func (r *NodeRepository) CreateSubscription(ctx context.Context, sub domain.Subscription) error {
	const q = `
INSERT INTO subscriptions(id,name,url,enabled,port_start,port_end,last_imported_at,created_at,updated_at)
VALUES(?,?,?,?,?,?,?,?,?)`
	enabled := 0
	if sub.Enabled {
		enabled = 1
	}
	var lastImported any
	if sub.LastImportedAt != nil {
		lastImported = sub.LastImportedAt.UTC().Format(time.RFC3339)
	}
	_, err := r.db.ExecContext(
		ctx,
		q,
		sub.ID,
		sub.Name,
		sub.URL,
		enabled,
		sub.PortStart,
		sub.PortEnd,
		lastImported,
		sub.CreatedAt.UTC().Format(time.RFC3339),
		sub.UpdatedAt.UTC().Format(time.RFC3339),
	)
	return err
}

func (r *NodeRepository) GetSubscription(ctx context.Context, id string) (*domain.Subscription, error) {
	const q = `
SELECT
  s.id,
  s.name,
  s.url,
  COUNT(n.id) AS node_count,
  s.enabled,
  s.port_start,
  s.port_end,
  s.last_imported_at,
  s.created_at,
  s.updated_at
FROM subscriptions s
LEFT JOIN nodes n ON n.source_subscription_id = s.id
WHERE s.id=?
GROUP BY
  s.id,
  s.name,
  s.url,
  s.enabled,
  s.port_start,
  s.port_end,
  s.last_imported_at,
  s.created_at,
  s.updated_at
LIMIT 1`
	row := r.db.QueryRowContext(ctx, q, id)
	sub, err := scanSubscription(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return &sub, nil
}

func (r *NodeRepository) SetSubscriptionEnabled(ctx context.Context, id string, enabled bool) error {
	const q = `UPDATE subscriptions SET enabled=?, updated_at=? WHERE id=?`
	value := 0
	if enabled {
		value = 1
	}
	_, err := r.db.ExecContext(ctx, q, value, time.Now().UTC().Format(time.RFC3339), id)
	return err
}

func (r *NodeRepository) DeleteSubscription(ctx context.Context, id string) error {
	const q = `DELETE FROM subscriptions WHERE id=?`
	_, err := r.db.ExecContext(ctx, q, id)
	return err
}

func (r *NodeRepository) DeleteNodesBySubscription(ctx context.Context, id string) (int, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	const deleteProxyConfigs = `DELETE FROM node_proxy_configs WHERE port IN (SELECT port FROM nodes WHERE source_subscription_id=?)`
	if _, err := tx.ExecContext(ctx, deleteProxyConfigs, id); err != nil {
		return 0, err
	}

	const q = `DELETE FROM nodes WHERE source_subscription_id=?`
	result, err := tx.ExecContext(ctx, q, id)
	if err != nil {
		return 0, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return int(affected), nil
}

func (r *NodeRepository) MarkSubscriptionImported(ctx context.Context, id string, importedAt time.Time) error {
	const q = `UPDATE subscriptions SET last_imported_at=?, updated_at=? WHERE id=?`
	now := importedAt.UTC().Format(time.RFC3339)
	_, err := r.db.ExecContext(ctx, q, now, now, id)
	return err
}

func scanSubscription(s scanner) (domain.Subscription, error) {
	var sub domain.Subscription
	var enabledInt int
	var lastImported sql.NullString
	var createdAt string
	var updatedAt string
	if err := s.Scan(
		&sub.ID,
		&sub.Name,
		&sub.URL,
		&sub.NodeCount,
		&enabledInt,
		&sub.PortStart,
		&sub.PortEnd,
		&lastImported,
		&createdAt,
		&updatedAt,
	); err != nil {
		return domain.Subscription{}, err
	}
	sub.Enabled = enabledInt == 1
	if lastImported.Valid {
		if t, err := time.Parse(time.RFC3339, lastImported.String); err == nil {
			sub.LastImportedAt = &t
		}
	}
	if t, err := time.Parse(time.RFC3339, createdAt); err == nil {
		sub.CreatedAt = t
	}
	if t, err := time.Parse(time.RFC3339, updatedAt); err == nil {
		sub.UpdatedAt = t
	}
	return sub, nil
}
