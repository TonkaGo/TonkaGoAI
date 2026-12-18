-- +goose Up
-- Automations v2: flows are node graphs (n8n style), every run is
-- logged per node, element events are queued losslessly by an after
-- hook and processed by the worker, and field watches remember the last
-- seen values per flow and element.
ALTER TABLE ai_flows ADD COLUMN IF NOT EXISTS graph JSONB;
ALTER TABLE ai_flows ADD COLUMN IF NOT EXISTS description TEXT NOT NULL DEFAULT '';

-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS ai_flow_runs (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    flow_id      BIGINT NOT NULL REFERENCES ai_flows(id) ON DELETE CASCADE,
    mode         TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL DEFAULT '',
    message      TEXT NOT NULL DEFAULT '',
    trigger_data JSONB NOT NULL DEFAULT '{}'::jsonb,
    steps        JSONB NOT NULL DEFAULT '[]'::jsonb,
    started_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at  TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS ai_flow_runs_flow_idx ON ai_flow_runs (flow_id, id DESC);

CREATE TABLE IF NOT EXISTS ai_flow_events (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind        TEXT NOT NULL,
    action      TEXT NOT NULL,
    element_id  BIGINT NOT NULL,
    path        TEXT NOT NULL DEFAULT '',
    actor_id    BIGINT NOT NULL DEFAULT 0,
    origin_flow BIGINT NOT NULL DEFAULT 0,
    depth       INT NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS ai_flow_watch (
    flow_id    BIGINT NOT NULL REFERENCES ai_flows(id) ON DELETE CASCADE,
    element_id BIGINT NOT NULL,
    fingerprint JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (flow_id, element_id)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS ai_flow_watch;
DROP TABLE IF EXISTS ai_flow_events;
DROP TABLE IF EXISTS ai_flow_runs;
ALTER TABLE ai_flows DROP COLUMN IF EXISTS description;
ALTER TABLE ai_flows DROP COLUMN IF EXISTS graph;
-- +goose StatementEnd
