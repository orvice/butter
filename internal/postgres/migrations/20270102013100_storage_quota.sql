-- +goose Up
-- drop index "sessionblob_workspace_id_app_name_session_id" from table: "adk_blobs"
DROP INDEX "sessionblob_workspace_id_app_name_session_id";
-- create index "sessionblob_workspace_id_app_name_session_id" to table: "adk_blobs"
CREATE INDEX "sessionblob_workspace_id_app_name_session_id" ON "adk_blobs" ("workspace_id", "app_name", "session_id") INCLUDE ("size") WHERE (delete_after IS NULL);
-- drop index "agentfileversion_file_id_version" from table: "agent_file_versions"
DROP INDEX "agentfileversion_file_id_version";
-- modify "agent_file_versions" table
ALTER TABLE "agent_file_versions" ADD COLUMN "dropped" boolean NOT NULL DEFAULT false;
-- create index "agentfileversion_file_id_version" to table: "agent_file_versions"
CREATE UNIQUE INDEX "agentfileversion_file_id_version" ON "agent_file_versions" ("file_id", "version") INCLUDE ("size_bytes", "dropped");
-- create index "agentfileversion_dropped" to table: "agent_file_versions"
CREATE INDEX "agentfileversion_dropped" ON "agent_file_versions" ("dropped") WHERE dropped;
-- modify "skill_resources" table
ALTER TABLE "skill_resources" ADD COLUMN "size_bytes" bigint NOT NULL DEFAULT 0;
-- by hand, and not with ->, which fails on a document with a \u0000 anywhere in it
UPDATE "skill_resources" SET "size_bytes" = COALESCE(substring("spec"::text from '.*"sizeBytes":\s*"([0-9]+)"')::bigint, 0);
-- modify "skills" table
ALTER TABLE "skills" ADD COLUMN "size_bytes" bigint NOT NULL DEFAULT 0;
-- the last match, as the metadata of a skill comes before it and can have a field of that name
UPDATE "skills" SET "size_bytes" = COALESCE(substring("spec"::text from '.*"sizeBytes":\s*"([0-9]+)"')::bigint, 0);

-- +goose Down
-- reverse: modify "skills" table
ALTER TABLE "skills" DROP COLUMN "size_bytes";
-- reverse: modify "skill_resources" table
ALTER TABLE "skill_resources" DROP COLUMN "size_bytes";
-- reverse: create index "agentfileversion_dropped" to table: "agent_file_versions"
DROP INDEX "agentfileversion_dropped";
-- reverse: create index "agentfileversion_file_id_version" to table: "agent_file_versions"
DROP INDEX "agentfileversion_file_id_version";
-- reverse: modify "agent_file_versions" table
ALTER TABLE "agent_file_versions" DROP COLUMN "dropped";
-- reverse: drop index "agentfileversion_file_id_version" from table: "agent_file_versions"
CREATE UNIQUE INDEX "agentfileversion_file_id_version" ON "agent_file_versions" ("file_id", "version");
-- reverse: create index "sessionblob_workspace_id_app_name_session_id" to table: "adk_blobs"
DROP INDEX "sessionblob_workspace_id_app_name_session_id";
-- reverse: drop index "sessionblob_workspace_id_app_name_session_id" from table: "adk_blobs"
CREATE INDEX "sessionblob_workspace_id_app_name_session_id" ON "adk_blobs" ("workspace_id", "app_name", "session_id");
