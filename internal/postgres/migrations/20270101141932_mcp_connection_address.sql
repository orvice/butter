-- +goose Up
-- modify "mcp_oauth_connections" table
ALTER TABLE "mcp_oauth_connections" ADD COLUMN "server_address" character varying NOT NULL DEFAULT '';
-- by hand: a token is for the address its server had when the user authorized it. That is in "resource", unless the server is configured with
-- a resource of its own. Then only the address it has today is known.
-- Not with ->>, which fails on a document with a \u0000 anywhere in it. The server's own "url" comes before anything else of that name.
UPDATE "mcp_oauth_connections" AS "c"
SET "server_address" = COALESCE(regexp_replace(substring(
  CASE WHEN "r"."spec"::text LIKE '%"resource":"%' OR "c"."resource" = ''
    THEN substring("r"."spec"::text from '"url":"([^"]*)"') ELSE "c"."resource" END
  from '^[a-zA-Z]+://[^/?#]+'), '//.*@', '//'), '')
FROM "config_resources" AS "r"
WHERE "r"."kind" = 'mcp_server' AND "r"."workspace_id" = "c"."workspace_id" AND "r"."key" = "c"."server_id";

-- +goose Down
-- reverse: modify "mcp_oauth_connections" table
ALTER TABLE "mcp_oauth_connections" DROP COLUMN "server_address";
