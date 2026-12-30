-- +goose Up
-- modify "plane_deliveries" table
ALTER TABLE "plane_deliveries" ADD COLUMN "workspace_id" character varying NOT NULL DEFAULT '';
-- by hand, and not with ->>, which fails on a document with a \u0000 anywhere in it
UPDATE "plane_deliveries" SET "workspace_id" = COALESCE(substring("spec"::text from '"workspace_id":"([^"]*)"'), '');
ALTER TABLE "plane_deliveries" ALTER COLUMN "workspace_id" DROP DEFAULT;
-- create index "planedelivery_workspace_id_updated_at" to table: "plane_deliveries"
CREATE INDEX "planedelivery_workspace_id_updated_at" ON "plane_deliveries" ("workspace_id", "updated_at");

-- +goose Down
-- reverse: create index "planedelivery_workspace_id_updated_at" to table: "plane_deliveries"
DROP INDEX "planedelivery_workspace_id_updated_at";
-- reverse: modify "plane_deliveries" table
ALTER TABLE "plane_deliveries" DROP COLUMN "workspace_id";
