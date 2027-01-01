-- +goose Up
-- modify "config_resources" table
ALTER TABLE "config_resources" ADD COLUMN "credential" character varying NOT NULL DEFAULT '', ADD COLUMN "credential_key_id" character varying NOT NULL DEFAULT '';

-- +goose Down
-- reverse: modify "config_resources" table
ALTER TABLE "config_resources" DROP COLUMN "credential_key_id", DROP COLUMN "credential";
