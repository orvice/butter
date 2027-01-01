-- +goose Up
-- create "mcp_gateway_calls" table
CREATE TABLE "mcp_gateway_calls" ("id" character varying NOT NULL COLLATE "C", "workspace_id" character varying NOT NULL, "started_at" timestamptz NOT NULL, "duration_ms" bigint NOT NULL, "key_id" character varying NOT NULL, "key_name" character varying NOT NULL, "server_id" character varying NOT NULL, "method" character varying NOT NULL, "tool" character varying NOT NULL, "result" integer NOT NULL, "error_code" character varying NOT NULL, "arguments" text NOT NULL, "arguments_size" bigint NOT NULL, "arguments_truncated" boolean NOT NULL, "expires_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- create index "mcpgatewaycall_expires_at" to table: "mcp_gateway_calls"
CREATE INDEX "mcpgatewaycall_expires_at" ON "mcp_gateway_calls" ("expires_at");
-- create index "mcpgatewaycall_workspace_id_key_id_started_at_id" to table: "mcp_gateway_calls"
CREATE INDEX "mcpgatewaycall_workspace_id_key_id_started_at_id" ON "mcp_gateway_calls" ("workspace_id", "key_id", "started_at", "id");
-- create index "mcpgatewaycall_workspace_id_server_id_started_at_id" to table: "mcp_gateway_calls"
CREATE INDEX "mcpgatewaycall_workspace_id_server_id_started_at_id" ON "mcp_gateway_calls" ("workspace_id", "server_id", "started_at", "id");
-- create index "mcpgatewaycall_workspace_id_started_at_id" to table: "mcp_gateway_calls"
CREATE INDEX "mcpgatewaycall_workspace_id_started_at_id" ON "mcp_gateway_calls" ("workspace_id", "started_at", "id");
-- create "mcp_gateway_keys" table
CREATE TABLE "mcp_gateway_keys" ("id" character varying NOT NULL COLLATE "C", "workspace_id" character varying NOT NULL, "name" character varying NOT NULL, "prefix" character varying NOT NULL, "secret_hash" character varying NOT NULL, "grants" json NOT NULL, "created_by" character varying NOT NULL, "created_at" timestamptz NOT NULL, "expires_at" timestamptz NULL, "last_used_at" timestamptz NULL, "revoked" boolean NOT NULL DEFAULT false, PRIMARY KEY ("id"));
-- create index "mcp_gateway_keys_secret_hash_key" to table: "mcp_gateway_keys"
CREATE UNIQUE INDEX "mcp_gateway_keys_secret_hash_key" ON "mcp_gateway_keys" ("secret_hash");
-- create index "mcpgatewaykey_workspace_id_created_at" to table: "mcp_gateway_keys"
CREATE INDEX "mcpgatewaykey_workspace_id_created_at" ON "mcp_gateway_keys" ("workspace_id", "created_at");

-- +goose Down
-- reverse: create index "mcpgatewaykey_workspace_id_created_at" to table: "mcp_gateway_keys"
DROP INDEX "mcpgatewaykey_workspace_id_created_at";
-- reverse: create index "mcp_gateway_keys_secret_hash_key" to table: "mcp_gateway_keys"
DROP INDEX "mcp_gateway_keys_secret_hash_key";
-- reverse: create "mcp_gateway_keys" table
DROP TABLE "mcp_gateway_keys";
-- reverse: create index "mcpgatewaycall_workspace_id_started_at_id" to table: "mcp_gateway_calls"
DROP INDEX "mcpgatewaycall_workspace_id_started_at_id";
-- reverse: create index "mcpgatewaycall_workspace_id_server_id_started_at_id" to table: "mcp_gateway_calls"
DROP INDEX "mcpgatewaycall_workspace_id_server_id_started_at_id";
-- reverse: create index "mcpgatewaycall_workspace_id_key_id_started_at_id" to table: "mcp_gateway_calls"
DROP INDEX "mcpgatewaycall_workspace_id_key_id_started_at_id";
-- reverse: create index "mcpgatewaycall_expires_at" to table: "mcp_gateway_calls"
DROP INDEX "mcpgatewaycall_expires_at";
-- reverse: create "mcp_gateway_calls" table
DROP TABLE "mcp_gateway_calls";
