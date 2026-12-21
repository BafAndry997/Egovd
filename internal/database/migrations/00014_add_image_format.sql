-- the format of the photo as downloaded. where it is set, file_size
-- is of the downloaded photo too, and not of telegram's copy
-- +goose Up
-- +goose StatementBegin
ALTER TABLE media_format ADD COLUMN image_format TEXT;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE media_format DROP COLUMN IF EXISTS image_format;
-- +goose StatementEnd
