-- +goose Up
-- modify "mcp_oauth_connections" table
ALTER TABLE "mcp_oauth_connections" ADD COLUMN "server_address" character varying NOT NULL DEFAULT '';
-- by hand: until now a token was sent wherever its server was. What is connected belongs to the address the server has today.
-- Not with ->>, which fails on a document with a \u0000 anywhere in it. The server's own "url" comes before anything else of that name.
UPDATE "mcp_oauth_connections" AS "c"
SET "server_address" = COALESCE(regexp_replace(substring("r"."spec"::text from '"url":"([a-zA-Z]+://[^/?#"]+)'), '//.*@', '//'), '')
FROM "config_resources" AS "r"
WHERE "r"."kind" = 'mcp_server' AND "r"."workspace_id" = "c"."workspace_id" AND "r"."key" = "c"."server_id";

-- +goose Down
-- reverse: modify "mcp_oauth_connections" table
ALTER TABLE "mcp_oauth_connections" DROP COLUMN "server_address";
