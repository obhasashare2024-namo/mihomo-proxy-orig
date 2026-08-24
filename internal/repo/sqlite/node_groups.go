package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"mihomo-proxy/internal/domain"
	"mihomo-proxy/internal/service"
)

func (r *NodeRepository) ListNodeGroups(ctx context.Context) ([]domain.NodeGroup, error) {
	const q = `
SELECT
  g.id,
  g.name,
  g.type,
  COALESCE(g.port, 0),
  COALESCE(g.enabled, 1),
  COALESCE(g.strategy, 'random'),
  COUNT(rel.node_id) AS node_count,
  COALESCE(SUM(CASE WHEN n.enabled = 1 AND COALESCE(s.enabled,1) = 1 THEN 1 ELSE 0 END), 0) AS enabled_node_count,
  COALESCE(SUM(CASE WHEN n.enabled = 1 AND COALESCE(s.enabled,1) = 1 AND COALESCE(nr.alive,0) = 1 THEN 1 ELSE 0 END), 0) AS alive_node_count,
  g.created_at,
  g.updated_at
FROM node_groups g
LEFT JOIN node_group_rel rel ON rel.group_id = g.id
LEFT JOIN nodes n ON n.id = rel.node_id
LEFT JOIN subscriptions s ON s.id = n.source_subscription_id
LEFT JOIN node_runtime nr ON nr.node_id = n.id
GROUP BY g.id, g.name, g.type, g.port, g.enabled, g.strategy, g.created_at, g.updated_at
ORDER BY g.created_at DESC, g.id DESC`

	rows, err := r.db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.NodeGroup, 0)
	for rows.Next() {
		group, err := scanNodeGroup(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, group)
	}
	return out, rows.Err()
}

func (r *NodeRepository) GetNodeGroup(ctx context.Context, id int) (*domain.NodeGroup, error) {
	const q = `
SELECT
  g.id,
  g.name,
  g.type,
  COALESCE(g.port, 0),
  COALESCE(g.enabled, 1),
  COALESCE(g.strategy, 'random'),
  COUNT(rel.node_id) AS node_count,
  COALESCE(SUM(CASE WHEN n.enabled = 1 AND COALESCE(s.enabled,1) = 1 THEN 1 ELSE 0 END), 0) AS enabled_node_count,
  COALESCE(SUM(CASE WHEN n.enabled = 1 AND COALESCE(s.enabled,1) = 1 AND COALESCE(nr.alive,0) = 1 THEN 1 ELSE 0 END), 0) AS alive_node_count,
  g.created_at,
  g.updated_at
FROM node_groups g
LEFT JOIN node_group_rel rel ON rel.group_id = g.id
LEFT JOIN nodes n ON n.id = rel.node_id
LEFT JOIN subscriptions s ON s.id = n.source_subscription_id
LEFT JOIN node_runtime nr ON nr.node_id = n.id
WHERE g.id = ?
GROUP BY g.id, g.name, g.type, g.port, g.enabled, g.strategy, g.created_at, g.updated_at
LIMIT 1`

	row := r.db.QueryRowContext(ctx, q, id)
	group, err := scanNodeGroup(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return &group, nil
}

func (r *NodeRepository) GetNodeGroupByPort(ctx context.Context, port int) (*domain.NodeGroup, error) {
	const q = `
SELECT
  g.id,
  g.name,
  g.type,
  COALESCE(g.port, 0),
  COALESCE(g.enabled, 1),
  COALESCE(g.strategy, 'random'),
  COUNT(rel.node_id) AS node_count,
  COALESCE(SUM(CASE WHEN n.enabled = 1 AND COALESCE(s.enabled,1) = 1 THEN 1 ELSE 0 END), 0) AS enabled_node_count,
  COALESCE(SUM(CASE WHEN n.enabled = 1 AND COALESCE(s.enabled,1) = 1 AND COALESCE(nr.alive,0) = 1 THEN 1 ELSE 0 END), 0) AS alive_node_count,
  g.created_at,
  g.updated_at
FROM node_groups g
LEFT JOIN node_group_rel rel ON rel.group_id = g.id
LEFT JOIN nodes n ON n.id = rel.node_id
LEFT JOIN subscriptions s ON s.id = n.source_subscription_id
LEFT JOIN node_runtime nr ON nr.node_id = n.id
WHERE g.port = ? AND COALESCE(g.enabled, 1) = 1
GROUP BY g.id, g.name, g.type, g.port, g.enabled, g.strategy, g.created_at, g.updated_at
LIMIT 1`

	row := r.db.QueryRowContext(ctx, q, port)
	group, err := scanNodeGroup(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return &group, nil
}

func (r *NodeRepository) CreateNodeGroup(ctx context.Context, group domain.NodeGroup) (*domain.NodeGroup, error) {
	const q = `
INSERT INTO node_groups(name,type,port,enabled,strategy,created_at,updated_at)
VALUES(?,?,?,?,?,?,?)`
	enabled := 0
	if group.Enabled {
		enabled = 1
	}
	result, err := r.db.ExecContext(
		ctx,
		q,
		group.Name,
		nullIfBlank(firstNonEmpty(group.Type, service.NodeGroupTypeProxyPortGroup)),
		zeroAsNull(group.Port),
		enabled,
		firstNonEmpty(strings.TrimSpace(group.Strategy), service.NodeGroupStrategyRandom),
		group.CreatedAt.UTC().Format(time.RFC3339),
		group.UpdatedAt.UTC().Format(time.RFC3339),
	)
	if err != nil {
		return nil, wrapNodeGroupRepoErr(err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return nil, err
	}
	return r.GetNodeGroup(ctx, int(id))
}

func (r *NodeRepository) UpdateNodeGroup(ctx context.Context, group domain.NodeGroup) (*domain.NodeGroup, error) {
	const q = `
UPDATE node_groups
SET name=?, type=?, port=?, enabled=?, strategy=?, updated_at=?
WHERE id=?`
	enabled := 0
	if group.Enabled {
		enabled = 1
	}
	_, err := r.db.ExecContext(
		ctx,
		q,
		group.Name,
		nullIfBlank(firstNonEmpty(group.Type, service.NodeGroupTypeProxyPortGroup)),
		zeroAsNull(group.Port),
		enabled,
		firstNonEmpty(strings.TrimSpace(group.Strategy), service.NodeGroupStrategyRandom),
		group.UpdatedAt.UTC().Format(time.RFC3339),
		group.ID,
	)
	if err != nil {
		return nil, wrapNodeGroupRepoErr(err)
	}
	return r.GetNodeGroup(ctx, group.ID)
}

func (r *NodeRepository) DeleteNodeGroup(ctx context.Context, id int) error {
	const q = `DELETE FROM node_groups WHERE id=?`
	_, err := r.db.ExecContext(ctx, q, id)
	return err
}

func (r *NodeRepository) ListNodeGroupNodeIDs(ctx context.Context, id int) ([]string, error) {
	const q = `
SELECT rel.node_id, COALESCE(n.port, 0)
FROM node_group_rel rel
LEFT JOIN nodes n ON n.id = rel.node_id
WHERE rel.group_id = ?
ORDER BY COALESCE(n.port, 0) ASC, rel.node_id ASC`

	rows, err := r.db.QueryContext(ctx, q, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]string, 0)
	for rows.Next() {
		var nodeID string
		var port int
		if err := rows.Scan(&nodeID, &port); err != nil {
			return nil, err
		}
		out = append(out, nodeID)
	}
	return out, rows.Err()
}

func (r *NodeRepository) ListRoutableNodesByGroupID(ctx context.Context, id int) ([]domain.Node, error) {
	const q = `
SELECT n.id,n.name,n.port,n.protocol,n.server,
       CASE WHEN n.enabled=1 AND COALESCE(s.enabled,1)=1 THEN 1 ELSE 0 END AS enabled,
       n.source_subscription_id,COALESCE(s.name,'') AS source_subscription_name,COALESCE(s.enabled,1) AS source_subscription_enabled,
       COALESCE(nr.alive,0) AS alive,nr.latency_ms,nr.last_checked_at,
       ng.country_code,ng.country_name,ng.region_name,ng.city,ng.asn,ng.provider
FROM node_group_rel rel
JOIN nodes n ON n.id = rel.node_id
LEFT JOIN subscriptions s ON s.id=n.source_subscription_id
LEFT JOIN node_runtime nr ON nr.node_id=n.id
LEFT JOIN node_geo ng ON ng.node_id=n.id
WHERE rel.group_id = ? AND n.enabled=1 AND COALESCE(s.enabled,1)=1
ORDER BY COALESCE(n.port, 0) ASC, n.id ASC`

	rows, err := r.db.QueryContext(ctx, q, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.Node, 0)
	for rows.Next() {
		node, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, node)
	}
	return out, rows.Err()
}

func (r *NodeRepository) GetNodeGroupUsageSummary(ctx context.Context, id int, startAt time.Time) (domain.NodeGroupUsageSummary, error) {
	const q = `
SELECT
	COUNT(ps.id) AS request_count,
	COALESCE(SUM(CASE WHEN ps.status='success' THEN 1 ELSE 0 END), 0) AS success_count,
	COALESCE(SUM(CASE WHEN ps.status='success' THEN 0 ELSE 1 END), 0) AS failure_count,
	MAX(ps.created_at) AS last_used_at
FROM proxy_sessions ps
WHERE ps.node_group_id = ? AND ps.created_at >= ?`

	var summary domain.NodeGroupUsageSummary
	var lastUsedAt sql.NullString
	err := r.db.QueryRowContext(ctx, q, id, startAt.UTC().Format(time.RFC3339)).Scan(
		&summary.RequestCount,
		&summary.SuccessCount,
		&summary.FailureCount,
		&lastUsedAt,
	)
	if err != nil {
		return domain.NodeGroupUsageSummary{}, err
	}
	if lastUsedAt.Valid {
		if t, err := time.Parse(time.RFC3339, lastUsedAt.String); err == nil {
			summary.LastUsedAt = &t
		}
	}
	return summary, nil
}

func (r *NodeRepository) ListNodeGroupNodeUsageStats(ctx context.Context, id int, startAt time.Time) ([]domain.NodeGroupNodeUsageStat, error) {
	const q = `
SELECT
	n.id AS node_id,
	n.port AS node_port,
	COUNT(ps.id) AS request_count,
	COALESCE(SUM(CASE WHEN ps.id IS NOT NULL AND ps.status='success' THEN 1 ELSE 0 END), 0) AS success_count,
	COALESCE(SUM(CASE WHEN ps.id IS NOT NULL AND ps.status<>'success' THEN 1 ELSE 0 END), 0) AS failure_count,
	MAX(ps.created_at) AS last_used_at
FROM node_group_rel rel
JOIN nodes n ON n.id = rel.node_id
LEFT JOIN proxy_sessions ps
	ON ps.node_id = n.id
	AND ps.node_group_id = rel.group_id
	AND ps.created_at >= ?
WHERE rel.group_id = ?
GROUP BY n.id, n.port
ORDER BY COALESCE(n.port, 0) ASC, n.id ASC`

	rows, err := r.db.QueryContext(ctx, q, startAt.UTC().Format(time.RFC3339), id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]domain.NodeGroupNodeUsageStat, 0)
	for rows.Next() {
		var item domain.NodeGroupNodeUsageStat
		var lastUsedAt sql.NullString
		if err := rows.Scan(
			&item.NodeID,
			&item.NodePort,
			&item.RequestCount,
			&item.SuccessCount,
			&item.FailureCount,
			&lastUsedAt,
		); err != nil {
			return nil, err
		}
		if lastUsedAt.Valid {
			if t, err := time.Parse(time.RFC3339, lastUsedAt.String); err == nil {
				item.LastUsedAt = &t
			}
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *NodeRepository) ListRecentNodeGroupRoutes(ctx context.Context, id int, limit int) ([]domain.ProxySession, error) {
	if limit <= 0 {
		limit = 8
	}
	const q = `
SELECT
	ps.id,ps.node_id,COALESCE(n.name,''),COALESCE(n.port,0),
	COALESCE(ps.node_group_id,0),COALESCE(g.name,''),COALESCE(ps.route_port,0),COALESCE(ps.node_group_strategy,''),COALESCE(ps.client_key,''),
	ps.protocol,ps.target_host,ps.target_port,
	ps.method,ps.status,ps.status_code,ps.duration_ms,ps.request_bytes,ps.response_bytes,ps.total_bytes,
	ps.error,ps.created_at,ps.ended_at
FROM proxy_sessions ps
LEFT JOIN nodes n ON n.id = ps.node_id
LEFT JOIN node_groups g ON g.id = ps.node_group_id
WHERE ps.node_group_id = ?
ORDER BY ps.created_at DESC, ps.id DESC
LIMIT ?`

	rows, err := r.db.QueryContext(ctx, q, id, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]domain.ProxySession, 0, limit)
	for rows.Next() {
		item, err := scanProxySession(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *NodeRepository) ReplaceNodeGroupNodes(ctx context.Context, id int, nodeIDs []string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	if _, err := tx.ExecContext(ctx, `DELETE FROM node_group_rel WHERE group_id=?`, id); err != nil {
		return err
	}
	slices.Sort(nodeIDs)
	const q = `INSERT INTO node_group_rel(node_id, group_id) VALUES(?, ?)`
	for _, nodeID := range nodeIDs {
		if _, err := tx.ExecContext(ctx, q, nodeID, id); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE node_groups SET updated_at=? WHERE id=?`, time.Now().UTC().Format(time.RFC3339), id); err != nil {
		return err
	}
	return tx.Commit()
}

func scanNodeGroup(s scanner) (domain.NodeGroup, error) {
	var group domain.NodeGroup
	var enabledInt int
	var createdAt sql.NullString
	var updatedAt sql.NullString
	if err := s.Scan(
		&group.ID,
		&group.Name,
		&group.Type,
		&group.Port,
		&enabledInt,
		&group.Strategy,
		&group.NodeCount,
		&group.EnabledNodeCount,
		&group.AliveNodeCount,
		&createdAt,
		&updatedAt,
	); err != nil {
		return domain.NodeGroup{}, err
	}
	group.Enabled = enabledInt == 1
	if createdAt.Valid {
		if t, err := time.Parse(time.RFC3339, createdAt.String); err == nil {
			group.CreatedAt = t
		}
	}
	if updatedAt.Valid {
		if t, err := time.Parse(time.RFC3339, updatedAt.String); err == nil {
			group.UpdatedAt = t
		}
	}
	return group, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			return value
		}
	}
	return ""
}

func wrapNodeGroupRepoErr(err error) error {
	if err == nil {
		return nil
	}
	if strings.Contains(strings.ToLower(err.Error()), "unique constraint failed: node_groups.name") {
		return fmt.Errorf("分组名称已存在")
	}
	if strings.Contains(strings.ToLower(err.Error()), "unique constraint failed: node_groups.port") {
		return fmt.Errorf("分组端口已存在")
	}
	return err
}
