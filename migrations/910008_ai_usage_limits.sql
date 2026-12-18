-- +goose Up
-- +goose StatementBegin
-- AI usage per user and feature (one row per successful provider call;
-- tokens from the provider's answer or estimated), usage limits per
-- person, role or everyone and period, and bundle settings such as the
-- code lock (code_admin_only).
CREATE TABLE IF NOT EXISTS ai_usage (
    id             BIGSERIAL PRIMARY KEY,
    user_id        BIGINT NOT NULL,
    feature        TEXT NOT NULL,
    provider       TEXT NOT NULL DEFAULT '',
    model          TEXT NOT NULL DEFAULT '',
    input_tokens   INT NOT NULL DEFAULT 0,
    output_tokens  INT NOT NULL DEFAULT 0,
    images         INT NOT NULL DEFAULT 0,
    estimated      BOOLEAN NOT NULL DEFAULT false,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS ai_usage_user_time ON ai_usage (user_id, created_at);
CREATE INDEX IF NOT EXISTS ai_usage_time ON ai_usage (created_at);

CREATE TABLE IF NOT EXISTS ai_limits (
    id            BIGSERIAL PRIMARY KEY,
    scope         TEXT NOT NULL CHECK (scope IN ('all', 'role', 'user')),
    subject_id    BIGINT NOT NULL DEFAULT 0,
    feature       TEXT NOT NULL DEFAULT '',
    period        TEXT NOT NULL CHECK (period IN ('hour', 'day', 'week', 'month')),
    max_requests  INT NOT NULL DEFAULT 0 CHECK (max_requests >= 0),
    max_tokens    BIGINT NOT NULL DEFAULT 0 CHECK (max_tokens >= 0),
    max_images    INT NOT NULL DEFAULT 0 CHECK (max_images >= 0),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (scope, subject_id, feature, period)
);

CREATE TABLE IF NOT EXISTS ai_settings (
    key         TEXT PRIMARY KEY,
    value       TEXT NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS ai_settings;
DROP TABLE IF EXISTS ai_limits;
DROP TABLE IF EXISTS ai_usage;
-- +goose StatementEnd
