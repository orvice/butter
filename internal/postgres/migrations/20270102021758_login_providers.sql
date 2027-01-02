-- +goose Up
-- create "login_providers" table
CREATE TABLE "login_providers" ("name" character varying NOT NULL COLLATE "C", "spec" json NOT NULL, "updated_at" timestamptz NOT NULL, "client_secret" character varying NOT NULL DEFAULT '', "client_secret_key_id" character varying NOT NULL DEFAULT '', PRIMARY KEY ("name"));

-- +goose Down
-- reverse: create "login_providers" table
DROP TABLE "login_providers";
