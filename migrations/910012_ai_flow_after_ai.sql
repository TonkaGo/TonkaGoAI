-- +goose Up
-- A flow started by a change that another flow made after an AI step
-- needs the same approval for its effects.
ALTER TABLE ai_flow_events ADD COLUMN after_ai BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE ai_flow_events DROP COLUMN after_ai;
