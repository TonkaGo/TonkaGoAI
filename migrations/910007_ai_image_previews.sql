-- +goose Up
-- +goose StatementBegin
-- Previews of the AI image editing in the studio image editor: the
-- edited image (working size) and a display copy, bound to the user and
-- the asset. "Apply" stores the image as a new asset version through
-- the core host; unapplied previews are dropped after two hours.
CREATE TABLE IF NOT EXISTS ai_image_previews (
    token       TEXT PRIMARY KEY,
    user_id     BIGINT NOT NULL,
    asset_id    BIGINT NOT NULL,
    provider    TEXT NOT NULL DEFAULT '',
    prompt      TEXT NOT NULL DEFAULT '',
    image       BYTEA NOT NULL,
    display     BYTEA NOT NULL,
    width       INT NOT NULL,
    height      INT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS ai_image_previews_created ON ai_image_previews (created_at);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS ai_image_previews;
-- +goose StatementEnd
