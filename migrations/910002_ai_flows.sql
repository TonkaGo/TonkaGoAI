-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS ai_flows (
    id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name          TEXT NOT NULL,
    enabled       BOOLEAN NOT NULL DEFAULT true,
    trigger_type  TEXT NOT NULL DEFAULT 'manual',
    trigger_data  JSONB NOT NULL DEFAULT '{}'::jsonb,
    steps         JSONB NOT NULL DEFAULT '[]'::jsonb,
    last_run_at   TIMESTAMPTZ,
    last_status   TEXT NOT NULL DEFAULT '',
    last_message  TEXT NOT NULL DEFAULT '',
    next_run_at   TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS ai_flows;
-- +goose StatementEnd
