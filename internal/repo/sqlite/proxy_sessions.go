package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"mihomo-proxy/internal/domain"
	"mihomo-proxy/internal/service"
)

func (r *NodeRepository) CreateProxySession(ctx context.Context, item domain.ProxySession) error {
	run := func() error {
		const q = `
INSERT INTO proxy_sessions(
	id,node_id,node_group_id,route_port,node_group_strategy,client_key,protocol,target_host,target_port,method,status,status_code,
	duration_ms,request_bytes,response_bytes,total_bytes,error,created_at,ended_at
)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`

		var statusCode any
		if item.StatusCode != nil {
			statusCode = *item.StatusCode
		}
		var endedAt any
		if item.EndedAt != nil {
			endedAt = item.EndedAt.UTC().Format(time.RFC3339)
		}

		_, err := r.db.ExecContext(
			ctx,
			q,
			item.ID,
			nullIfBlank(item.NodeID),
			zeroAsNull(item.NodeGroupID),
			zeroAsNull(item.RoutePort),
			nullIfBlank(item.NodeGroupStrategy),
			nullIfBlank(item.ClientKey),
			strings.TrimSpace(item.Protocol),
			nullIfBlank(item.TargetHost),
			zeroAsNull(item.TargetPort),
			nullIfBlank(item.Method),
			strings.TrimSpace(item.Status),
			statusCode,
			item.DurationMS,
			item.RequestBytes,
			item.ResponseBytes,
			item.TotalBytes,
			nullIfBlank(item.Error),
			item.CreatedAt.UTC().Format(time.RFC3339),
			endedAt,
		)
		return err
	}

	if err := run(); err != nil {
		if repairErr := r.repairProxySessionsOnMalformed(ctx, err); repairErr != nil {
			return repairErr
		}
		return run()
	}
	return nil
}

func (r *NodeRepository) DeleteProxySessionsBefore(ctx context.Context, before time.Time) (int, error) {
	run := func() (int, error) {
		const q = `DELETE FROM proxy_sessions WHERE created_at < ?`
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

	deleted, err := run()
	if err != nil {
		if repairErr := r.repairProxySessionsOnMalformed(ctx, err); repairErr != nil {
			return 0, repairErr
		}
		return run()
	}
	return deleted, nil
}

func (r *NodeRepository) ListProxySessions(ctx context.Context, filter service.ProxySessionListFilter) ([]domain.ProxySession, int, error) {
	run := func() ([]domain.ProxySession, int, error) {
		base, args := buildProxySessionsBaseQuery(filter)

		total, err := queryCount(ctx, r.db, "SELECT COUNT(*) FROM ("+base+")", args...)
		if err != nil {
			return nil, 0, err
		}

		page := filter.Page
		pageSize := filter.PageSize
		offset := (page - 1) * pageSize

		rows, err := r.db.QueryContext(ctx, base+` ORDER BY ps.created_at DESC LIMIT ? OFFSET ?`, append(args, pageSize, offset)...)
		if err != nil {
			return nil, 0, err
		}
		defer rows.Close()

		items := make([]domain.ProxySession, 0, pageSize)
		for rows.Next() {
			item, err := scanProxySession(rows)
			if err != nil {
				return nil, 0, err
			}
			items = append(items, item)
		}
		if err := rows.Err(); err != nil {
			return nil, 0, err
		}
		return items, total, nil
	}

	items, total, err := run()
	if err != nil {
		if repairErr := r.repairProxySessionsOnMalformed(ctx, err); repairErr != nil {
			return nil, 0, repairErr
		}
		return run()
	}
	return items, total, nil
}

func (r *NodeRepository) ListNodeUsageStats(ctx context.Context, filter service.NodeUsageFilter) ([]domain.NodeUsageStat, int, error) {
	run := func() ([]domain.NodeUsageStat, int, error) {
		base, args := buildNodeUsageBaseQuery(filter)

		total, err := queryCount(ctx, r.db, "SELECT COUNT(*) FROM ("+base+")", args...)
		if err != nil {
			return nil, 0, err
		}

		page := filter.Page
		pageSize := filter.PageSize
		offset := (page - 1) * pageSize

		rows, err := r.db.QueryContext(ctx, base+` ORDER BY request_count DESC, total_bytes DESC, node_port ASC LIMIT ? OFFSET ?`, append(args, pageSize, offset)...)
		if err != nil {
			return nil, 0, err
		}
		defer rows.Close()

		items := make([]domain.NodeUsageStat, 0, pageSize)
		for rows.Next() {
			item, err := scanNodeUsageStat(rows)
			if err != nil {
				return nil, 0, err
			}
			items = append(items, item)
		}
		if err := rows.Err(); err != nil {
			return nil, 0, err
		}
		return items, total, nil
	}

	items, total, err := run()
	if err != nil {
		if repairErr := r.repairProxySessionsOnMalformed(ctx, err); repairErr != nil {
			return nil, 0, repairErr
		}
		return run()
	}
	return items, total, nil
}

func buildProxySessionsBaseQuery(filter service.ProxySessionListFilter) (string, []any) {
	var sb strings.Builder
	sb.WriteString(`
SELECT
	ps.id,ps.node_id,COALESCE(n.name,''),COALESCE(n.port,0),
	COALESCE(ps.node_group_id,0),COALESCE(g.name,''),COALESCE(ps.route_port,0),COALESCE(ps.node_group_strategy,''),COALESCE(ps.client_key,''),
	ps.protocol,ps.target_host,ps.target_port,
	ps.method,ps.status,ps.status_code,ps.duration_ms,ps.request_bytes,ps.response_bytes,ps.total_bytes,
	ps.error,ps.created_at,ps.ended_at
FROM proxy_sessions ps
LEFT JOIN nodes n ON n.id=ps.node_id
LEFT JOIN node_groups g ON g.id=ps.node_group_id
WHERE 1=1`)

	args := make([]any, 0, 6)
	if nodeID := strings.TrimSpace(filter.NodeID); nodeID != "" {
		sb.WriteString(` AND COALESCE(ps.node_id,'')=?`)
		args = append(args, nodeID)
	}
	if protocol := strings.TrimSpace(filter.Protocol); protocol != "" {
		sb.WriteString(` AND ps.protocol=?`)
		args = append(args, protocol)
	}
	if status := strings.TrimSpace(filter.Status); status != "" {
		sb.WriteString(` AND ps.status=?`)
		args = append(args, status)
	}
	if target := strings.TrimSpace(filter.Target); target != "" {
		like := "%" + target + "%"
		sb.WriteString(` AND COALESCE(ps.target_host,'') LIKE ?`)
		args = append(args, like)
	}
	if filter.StartAt != nil {
		sb.WriteString(` AND ps.created_at>=?`)
		args = append(args, filter.StartAt.UTC().Format(time.RFC3339))
	}
	if filter.EndAt != nil {
		sb.WriteString(` AND ps.created_at<=?`)
		args = append(args, filter.EndAt.UTC().Format(time.RFC3339))
	}
	return sb.String(), args
}

func buildNodeUsageBaseQuery(filter service.NodeUsageFilter) (string, []any) {
	var sb strings.Builder
	sb.WriteString(`
SELECT
	n.id AS node_id,
	n.name AS node_name,
	n.port AS node_port,
	COALESCE(n.protocol,'') AS protocol,
	COALESCE(s.name,'') AS source_subscription_name,
	COUNT(ps.id) AS request_count,
	SUM(CASE WHEN ps.status='success' THEN 1 ELSE 0 END) AS success_count,
	SUM(CASE WHEN ps.status='success' THEN 0 ELSE 1 END) AS failure_count,
	COALESCE(SUM(ps.request_bytes),0) AS request_bytes,
	COALESCE(SUM(ps.response_bytes),0) AS response_bytes,
	COALESCE(SUM(ps.total_bytes),0) AS total_bytes,
	MAX(ps.created_at) AS last_used_at
FROM proxy_sessions ps
JOIN nodes n ON n.id=ps.node_id
LEFT JOIN subscriptions s ON s.id=n.source_subscription_id
WHERE 1=1`)

	args := make([]any, 0, 6)
	if filter.StartAt != nil {
		sb.WriteString(` AND ps.created_at>=?`)
		args = append(args, filter.StartAt.UTC().Format(time.RFC3339))
	} else if filter.Days > 0 {
		cutoff := time.Now().UTC().Add(-time.Duration(filter.Days) * 24 * time.Hour).Format(time.RFC3339)
		sb.WriteString(` AND ps.created_at>=?`)
		args = append(args, cutoff)
	}
	if filter.EndAt != nil {
		sb.WriteString(` AND ps.created_at<=?`)
		args = append(args, filter.EndAt.UTC().Format(time.RFC3339))
	}
	if keyword := strings.TrimSpace(filter.Keyword); keyword != "" {
		like := "%" + keyword + "%"
		sb.WriteString(` AND (n.name LIKE ? OR n.server LIKE ? OR COALESCE(s.name,'') LIKE ?)`)
		args = append(args, like, like, like)
	}
	if subscriptionID := strings.TrimSpace(filter.SubscriptionID); subscriptionID != "" {
		sb.WriteString(` AND COALESCE(n.source_subscription_id,'')=?`)
		args = append(args, subscriptionID)
	}
	sb.WriteString(`
GROUP BY n.id,n.name,n.port,n.protocol,s.name`)
	return sb.String(), args
}

func scanProxySession(s scanner) (domain.ProxySession, error) {
	var item domain.ProxySession
	var nodeID sql.NullString
	var nodeName string
	var nodePort int
	var nodeGroupID int
	var nodeGroupName string
	var routePort int
	var nodeGroupStrategy string
	var clientKey string
	var targetHost sql.NullString
	var targetPort sql.NullInt64
	var method sql.NullString
	var statusCode sql.NullInt64
	var errorText sql.NullString
	var createdAt string
	var endedAt sql.NullString

	if err := s.Scan(
		&item.ID,
		&nodeID,
		&nodeName,
		&nodePort,
		&nodeGroupID,
		&nodeGroupName,
		&routePort,
		&nodeGroupStrategy,
		&clientKey,
		&item.Protocol,
		&targetHost,
		&targetPort,
		&method,
		&item.Status,
		&statusCode,
		&item.DurationMS,
		&item.RequestBytes,
		&item.ResponseBytes,
		&item.TotalBytes,
		&errorText,
		&createdAt,
		&endedAt,
	); err != nil {
		return domain.ProxySession{}, err
	}

	item.NodeID = nodeID.String
	item.NodeName = nodeName
	item.NodePort = nodePort
	item.NodeGroupID = nodeGroupID
	item.NodeGroupName = nodeGroupName
	item.RoutePort = routePort
	item.NodeGroupStrategy = nodeGroupStrategy
	item.ClientKey = clientKey
	item.TargetHost = targetHost.String
	if targetPort.Valid {
		item.TargetPort = int(targetPort.Int64)
	}
	item.Method = method.String
	item.Error = errorText.String
	if statusCode.Valid {
		v := int(statusCode.Int64)
		item.StatusCode = &v
	}
	if t, err := time.Parse(time.RFC3339, createdAt); err == nil {
		item.CreatedAt = t
	}
	if endedAt.Valid {
		if t, err := time.Parse(time.RFC3339, endedAt.String); err == nil {
			item.EndedAt = &t
		}
	}
	return item, nil
}

func scanNodeUsageStat(s scanner) (domain.NodeUsageStat, error) {
	var item domain.NodeUsageStat
	var lastUsedAt sql.NullString
	if err := s.Scan(
		&item.NodeID,
		&item.NodeName,
		&item.NodePort,
		&item.Protocol,
		&item.SourceSubscriptionName,
		&item.RequestCount,
		&item.SuccessCount,
		&item.FailureCount,
		&item.RequestBytes,
		&item.ResponseBytes,
		&item.TotalBytes,
		&lastUsedAt,
	); err != nil {
		return domain.NodeUsageStat{}, err
	}
	if lastUsedAt.Valid {
		if t, err := time.Parse(time.RFC3339, lastUsedAt.String); err == nil {
			item.LastUsedAt = &t
		}
	}
	return item, nil
}

func queryCount(ctx context.Context, db *sql.DB, query string, args ...any) (int, error) {
	var total int
	if err := db.QueryRowContext(ctx, query, args...).Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}

func zeroAsNull(value int) any {
	if value == 0 {
		return nil
	}
	return value
}

func (r *NodeRepository) repairProxySessionsOnMalformed(ctx context.Context, err error) error {
	if !isSQLiteMalformed(err) {
		return err
	}
	if rebuildErr := r.rebuildProxySessionsTable(ctx); rebuildErr != nil {
		return fmt.Errorf("%w; rebuild proxy_sessions failed: %v", err, rebuildErr)
	}
	return nil
}

func (r *NodeRepository) rebuildProxySessionsTable(ctx context.Context) error {
	r.proxySessionsRepairMu.Lock()
	defer r.proxySessionsRepairMu.Unlock()

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	stmts := []string{
		`DROP TABLE IF EXISTS proxy_sessions;`,
		`CREATE TABLE proxy_sessions (
			id TEXT PRIMARY KEY,
			node_id TEXT,
			node_group_id INTEGER,
			route_port INTEGER,
			node_group_strategy TEXT,
			client_key TEXT,
			target_host TEXT,
			target_port INTEGER,
			method TEXT,
			protocol TEXT,
			status TEXT,
			status_code INTEGER,
			duration_ms INTEGER,
			request_bytes INTEGER NOT NULL DEFAULT 0,
			response_bytes INTEGER NOT NULL DEFAULT 0,
			total_bytes INTEGER NOT NULL DEFAULT 0,
			error TEXT,
			created_at TEXT NOT NULL,
			ended_at TEXT,
			FOREIGN KEY(node_id) REFERENCES nodes(id) ON DELETE SET NULL,
			FOREIGN KEY(node_group_id) REFERENCES node_groups(id) ON DELETE SET NULL
		);`,
		`CREATE INDEX idx_proxy_sessions_created_at ON proxy_sessions(created_at DESC);`,
		`CREATE INDEX idx_proxy_sessions_node_created_at ON proxy_sessions(node_id, created_at DESC);`,
		`CREATE INDEX idx_proxy_sessions_group_created_at ON proxy_sessions(node_group_id, created_at DESC);`,
		`CREATE INDEX idx_proxy_sessions_protocol_created_at ON proxy_sessions(protocol, created_at DESC);`,
	}
	for _, stmt := range stmts {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func isSQLiteMalformed(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "database disk image is malformed")
}
