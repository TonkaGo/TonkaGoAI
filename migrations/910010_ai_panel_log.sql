-- +goose Up
-- History of the AI assistant in the page editor: who asked for what on
-- which page and what the assistant answered or changed. The studio shows
-- it again when the page is opened; the last entries are the context of
-- the next request. Requests for several areas share one run.
CREATE TABLE IF NOT EXISTS ai_panel_log (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    panel       TEXT NOT NULL,
    document_id BIGINT NOT NULL,
    user_id     BIGINT NOT NULL DEFAULT 0,
    run         TEXT NOT NULL DEFAULT '',
    prompt      TEXT NOT NULL DEFAULT '',
    answer      TEXT NOT NULL DEFAULT '',
    failed      BOOLEAN NOT NULL DEFAULT false,
    proposal_id TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS ai_panel_log_document ON ai_panel_log (document_id, panel, id DESC);

-- +goose Down
DROP TABLE IF EXISTS ai_panel_log;
