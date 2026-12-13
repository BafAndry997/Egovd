-- +goose Up
-- +goose StatementBegin
ALTER TABLE settings ADD COLUMN youtube_quality VARCHAR(10) NOT NULL DEFAULT 'ask';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE settings DROP COLUMN IF EXISTS youtube_quality;
-- +goose StatementEnd
