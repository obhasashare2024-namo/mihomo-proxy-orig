package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"mihomo-proxy/internal/domain"
	"mihomo-proxy/internal/service"

	_ "modernc.org/sqlite"
)

type NodeRepository struct {
	db                    *sql.DB
	proxySessionsRepairMu sync.Mutex
}

func NewNodeRepository(dbPath string) (*NodeRepository, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite failed: %w", err)
	}
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite failed: %w", err)
	}
	if err := ensureSchema(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &NodeRepository{db: db}, nil
}

func (r *NodeRepository) Close() error {
	return r.db.Close()
}

func (r *NodeRepository) ListNodes(ctx context.Context) ([]domain.Node, error) {
	const q = `
SELECT n.id,n.name,n.port,n.protocol,n.server,
       CASE WHEN n.enabled=1 AND COALESCE(s.enabled,1)=1 THEN 1 ELSE 0 END AS enabled,
       n.source_subscription_id,COALESCE(s.name,'') AS source_subscription_name,COALESCE(s.enabled,1) AS source_subscription_enabled,
       COALESCE(nr.alive,0) AS alive,nr.latency_ms,nr.last_checked_at,
       ng.country_code,ng.country_name,ng.region_name,ng.city,ng.asn,ng.provider
FROM nodes n
LEFT JOIN subscriptions s ON s.id=n.source_subscription_id
LEFT JOIN node_runtime nr ON nr.node_id=n.id
LEFT JOIN node_geo ng ON ng.node_id=n.id
ORDER BY n.port ASC`
	rows, err := r.db.QueryContext(ctx, q)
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

func (r *NodeRepository) RandomEnabledNode(ctx context.Context) (*domain.Node, error) {
	const q = `
SELECT n.id,n.name,n.port,n.protocol,n.server,
       CASE WHEN n.enabled=1 AND COALESCE(s.enabled,1)=1 THEN 1 ELSE 0 END AS enabled,
       n.source_subscription_id,COALESCE(s.name,'') AS source_subscription_name,COALESCE(s.enabled,1) AS source_subscription_enabled,
       COALESCE(nr.alive,0) AS alive,nr.latency_ms,nr.last_checked_at,
       ng.country_code,ng.country_name,ng.region_name,ng.city,ng.asn,ng.provider
FROM nodes n
LEFT JOIN subscriptions s ON s.id=n.source_subscription_id
LEFT JOIN node_runtime nr ON nr.node_id=n.id
LEFT JOIN node_geo ng ON ng.node_id=n.id
WHERE n.enabled=1 AND COALESCE(s.enabled,1)=1
ORDER BY RANDOM()
LIMIT 1`
	row := r.db.QueryRowContext(ctx, q)
	n, err := scanNodeRow(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &n, nil
}

func (r *NodeRepository) GetNodeByPort(ctx context.Context, port int) (*domain.Node, error) {
	const q = `
SELECT n.id,n.name,n.port,n.protocol,n.server,
       CASE WHEN n.enabled=1 AND COALESCE(s.enabled,1)=1 THEN 1 ELSE 0 END AS enabled,
       n.source_subscription_id,COALESCE(s.name,'') AS source_subscription_name,COALESCE(s.enabled,1) AS source_subscription_enabled,
       COALESCE(nr.alive,0) AS alive,nr.latency_ms,nr.last_checked_at,
       ng.country_code,ng.country_name,ng.region_name,ng.city,ng.asn,ng.provider
FROM nodes n
LEFT JOIN subscriptions s ON s.id=n.source_subscription_id
LEFT JOIN node_runtime nr ON nr.node_id=n.id
LEFT JOIN node_geo ng ON ng.node_id=n.id
WHERE n.port=? AND n.enabled=1 AND COALESCE(s.enabled,1)=1
LIMIT 1`

	row := r.db.QueryRowContext(ctx, q, port)
	n, err := scanNodeRow(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &n, nil
}

func (r *NodeRepository) GetNode(ctx context.Context, id string) (*domain.Node, error) {
	const q = `
SELECT n.id,n.name,n.port,n.protocol,n.server,
       CASE WHEN n.enabled=1 AND COALESCE(s.enabled,1)=1 THEN 1 ELSE 0 END AS enabled,
       n.source_subscription_id,COALESCE(s.name,'') AS source_subscription_name,COALESCE(s.enabled,1) AS source_subscription_enabled,
       COALESCE(nr.alive,0) AS alive,nr.latency_ms,nr.last_checked_at,
       ng.country_code,ng.country_name,ng.region_name,ng.city,ng.asn,ng.provider
FROM nodes n
LEFT JOIN subscriptions s ON s.id=n.source_subscription_id
LEFT JOIN node_runtime nr ON nr.node_id=n.id
LEFT JOIN node_geo ng ON ng.node_id=n.id
WHERE n.id=?
LIMIT 1`
	row := r.db.QueryRowContext(ctx, q, id)
	n, err := scanNodeRow(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &n, nil
}

func (r *NodeRepository) ListUsedPorts(ctx context.Context) ([]int, error) {
	const q = `SELECT port FROM nodes ORDER BY port ASC`
	rows, err := r.db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]int, 0)
	for rows.Next() {
		var p int
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *NodeRepository) UpsertNodes(ctx context.Context, nodes []service.ImportedNodeRecord) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	now := time.Now().UTC().Format(time.RFC3339)
	const upsertNode = `
INSERT INTO nodes(id,name,port,protocol,server,enabled,source_subscription_id,created_at,updated_at)
VALUES(?,?,?,?,?,?,?,?,?)
ON CONFLICT(port) DO UPDATE SET
  id=excluded.id,
  name=excluded.name,
  protocol=excluded.protocol,
  server=excluded.server,
  enabled=excluded.enabled,
  source_subscription_id=excluded.source_subscription_id,
  updated_at=excluded.updated_at`
	const upsertRuntime = `
INSERT INTO node_runtime(node_id,alive,latency_ms,last_checked_at,fail_count,last_error)
VALUES(?,0,NULL,NULL,0,NULL)
ON CONFLICT(node_id) DO NOTHING`
	const upsertProxyConfig = `
INSERT INTO node_proxy_configs(port,node_id,proxy_json,updated_at)
VALUES(?,?,?,?)
ON CONFLICT(port) DO UPDATE SET
  node_id=excluded.node_id,
  proxy_json=excluded.proxy_json,
  updated_at=excluded.updated_at`

	for _, item := range nodes {
		n := item.Node
		enabled := 0
		if n.Enabled {
			enabled = 1
		}
		if _, err := tx.ExecContext(ctx, upsertNode, n.ID, n.Name, n.Port, n.Protocol, n.Server, enabled, nullIfBlank(n.SourceSubscriptionID), now, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, upsertRuntime, n.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, upsertProxyConfig, n.Port, n.ID, item.ProxyConfigJSON, now); err != nil {
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	return nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanNode(s scanner) (domain.Node, error) {
	var n domain.Node
	var enabledInt int
	var aliveInt int
	var sourceSubscriptionID sql.NullString
	var sourceSubscriptionName sql.NullString
	var sourceSubscriptionEnabled int
	var latency sql.NullInt64
	var lastCheckedAt sql.NullString
	var countryCode sql.NullString
	var countryName sql.NullString
	var regionName sql.NullString
	var city sql.NullString
	var asn sql.NullString
	var provider sql.NullString
	if err := s.Scan(&n.ID, &n.Name, &n.Port, &n.Protocol, &n.Server, &enabledInt, &sourceSubscriptionID, &sourceSubscriptionName, &sourceSubscriptionEnabled, &aliveInt, &latency, &lastCheckedAt, &countryCode, &countryName, &regionName, &city, &asn, &provider); err != nil {
		return domain.Node{}, err
	}
	n.Enabled = enabledInt == 1
	n.SourceSubscriptionID = sourceSubscriptionID.String
	n.SourceSubscriptionName = sourceSubscriptionName.String
	n.SourceSubscriptionEnabled = sourceSubscriptionEnabled == 1
	n.Alive = aliveInt == 1
	if latency.Valid {
		v := int(latency.Int64)
		n.LatencyMS = &v
	}
	if lastCheckedAt.Valid {
		if t, err := time.Parse(time.RFC3339, lastCheckedAt.String); err == nil {
			n.LastCheckedAt = &t
		}
	}
	n.CountryCode = countryCode.String
	n.CountryName = countryName.String
	n.RegionName = regionName.String
	n.City = city.String
	n.ASN = asn.String
	n.Provider = provider.String
	return n, nil
}

func nullIfBlank(value string) any {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return value
}

func scanNodeRow(row *sql.Row) (domain.Node, error) {
	return scanNode(row)
}
