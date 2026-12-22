-- soundcloud ids are made of two names, of any length
-- +goose Up
-- +goose StatementBegin
ALTER TABLE media ALTER COLUMN content_id TYPE TEXT;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE media ALTER COLUMN content_id TYPE VARCHAR(150) USING LEFT(content_id, 150);
-- +goose StatementEnd
