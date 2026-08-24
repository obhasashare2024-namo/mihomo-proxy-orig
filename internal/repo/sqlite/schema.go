package sqlite

import (
	"database/sql"
	"fmt"
	"time"

	"mihomo-proxy/internal/service"
)

func ensureSchema(db *sql.DB) error {
	stmts := []string{
		`PRAGMA foreign_keys = ON;`,
		`PRAGMA busy_timeout = 5000;`,
		`PRAGMA journal_mode = WAL;`,
		`CREATE TABLE IF NOT EXISTS nodes (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			port INTEGER NOT NULL UNIQUE,
			protocol TEXT,
			server TEXT,
			enabled INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS node_runtime (
			node_id TEXT PRIMARY KEY,
			alive INTEGER NOT NULL DEFAULT 0,
			latency_ms INTEGER,
			last_checked_at TEXT,
			fail_count INTEGER NOT NULL DEFAULT 0,
			last_error TEXT,
			FOREIGN KEY(node_id) REFERENCES nodes(id) ON DELETE CASCADE
		);`,
		`CREATE TABLE IF NOT EXISTS node_geo (
			node_id TEXT PRIMARY KEY,
			country_code TEXT,
			country_name TEXT,
			region_name TEXT,
			city TEXT,
			asn TEXT,
			provider TEXT,
			updated_at TEXT,
			FOREIGN KEY(node_id) REFERENCES nodes(id) ON DELETE CASCADE
		);`,
		`CREATE TABLE IF NOT EXISTS node_proxy_configs (
			port INTEGER PRIMARY KEY,
			node_id TEXT NOT NULL,
			proxy_json TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS node_groups (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL UNIQUE,
			type TEXT NOT NULL DEFAULT 'proxy_port_group',
			port INTEGER,
			enabled INTEGER NOT NULL DEFAULT 1,
			strategy TEXT NOT NULL DEFAULT 'random',
			created_at TEXT,
			updated_at TEXT
		);`,
		`CREATE TABLE IF NOT EXISTS node_group_rel (
			node_id TEXT NOT NULL,
			group_id INTEGER NOT NULL,
			PRIMARY KEY (node_id, group_id),
			FOREIGN KEY(node_id) REFERENCES nodes(id) ON DELETE CASCADE,
			FOREIGN KEY(group_id) REFERENCES node_groups(id) ON DELETE CASCADE
		);`,
		`CREATE TABLE IF NOT EXISTS subscriptions (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			url TEXT NOT NULL UNIQUE,
			enabled INTEGER NOT NULL DEFAULT 1,
			port_start INTEGER NOT NULL,
			port_end INTEGER NOT NULL,
			last_imported_at TEXT,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_subscriptions_enabled ON subscriptions(enabled);`,
		`CREATE TABLE IF NOT EXISTS activity_logs (
			id TEXT PRIMARY KEY,
			title TEXT NOT NULL,
			detail TEXT NOT NULL DEFAULT '',
			tone TEXT NOT NULL DEFAULT 'muted',
			created_at TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_activity_logs_created_at ON activity_logs(created_at DESC);`,
		`CREATE TABLE IF NOT EXISTS system_settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS proxy_sessions (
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
			FOREIGN KEY(node_id) REFERENCES nodes(id) ON DELETE SET NULL
		);`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("ensure schema failed: %w", err)
		}
	}
	if err := ensureColumn(db, "nodes", "source_subscription_id", `ALTER TABLE nodes ADD COLUMN source_subscription_id TEXT REFERENCES subscriptions(id)`); err != nil {
		return err
	}
	if err := ensureColumn(db, "node_groups", "port", `ALTER TABLE node_groups ADD COLUMN port INTEGER`); err != nil {
		return err
	}
	if err := ensureColumn(db, "node_groups", "enabled", `ALTER TABLE node_groups ADD COLUMN enabled INTEGER NOT NULL DEFAULT 1`); err != nil {
		return err
	}
	if err := ensureColumn(db, "node_groups", "strategy", `ALTER TABLE node_groups ADD COLUMN strategy TEXT NOT NULL DEFAULT 'random'`); err != nil {
		return err
	}
	if err := ensureColumn(db, "node_groups", "created_at", `ALTER TABLE node_groups ADD COLUMN created_at TEXT`); err != nil {
		return err
	}
	if err := ensureColumn(db, "node_groups", "updated_at", `ALTER TABLE node_groups ADD COLUMN updated_at TEXT`); err != nil {
		return err
	}
	if err := ensureColumn(db, "proxy_sessions", "protocol", `ALTER TABLE proxy_sessions ADD COLUMN protocol TEXT`); err != nil {
		return err
	}
	if err := ensureColumn(db, "proxy_sessions", "node_group_id", `ALTER TABLE proxy_sessions ADD COLUMN node_group_id INTEGER`); err != nil {
		return err
	}
	if err := ensureColumn(db, "proxy_sessions", "route_port", `ALTER TABLE proxy_sessions ADD COLUMN route_port INTEGER`); err != nil {
		return err
	}
	if err := ensureColumn(db, "proxy_sessions", "node_group_strategy", `ALTER TABLE proxy_sessions ADD COLUMN node_group_strategy TEXT`); err != nil {
		return err
	}
	if err := ensureColumn(db, "proxy_sessions", "client_key", `ALTER TABLE proxy_sessions ADD COLUMN client_key TEXT`); err != nil {
		return err
	}
	if err := ensureColumn(db, "proxy_sessions", "status_code", `ALTER TABLE proxy_sessions ADD COLUMN status_code INTEGER`); err != nil {
		return err
	}
	if err := ensureColumn(db, "proxy_sessions", "request_bytes", `ALTER TABLE proxy_sessions ADD COLUMN request_bytes INTEGER NOT NULL DEFAULT 0`); err != nil {
		return err
	}
	if err := ensureColumn(db, "proxy_sessions", "response_bytes", `ALTER TABLE proxy_sessions ADD COLUMN response_bytes INTEGER NOT NULL DEFAULT 0`); err != nil {
		return err
	}
	if err := ensureColumn(db, "proxy_sessions", "total_bytes", `ALTER TABLE proxy_sessions ADD COLUMN total_bytes INTEGER NOT NULL DEFAULT 0`); err != nil {
		return err
	}
	if err := ensureColumn(db, "proxy_sessions", "ended_at", `ALTER TABLE proxy_sessions ADD COLUMN ended_at TEXT`); err != nil {
		return err
	}
	if err := ensureManualSubscription(db); err != nil {
		return err
	}
	if err := backfillNodeGroupDefaults(db); err != nil {
		return err
	}
	if err := backfillNodeSourceSubscription(db); err != nil {
		return err
	}
	indexStmts := []string{
		`CREATE INDEX IF NOT EXISTS idx_nodes_enabled ON nodes(enabled);`,
		`CREATE INDEX IF NOT EXISTS idx_node_runtime_alive ON node_runtime(alive);`,
		`CREATE INDEX IF NOT EXISTS idx_node_proxy_configs_node_id ON node_proxy_configs(node_id);`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_node_groups_port ON node_groups(port) WHERE port IS NOT NULL;`,
		`CREATE INDEX IF NOT EXISTS idx_node_group_rel_group_id ON node_group_rel(group_id);`,
		`CREATE INDEX IF NOT EXISTS idx_proxy_sessions_created_at ON proxy_sessions(created_at DESC);`,
		`CREATE INDEX IF NOT EXISTS idx_proxy_sessions_node_created_at ON proxy_sessions(node_id, created_at DESC);`,
		`CREATE INDEX IF NOT EXISTS idx_proxy_sessions_group_created_at ON proxy_sessions(node_group_id, created_at DESC);`,
		`CREATE INDEX IF NOT EXISTS idx_proxy_sessions_protocol_created_at ON proxy_sessions(protocol, created_at DESC);`,
	}
	for _, stmt := range indexStmts {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("ensure proxy session index failed: %w", err)
		}
	}
	return nil
}

func backfillNodeGroupDefaults(db *sql.DB) error {
	const q = `
UPDATE node_groups
SET
	type = CASE WHEN type IS NULL OR type = '' THEN 'proxy_port_group' ELSE type END,
	strategy = CASE WHEN strategy IS NULL OR strategy = '' THEN 'random' ELSE strategy END,
	enabled = COALESCE(enabled, 1),
	created_at = COALESCE(created_at, ?),
	updated_at = COALESCE(updated_at, ?)`
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := db.Exec(q, now, now); err != nil {
		return fmt.Errorf("backfill node group defaults failed: %w", err)
	}
	return nil
}

func ensureColumn(db *sql.DB, tableName, columnName, alterSQL string) error {
	rows, err := db.Query(fmt.Sprintf("PRAGMA table_info(%s);", tableName))
	if err != nil {
		return fmt.Errorf("check schema failed: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var cid int
		var name string
		var columnType string
		var notNull int
		var defaultValue sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &pk); err != nil {
			return fmt.Errorf("scan schema failed: %w", err)
		}
		if name == columnName {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read schema failed: %w", err)
	}
	if _, err := db.Exec(alterSQL); err != nil {
		return fmt.Errorf("alter schema failed: %w", err)
	}
	return nil
}

func backfillNodeSourceSubscription(db *sql.DB) error {
	const bindMatched = `
UPDATE nodes
SET source_subscription_id = (
  SELECT s.id
  FROM subscriptions s
  WHERE s.id != ? AND nodes.port BETWEEN s.port_start AND s.port_end
  ORDER BY s.created_at DESC
  LIMIT 1
)
WHERE (nodes.source_subscription_id IS NULL OR nodes.source_subscription_id = '')
  AND 1 = (
    SELECT COUNT(*)
    FROM subscriptions s
    WHERE s.id != ? AND nodes.port BETWEEN s.port_start AND s.port_end
  )`
	if _, err := db.Exec(bindMatched, service.ManualSubscriptionID, service.ManualSubscriptionID); err != nil {
		return fmt.Errorf("backfill node source subscription failed: %w", err)
	}
	const bindManual = `
UPDATE nodes
SET source_subscription_id = ?
WHERE source_subscription_id IS NULL OR source_subscription_id = ''`
	if _, err := db.Exec(bindManual, service.ManualSubscriptionID); err != nil {
		return fmt.Errorf("bind manual subscription failed: %w", err)
	}
	return nil
}

func ensureManualSubscription(db *sql.DB) error {
	const stmt = `
INSERT INTO subscriptions(id,name,url,enabled,port_start,port_end,last_imported_at,created_at,updated_at)
VALUES(?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO NOTHING`
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := db.Exec(
		stmt,
		service.ManualSubscriptionID,
		service.ManualSubscriptionName,
		service.ManualSubscriptionURL,
		1,
		40000,
		55000,
		nil,
		now,
		now,
	); err != nil {
		return fmt.Errorf("ensure manual subscription failed: %w", err)
	}
	return nil
}
