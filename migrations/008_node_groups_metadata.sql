ALTER TABLE node_groups ADD COLUMN port INTEGER;
ALTER TABLE node_groups ADD COLUMN enabled INTEGER NOT NULL DEFAULT 1;
ALTER TABLE node_groups ADD COLUMN strategy TEXT NOT NULL DEFAULT 'random';
ALTER TABLE node_groups ADD COLUMN created_at TEXT;
ALTER TABLE node_groups ADD COLUMN updated_at TEXT;

UPDATE node_groups
SET
  type = CASE WHEN type IS NULL OR type = '' THEN 'proxy_port_group' ELSE type END,
  strategy = CASE WHEN strategy IS NULL OR strategy = '' THEN 'random' ELSE strategy END,
  enabled = COALESCE(enabled, 1),
  created_at = COALESCE(created_at, CURRENT_TIMESTAMP),
  updated_at = COALESCE(updated_at, CURRENT_TIMESTAMP);

CREATE UNIQUE INDEX IF NOT EXISTS idx_node_groups_port ON node_groups(port) WHERE port IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_node_group_rel_group_id ON node_group_rel(group_id);
