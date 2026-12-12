-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS ai_translation_cache (
    hash        TEXT PRIMARY KEY,
    source_text TEXT NOT NULL,
    source_lang TEXT NOT NULL,
    target_lang TEXT NOT NULL,
    translated  TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS ai_translation_cache;
-- +goose StatementEnd
