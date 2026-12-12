-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS ai_providers (
    key         TEXT PRIMARY KEY,
    config      JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS ai_providers;
-- +goose StatementEnd