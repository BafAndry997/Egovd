-- +goose Up
-- +goose StatementBegin
ALTER TABLE settings ADD COLUMN photo_info BOOLEAN NOT NULL DEFAULT TRUE;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE settings DROP COLUMN IF EXISTS photo_info;
-- +goose StatementEnd
