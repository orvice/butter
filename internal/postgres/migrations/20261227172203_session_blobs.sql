-- +goose Up
-- modify "adk_events" table
ALTER TABLE "adk_events" ADD COLUMN "blobs" json NULL;
-- create index "session_last_update_time" to table: "adk_sessions"
CREATE INDEX "session_last_update_time" ON "adk_sessions" ("last_update_time");
-- create "adk_blobs" table
CREATE TABLE "adk_blobs" ("id" character varying NOT NULL, "app_name" character varying NOT NULL, "session_id" character varying NOT NULL, "size" bigint NOT NULL, "delete_after" timestamptz NULL, PRIMARY KEY ("id"));
-- create index "sessionblob_app_name_session_id" to table: "adk_blobs"
CREATE INDEX "sessionblob_app_name_session_id" ON "adk_blobs" ("app_name", "session_id");
-- create index "sessionblob_delete_after" to table: "adk_blobs"
CREATE INDEX "sessionblob_delete_after" ON "adk_blobs" ("delete_after") WHERE (delete_after IS NOT NULL);

-- +goose Down
-- reverse: create index "sessionblob_delete_after" to table: "adk_blobs"
DROP INDEX "sessionblob_delete_after";
-- reverse: create index "sessionblob_app_name_session_id" to table: "adk_blobs"
DROP INDEX "sessionblob_app_name_session_id";
-- reverse: create "adk_blobs" table
DROP TABLE "adk_blobs";
-- reverse: create index "session_last_update_time" to table: "adk_sessions"
DROP INDEX "session_last_update_time";
-- reverse: modify "adk_events" table
ALTER TABLE "adk_events" DROP COLUMN "blobs";
