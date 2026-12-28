-- +goose Up
-- create "linear_apps" table
CREATE TABLE "linear_apps" ("id" character varying NOT NULL COLLATE "C", "workspace_id" character varying NOT NULL, "client_id" character varying NOT NULL, "display_name" character varying NOT NULL COLLATE "C", "revision" bigint NOT NULL, "spec" json NOT NULL, "created_at" timestamptz NOT NULL, "client_secret" character varying NOT NULL DEFAULT '', "client_secret_key_id" character varying NOT NULL DEFAULT '', "webhook_secret" character varying NOT NULL DEFAULT '', "webhook_secret_key_id" character varying NOT NULL DEFAULT '', PRIMARY KEY ("id"));
-- create index "linear_apps_client_id_key" to table: "linear_apps"
CREATE UNIQUE INDEX "linear_apps_client_id_key" ON "linear_apps" ("client_id");
-- create index "linearapp_workspace_id_display_name" to table: "linear_apps"
CREATE INDEX "linearapp_workspace_id_display_name" ON "linear_apps" ("workspace_id", "display_name");
-- create "platform_settings" table
CREATE TABLE "platform_settings" ("id" character varying NOT NULL, "spec" json NOT NULL, PRIMARY KEY ("id"));
-- create "linear_installations" table
CREATE TABLE "linear_installations" ("id" character varying NOT NULL COLLATE "C", "workspace_id" character varying NOT NULL, "organization_id" character varying NOT NULL, "organization_name" character varying NOT NULL COLLATE "C", "spec" json NOT NULL, "credential_state" integer NOT NULL, "last_credential_error" character varying NOT NULL, "installed_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, "access_token" character varying NOT NULL DEFAULT '', "access_token_key_id" character varying NOT NULL DEFAULT '', "refresh_token" character varying NOT NULL DEFAULT '', "refresh_token_key_id" character varying NOT NULL DEFAULT '', "expires_at" timestamptz NULL, "token_revision" bigint NOT NULL, "app_id" character varying NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "linear_installations_linear_apps_installations" FOREIGN KEY ("app_id") REFERENCES "linear_apps" ("id") ON UPDATE NO ACTION ON DELETE CASCADE);
-- create index "linearinstallation_app_id_organization_id" to table: "linear_installations"
CREATE UNIQUE INDEX "linearinstallation_app_id_organization_id" ON "linear_installations" ("app_id", "organization_id");
-- create "plane_apps" table
CREATE TABLE "plane_apps" ("id" character varying NOT NULL COLLATE "C", "workspace_id" character varying NOT NULL, "provider_profile" character varying NOT NULL, "client_id" character varying NOT NULL, "display_name" character varying NOT NULL COLLATE "C", "revision" bigint NOT NULL, "spec" json NOT NULL, "created_at" timestamptz NOT NULL, "client_secret" character varying NOT NULL DEFAULT '', "client_secret_key_id" character varying NOT NULL DEFAULT '', "webhook_secret" character varying NOT NULL DEFAULT '', "webhook_secret_key_id" character varying NOT NULL DEFAULT '', PRIMARY KEY ("id"));
-- create index "planeapp_provider_profile_client_id" to table: "plane_apps"
CREATE UNIQUE INDEX "planeapp_provider_profile_client_id" ON "plane_apps" ("provider_profile", "client_id");
-- create index "planeapp_workspace_id_display_name" to table: "plane_apps"
CREATE INDEX "planeapp_workspace_id_display_name" ON "plane_apps" ("workspace_id", "display_name");
-- create "plane_installations" table
CREATE TABLE "plane_installations" ("id" character varying NOT NULL COLLATE "C", "workspace_id" character varying NOT NULL, "plane_workspace_id" character varying NOT NULL, "app_installation_id" character varying NOT NULL, "spec" json NOT NULL, "installed_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, "access_token" character varying NOT NULL DEFAULT '', "access_token_key_id" character varying NOT NULL DEFAULT '', "expires_at" timestamptz NULL, "token_revision" bigint NOT NULL, "app_id" character varying NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "plane_installations_plane_apps_installations" FOREIGN KEY ("app_id") REFERENCES "plane_apps" ("id") ON UPDATE NO ACTION ON DELETE CASCADE);
-- create index "plane_installations_app_installation_id_key" to table: "plane_installations"
CREATE UNIQUE INDEX "plane_installations_app_installation_id_key" ON "plane_installations" ("app_installation_id");
-- create index "planeinstallation_app_id_plane_workspace_id" to table: "plane_installations"
CREATE UNIQUE INDEX "planeinstallation_app_id_plane_workspace_id" ON "plane_installations" ("app_id", "plane_workspace_id");
-- create "telegram_channels" table
CREATE TABLE "telegram_channels" ("id" character varying NOT NULL, "workspace_id" character varying NOT NULL, "key" character varying NOT NULL COLLATE "C", "bot_id" character varying NOT NULL, "revision" bigint NOT NULL, "spec" json NOT NULL, "created_at" timestamptz NOT NULL, "credential" character varying NOT NULL DEFAULT '', "credential_key_id" character varying NOT NULL DEFAULT '', "credential_updated_at" timestamptz NULL, "webhook_secret" character varying NOT NULL DEFAULT '', "webhook_secret_key_id" character varying NOT NULL DEFAULT '', PRIMARY KEY ("id"));
-- create index "telegram_channels_bot_id_key" to table: "telegram_channels"
CREATE UNIQUE INDEX "telegram_channels_bot_id_key" ON "telegram_channels" ("bot_id");
-- create index "telegramchannel_workspace_id_key" to table: "telegram_channels"
CREATE UNIQUE INDEX "telegramchannel_workspace_id_key" ON "telegram_channels" ("workspace_id", "key");
-- create "telegram_destinations" table
CREATE TABLE "telegram_destinations" ("id" character varying NOT NULL, "workspace_id" character varying NOT NULL, "key" character varying NOT NULL COLLATE "C", "chat_id" character varying NOT NULL, "message_thread_id" character varying NOT NULL, "revision" bigint NOT NULL, "spec" json NOT NULL, "created_at" timestamptz NOT NULL, "channel_id" character varying NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "telegram_destinations_telegram_channels_destinations" FOREIGN KEY ("channel_id") REFERENCES "telegram_channels" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION);
-- create index "telegramdestination_channel_id_chat_id_message_thread_id" to table: "telegram_destinations"
CREATE UNIQUE INDEX "telegramdestination_channel_id_chat_id_message_thread_id" ON "telegram_destinations" ("channel_id", "chat_id", "message_thread_id");
-- create index "telegramdestination_workspace_id_key" to table: "telegram_destinations"
CREATE UNIQUE INDEX "telegramdestination_workspace_id_key" ON "telegram_destinations" ("workspace_id", "key");

-- +goose Down
-- reverse: create index "telegramdestination_workspace_id_key" to table: "telegram_destinations"
DROP INDEX "telegramdestination_workspace_id_key";
-- reverse: create index "telegramdestination_channel_id_chat_id_message_thread_id" to table: "telegram_destinations"
DROP INDEX "telegramdestination_channel_id_chat_id_message_thread_id";
-- reverse: create "telegram_destinations" table
DROP TABLE "telegram_destinations";
-- reverse: create index "telegramchannel_workspace_id_key" to table: "telegram_channels"
DROP INDEX "telegramchannel_workspace_id_key";
-- reverse: create index "telegram_channels_bot_id_key" to table: "telegram_channels"
DROP INDEX "telegram_channels_bot_id_key";
-- reverse: create "telegram_channels" table
DROP TABLE "telegram_channels";
-- reverse: create index "planeinstallation_app_id_plane_workspace_id" to table: "plane_installations"
DROP INDEX "planeinstallation_app_id_plane_workspace_id";
-- reverse: create index "plane_installations_app_installation_id_key" to table: "plane_installations"
DROP INDEX "plane_installations_app_installation_id_key";
-- reverse: create "plane_installations" table
DROP TABLE "plane_installations";
-- reverse: create index "planeapp_workspace_id_display_name" to table: "plane_apps"
DROP INDEX "planeapp_workspace_id_display_name";
-- reverse: create index "planeapp_provider_profile_client_id" to table: "plane_apps"
DROP INDEX "planeapp_provider_profile_client_id";
-- reverse: create "plane_apps" table
DROP TABLE "plane_apps";
-- reverse: create index "linearinstallation_app_id_organization_id" to table: "linear_installations"
DROP INDEX "linearinstallation_app_id_organization_id";
-- reverse: create "linear_installations" table
DROP TABLE "linear_installations";
-- reverse: create "platform_settings" table
DROP TABLE "platform_settings";
-- reverse: create index "linearapp_workspace_id_display_name" to table: "linear_apps"
DROP INDEX "linearapp_workspace_id_display_name";
-- reverse: create index "linear_apps_client_id_key" to table: "linear_apps"
DROP INDEX "linear_apps_client_id_key";
-- reverse: create "linear_apps" table
DROP TABLE "linear_apps";
