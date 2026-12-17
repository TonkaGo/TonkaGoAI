-- +goose Up
-- Automations run with the rights of their owner (the studio user who
-- saved them last) instead of a self-declared admin identity. Flows
-- without an owner do not run until they are saved again.
ALTER TABLE ai_flows ADD COLUMN IF NOT EXISTS owner_user_id BIGINT;

-- +goose Down
ALTER TABLE ai_flows DROP COLUMN IF EXISTS owner_user_id;
