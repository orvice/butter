-- +goose Up
-- modify "config_resources" table
ALTER TABLE "config_resources" ADD COLUMN "credential" character varying NOT NULL DEFAULT '', ADD COLUMN "credential_key_id" character varying NOT NULL DEFAULT '';
-- by hand: "resource" had the whole URL of the server, so perhaps a key, and nothing reads it.
UPDATE "mcp_oauth_connections" SET "resource" = regexp_replace(regexp_replace("resource", '[?#].*$', ''), '^([a-zA-Z]+://)[^/]*@', '\1')
WHERE "resource" ~ '[?#@]';

-- +goose Down
-- reverse: modify "config_resources" table
ALTER TABLE "config_resources" DROP COLUMN "credential_key_id", DROP COLUMN "credential";
