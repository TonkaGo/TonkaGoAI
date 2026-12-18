-- +goose Up
-- Automations listen on the host event bus: the queue keeps the event
-- name, its data and the bus id (duplicate deliveries are ignored).
ALTER TABLE ai_flow_events ADD COLUMN IF NOT EXISTS name TEXT NOT NULL DEFAULT '';
ALTER TABLE ai_flow_events ADD COLUMN IF NOT EXISTS data JSONB NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE ai_flow_events ADD COLUMN IF NOT EXISTS bus_id BIGINT NOT NULL DEFAULT 0;
CREATE UNIQUE INDEX IF NOT EXISTS ai_flow_events_bus_idx ON ai_flow_events (bus_id) WHERE bus_id > 0;

-- +goose Down
DROP INDEX IF EXISTS ai_flow_events_bus_idx;
ALTER TABLE ai_flow_events DROP COLUMN IF EXISTS bus_id;
ALTER TABLE ai_flow_events DROP COLUMN IF EXISTS data;
ALTER TABLE ai_flow_events DROP COLUMN IF EXISTS name;
