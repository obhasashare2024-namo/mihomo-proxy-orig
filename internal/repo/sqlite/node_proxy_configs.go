package sqlite

import (
	"context"
	"strings"
	"time"

	"mihomo-proxy/internal/service"
)

func (r *NodeRepository) ListNodeProxyConfigs(ctx context.Context, ports []int) ([]service.StoredNodeProxyConfig, error) {
	var (
		rows anyRows
		err  error
	)
	if len(ports) == 0 {
		rows, err = r.db.QueryContext(ctx, `SELECT port,node_id,proxy_json FROM node_proxy_configs ORDER BY port ASC`)
	} else {
		holders := make([]string, 0, len(ports))
		args := make([]any, 0, len(ports))
		for _, port := range ports {
			holders = append(holders, "?")
			args = append(args, port)
		}
		query := `SELECT port,node_id,proxy_json FROM node_proxy_configs WHERE port IN (` + strings.Join(holders, ",") + `) ORDER BY port ASC`
		rows, err = r.db.QueryContext(ctx, query, args...)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]service.StoredNodeProxyConfig, 0)
	for rows.Next() {
		var item service.StoredNodeProxyConfig
		if err := rows.Scan(&item.Port, &item.NodeID, &item.ProxyJSON); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *NodeRepository) UpsertNodeProxyConfigs(ctx context.Context, configs []service.StoredNodeProxyConfig) error {
	if len(configs) == 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	const stmt = `
INSERT INTO node_proxy_configs(port,node_id,proxy_json,updated_at)
VALUES(?,?,?,?)
ON CONFLICT(port) DO UPDATE SET
  node_id=excluded.node_id,
  proxy_json=excluded.proxy_json,
  updated_at=excluded.updated_at`
	now := time.Now().UTC().Format(time.RFC3339)
	for _, item := range configs {
		if _, err := tx.ExecContext(ctx, stmt, item.Port, item.NodeID, item.ProxyJSON, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type anyRows interface {
	Close() error
	Err() error
	Next() bool
	Scan(dest ...any) error
}
