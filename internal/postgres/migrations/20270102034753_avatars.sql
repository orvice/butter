-- +goose Up
-- create "avatars" table
CREATE TABLE "avatars" ("id" character varying NOT NULL, "workspace_id" character varying NOT NULL, "user_id" character varying NOT NULL, "size" bigint NOT NULL, "created_at" timestamptz NOT NULL, "delete_after" timestamptz NULL, PRIMARY KEY ("id"));
-- create index "avatar_delete_after" to table: "avatars"
CREATE INDEX "avatar_delete_after" ON "avatars" ("delete_after") WHERE (delete_after IS NOT NULL);
-- create index "avatar_workspace_id_user_id" to table: "avatars"
CREATE INDEX "avatar_workspace_id_user_id" ON "avatars" ("workspace_id", "user_id") WHERE (delete_after IS NULL);

-- +goose Down
-- reverse: create index "avatar_workspace_id_user_id" to table: "avatars"
DROP INDEX "avatar_workspace_id_user_id";
-- reverse: create index "avatar_delete_after" to table: "avatars"
DROP INDEX "avatar_delete_after";
-- reverse: create "avatars" table
DROP TABLE "avatars";
