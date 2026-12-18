-- +goose Up
-- +goose StatementBegin
-- Theme proposals of the AI theme assistant: the files the model wants
-- to write, the content before (for undo) and the security review. A
-- proposal changes nothing until the user applies it.
CREATE TABLE IF NOT EXISTS ai_theme_proposals (
    id          TEXT PRIMARY KEY,
    user_id     BIGINT NOT NULL,
    document_id BIGINT NOT NULL,
    prompt      TEXT NOT NULL,
    message     TEXT NOT NULL DEFAULT '',
    files       JSONB NOT NULL,
    review      JSONB NOT NULL DEFAULT '{}'::jsonb,
    blocked     BOOLEAN NOT NULL DEFAULT false,
    status      TEXT NOT NULL DEFAULT 'pending',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS ai_theme_proposals_user ON ai_theme_proposals (user_id, created_at DESC);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS ai_theme_proposals;
-- +goose StatementEnd
