-- +goose Up
-- drop index "sessionblob_app_name_session_id" from table: "adk_blobs"
DROP INDEX "sessionblob_app_name_session_id";
-- modify "adk_blobs" table
ALTER TABLE "adk_blobs" ADD COLUMN "workspace_id" character varying NOT NULL DEFAULT '';
-- so far a session ID was in use in one workspace only
UPDATE "adk_blobs" SET "workspace_id" = s."workspace_id" FROM "adk_sessions" s WHERE s."app_name" = "adk_blobs"."app_name" AND s."session_id" = "adk_blobs"."session_id";
ALTER TABLE "adk_blobs" ALTER COLUMN "workspace_id" DROP DEFAULT;
-- create index "sessionblob_workspace_id_app_name_session_id" to table: "adk_blobs"
CREATE INDEX "sessionblob_workspace_id_app_name_session_id" ON "adk_blobs" ("workspace_id", "app_name", "session_id");
-- drop index "sessionevent_app_name_session_id_timestamp" from table: "adk_events"
DROP INDEX "sessionevent_app_name_session_id_timestamp";
-- modify "adk_events" table
ALTER TABLE "adk_events" ADD COLUMN "workspace_id" character varying NOT NULL DEFAULT '';
-- so far a session ID was in use in one workspace only
UPDATE "adk_events" SET "workspace_id" = s."workspace_id" FROM "adk_sessions" s WHERE s."app_name" = "adk_events"."app_name" AND s."session_id" = "adk_events"."session_id";
ALTER TABLE "adk_events" ALTER COLUMN "workspace_id" DROP DEFAULT;
-- create index "sessionevent_workspace_id_app_name_session_id_timestamp" to table: "adk_events"
CREATE INDEX "sessionevent_workspace_id_app_name_session_id_timestamp" ON "adk_events" ("workspace_id", "app_name", "session_id", "timestamp");
-- drop index "session_app_name_session_id" from table: "adk_sessions"
DROP INDEX "session_app_name_session_id";
-- drop index "session_app_name_user_id_session_id" from table: "adk_sessions"
DROP INDEX "session_app_name_user_id_session_id";
-- drop index "session_exclusive_holder" from table: "adk_sessions"
DROP INDEX "session_exclusive_holder";
-- modify "adk_sessions" table, by hand: the generator does not see a changed collation
ALTER TABLE "adk_sessions" ALTER COLUMN "workspace_id" TYPE character varying COLLATE "C";
-- create index "session_app_name_user_id_session_id" to table: "adk_sessions"
CREATE INDEX "session_app_name_user_id_session_id" ON "adk_sessions" ("app_name", "user_id", "session_id");
-- create index "session_exclusive_holder" to table: "adk_sessions"
CREATE UNIQUE INDEX "session_exclusive_holder" ON "adk_sessions" ("workspace_id", "app_name", "session_id") WHERE exclusive;
-- create index "session_workspace_id_app_name_session_id_user_id" to table: "adk_sessions"
CREATE UNIQUE INDEX "session_workspace_id_app_name_session_id_user_id" ON "adk_sessions" ("workspace_id", "app_name", "session_id", "user_id");

-- +goose Down
-- reverse: create index "session_workspace_id_app_name_session_id_user_id" to table: "adk_sessions"
DROP INDEX "session_workspace_id_app_name_session_id_user_id";
-- reverse: create index "session_exclusive_holder" to table: "adk_sessions"
DROP INDEX "session_exclusive_holder";
-- reverse: create index "session_app_name_user_id_session_id" to table: "adk_sessions"
DROP INDEX "session_app_name_user_id_session_id";
-- reverse: modify "adk_sessions" table
ALTER TABLE "adk_sessions" ALTER COLUMN "workspace_id" TYPE character varying COLLATE "default";
-- reverse: drop index "session_exclusive_holder" from table: "adk_sessions"
CREATE UNIQUE INDEX "session_exclusive_holder" ON "adk_sessions" ("app_name", "session_id") WHERE exclusive;
-- reverse: drop index "session_app_name_user_id_session_id" from table: "adk_sessions"
CREATE UNIQUE INDEX "session_app_name_user_id_session_id" ON "adk_sessions" ("app_name", "user_id", "session_id");
-- reverse: drop index "session_app_name_session_id" from table: "adk_sessions"
CREATE INDEX "session_app_name_session_id" ON "adk_sessions" ("app_name", "session_id");
-- reverse: create index "sessionevent_workspace_id_app_name_session_id_timestamp" to table: "adk_events"
DROP INDEX "sessionevent_workspace_id_app_name_session_id_timestamp";
-- reverse: modify "adk_events" table
ALTER TABLE "adk_events" DROP COLUMN "workspace_id";
-- reverse: drop index "sessionevent_app_name_session_id_timestamp" from table: "adk_events"
CREATE INDEX "sessionevent_app_name_session_id_timestamp" ON "adk_events" ("app_name", "session_id", "timestamp");
-- reverse: create index "sessionblob_workspace_id_app_name_session_id" to table: "adk_blobs"
DROP INDEX "sessionblob_workspace_id_app_name_session_id";
-- reverse: modify "adk_blobs" table
ALTER TABLE "adk_blobs" DROP COLUMN "workspace_id";
-- reverse: drop index "sessionblob_app_name_session_id" from table: "adk_blobs"
CREATE INDEX "sessionblob_app_name_session_id" ON "adk_blobs" ("app_name", "session_id");
