PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS nodes (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  port INTEGER NOT NULL UNIQUE,
  protocol TEXT,
  server TEXT,
  enabled INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS node_runtime (
  node_id TEXT PRIMARY KEY,
  alive INTEGER NOT NULL DEFAULT 0,
  latency_ms INTEGER,
  last_checked_at TEXT,
  fail_count INTEGER NOT NULL DEFAULT 0,
  last_error TEXT,
  FOREIGN KEY(node_id) REFERENCES nodes(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS node_geo (
  node_id TEXT PRIMARY KEY,
  country_code TEXT,
  country_name TEXT,
  region_name TEXT,
  city TEXT,
  asn TEXT,
  provider TEXT,
  updated_at TEXT,
  FOREIGN KEY(node_id) REFERENCES nodes(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS node_groups (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL UNIQUE,
  type TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS node_group_rel (
  node_id TEXT NOT NULL,
  group_id INTEGER NOT NULL,
  PRIMARY KEY (node_id, group_id),
  FOREIGN KEY(node_id) REFERENCES nodes(id) ON DELETE CASCADE,
  FOREIGN KEY(group_id) REFERENCES node_groups(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS proxy_sessions (
  id TEXT PRIMARY KEY,
  node_id TEXT,
  target_host TEXT,
  target_port INTEGER,
  method TEXT,
  status TEXT,
  duration_ms INTEGER,
  error TEXT,
  created_at TEXT NOT NULL,
  FOREIGN KEY(node_id) REFERENCES nodes(id) ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_nodes_enabled ON nodes(enabled);
CREATE INDEX IF NOT EXISTS idx_node_runtime_alive ON node_runtime(alive);
CREATE INDEX IF NOT EXISTS idx_proxy_sessions_created_at ON proxy_sessions(created_at);
