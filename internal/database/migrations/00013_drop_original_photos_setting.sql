-- the setting became the /original command
-- +goose Up
-- +goose StatementBegin
ALTER TABLE settings DROP COLUMN IF EXISTS original_photos;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE settings ADD COLUMN original_photos BOOLEAN NOT NULL DEFAULT FALSE;
-- +goose StatementEnd
