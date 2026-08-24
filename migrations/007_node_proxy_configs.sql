CREATE TABLE IF NOT EXISTS node_proxy_configs (
  port INTEGER PRIMARY KEY,
  node_id TEXT NOT NULL,
  proxy_json TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_node_proxy_configs_node_id ON node_proxy_configs(node_id);
