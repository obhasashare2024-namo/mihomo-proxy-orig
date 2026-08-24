package sqlite

import (
	"context"
	"time"

	"mihomo-proxy/internal/domain"
)

func (r *NodeRepository) ListActivityLogs(ctx context.Context, limit int) ([]domain.ActivityLog, error) {
	if limit <= 0 {
		limit = 8
	}

	const q = `
SELECT id,title,detail,tone,created_at
FROM activity_logs
ORDER BY created_at DESC
LIMIT ?`
	rows, err := r.db.QueryContext(ctx, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.ActivityLog, 0, limit)
	for rows.Next() {
		item, err := scanActivityLog(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *NodeRepository) CreateActivityLog(ctx context.Context, item domain.ActivityLog) error {
	const q = `
INSERT INTO activity_logs(id,title,detail,tone,created_at)
VALUES(?,?,?,?,?)`
	_, err := r.db.ExecContext(ctx, q, item.ID, item.Title, item.Detail, item.Tone, item.CreatedAt.UTC().Format(time.RFC3339))
	return err
}

func (r *NodeRepository) DeleteActivityLogsBefore(ctx context.Context, before time.Time) (int, error) {
	const q = `DELETE FROM activity_logs WHERE created_at < ?`
	result, err := r.db.ExecContext(ctx, q, before.UTC().Format(time.RFC3339))
	if err != nil {
		return 0, err
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	return int(deleted), nil
}

func scanActivityLog(s scanner) (domain.ActivityLog, error) {
	var item domain.ActivityLog
	var createdAt string
	if err := s.Scan(&item.ID, &item.Title, &item.Detail, &item.Tone, &createdAt); err != nil {
		return domain.ActivityLog{}, err
	}
	if t, err := time.Parse(time.RFC3339, createdAt); err == nil {
		item.CreatedAt = t
	}
	return item, nil
}
