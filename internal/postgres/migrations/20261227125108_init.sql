-- +goose Up
-- create "git_hosts" table
CREATE TABLE "git_hosts" ("id" character varying NOT NULL, "name" character varying NOT NULL COLLATE "C", "spec" json NOT NULL, PRIMARY KEY ("id"));

-- +goose Down
-- reverse: create "git_hosts" table
DROP TABLE "git_hosts";
