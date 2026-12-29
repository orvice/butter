-- +goose Up
-- create "workspace_deletions" table
CREATE TABLE "workspace_deletions" ("id" character varying NOT NULL, "deleted_at" timestamptz NOT NULL, PRIMARY KEY ("id"));

-- +goose Down
-- reverse: create "workspace_deletions" table
DROP TABLE "workspace_deletions";
