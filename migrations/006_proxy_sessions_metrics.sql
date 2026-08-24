ALTER TABLE proxy_sessions ADD COLUMN protocol TEXT;
ALTER TABLE proxy_sessions ADD COLUMN status_code INTEGER;
ALTER TABLE proxy_sessions ADD COLUMN request_bytes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE proxy_sessions ADD COLUMN response_bytes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE proxy_sessions ADD COLUMN total_bytes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE proxy_sessions ADD COLUMN ended_at TEXT;

CREATE INDEX IF NOT EXISTS idx_proxy_sessions_node_created_at ON proxy_sessions(node_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_proxy_sessions_protocol_created_at ON proxy_sessions(protocol, created_at DESC);
