-- +goose Up
ALTER TABLE ai_panel_log ADD COLUMN shared BOOLEAN NOT NULL DEFAULT false;
CREATE INDEX ai_panel_log_personal ON ai_panel_log (document_id, panel, user_id, id DESC);
CREATE INDEX ai_panel_log_owner ON ai_panel_log (user_id, id DESC);
CREATE INDEX ai_panel_log_expiry ON ai_panel_log (created_at);
INSERT INTO ai_settings (key, value) VALUES ('history_days', '0') ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM ai_settings WHERE key = 'history_days';
DROP INDEX ai_panel_log_expiry;
DROP INDEX ai_panel_log_owner;
DROP INDEX ai_panel_log_personal;
ALTER TABLE ai_panel_log DROP COLUMN shared;
