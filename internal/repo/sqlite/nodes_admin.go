package sqlite

import (
	"context"
	"strings"
	"time"

	"mihomo-proxy/internal/domain"
	"mihomo-proxy/internal/service"
)

func (r *NodeRepository) ListNodesFiltered(ctx context.Context, filter service.NodeListFilter) ([]domain.Node, error) {
	var sb strings.Builder
	sb.WriteString(`
SELECT n.id,n.name,n.port,n.protocol,n.server,
       CASE WHEN n.enabled=1 AND COALESCE(s.enabled,1)=1 THEN 1 ELSE 0 END AS enabled,
       n.source_subscription_id,COALESCE(s.name,'') AS source_subscription_name,COALESCE(s.enabled,1) AS source_subscription_enabled,
       COALESCE(nr.alive,0) AS alive,nr.latency_ms,nr.last_checked_at,
       ng.country_code,ng.country_name,ng.region_name,ng.city,ng.asn,ng.provider
FROM nodes n
LEFT JOIN subscriptions s ON s.id=n.source_subscription_id
LEFT JOIN node_runtime nr ON nr.node_id=n.id
LEFT JOIN node_geo ng ON ng.node_id=n.id
WHERE 1=1
  AND (n.source_subscription_id IS NULL OR COALESCE(s.enabled,1)=1)`)

	args := make([]any, 0, 4)
	if keyword := strings.TrimSpace(filter.Keyword); keyword != "" {
		sb.WriteString(` AND (n.name LIKE ? OR n.server LIKE ? OR COALESCE(s.name,'') LIKE ?)`)
		like := "%" + keyword + "%"
		args = append(args, like, like, like)
	}
	if location := strings.TrimSpace(filter.Location); location != "" {
		sb.WriteString(` AND (
			COALESCE(ng.country_name,'') LIKE ? OR
			COALESCE(ng.region_name,'') LIKE ? OR
			COALESCE(ng.city,'') LIKE ? OR
			COALESCE(ng.country_code,'') LIKE ?
		)`)
		like := "%" + location + "%"
		args = append(args, like, like, like, like)
	}
	if protocol := strings.TrimSpace(filter.Protocol); protocol != "" {
		sb.WriteString(` AND n.protocol=?`)
		args = append(args, protocol)
	}
	if subscriptionID := strings.TrimSpace(filter.SubscriptionID); subscriptionID != "" {
		sb.WriteString(` AND COALESCE(n.source_subscription_id,'')=?`)
		args = append(args, subscriptionID)
	}
	if filter.Alive != nil {
		sb.WriteString(` AND COALESCE(nr.alive,0) = ?`)
		if *filter.Alive {
			args = append(args, 1)
		} else {
			args = append(args, 0)
		}
	}
	sb.WriteString(` ORDER BY n.port ASC`)

	rows, err := r.db.QueryContext(ctx, sb.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.Node, 0)
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (r *NodeRepository) SetNodeEnabled(ctx context.Context, id string, enabled bool) error {
	const q = `UPDATE nodes SET enabled=?, updated_at=? WHERE id=?`
	value := 0
	if enabled {
		value = 1
	}
	_, err := r.db.ExecContext(ctx, q, value, time.Now().UTC().Format(time.RFC3339), id)
	return err
}

func (r *NodeRepository) DeleteNode(ctx context.Context, id string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	const deleteProxyConfig = `DELETE FROM node_proxy_configs WHERE port = (SELECT port FROM nodes WHERE id=?)`
	if _, err := tx.ExecContext(ctx, deleteProxyConfig, id); err != nil {
		return err
	}
	const deleteNode = `DELETE FROM nodes WHERE id=?`
	if _, err := tx.ExecContext(ctx, deleteNode, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *NodeRepository) UpdateNodeRuntime(ctx context.Context, id string, update service.NodeRuntimeUpdate) error {
	const q = `
INSERT INTO node_runtime(node_id,alive,latency_ms,last_checked_at,fail_count,last_error)
VALUES(?,?,?,?,?,?)
ON CONFLICT(node_id) DO UPDATE SET
  alive=excluded.alive,
  latency_ms=excluded.latency_ms,
  last_checked_at=excluded.last_checked_at,
  fail_count=CASE
    WHEN excluded.alive=1 THEN 0
    ELSE node_runtime.fail_count + 1
  END,
  last_error=excluded.last_error`

	alive := 0
	if update.Alive {
		alive = 1
	}
	var latency any
	if update.LatencyMS != nil {
		latency = *update.LatencyMS
	}
	var lastError any
	if update.LastError != "" {
		lastError = update.LastError
	}
	_, err := r.db.ExecContext(
		ctx,
		q,
		id,
		alive,
		latency,
		update.LastCheckedAt.UTC().Format(time.RFC3339),
		0,
		lastError,
	)
	return err
}

func (r *NodeRepository) UpdateNodeGeo(ctx context.Context, id string, update service.NodeGeoUpdate) error {
	const q = `
INSERT INTO node_geo(node_id,country_code,country_name,region_name,city,asn,provider,updated_at)
VALUES(?,?,?,?,?,?,?,?)
ON CONFLICT(node_id) DO UPDATE SET
  country_code=excluded.country_code,
  country_name=excluded.country_name,
  region_name=excluded.region_name,
  city=excluded.city,
  asn=excluded.asn,
  provider=excluded.provider,
  updated_at=excluded.updated_at`

	_, err := r.db.ExecContext(
		ctx,
		q,
		id,
		nullIfEmpty(update.CountryCode),
		nullIfEmpty(update.CountryName),
		nullIfEmpty(update.RegionName),
		nullIfEmpty(update.City),
		nullIfEmpty(update.ASN),
		nullIfEmpty(update.Provider),
		update.UpdatedAt.UTC().Format(time.RFC3339),
	)
	return err
}

func nullIfEmpty(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return strings.TrimSpace(value)
}
