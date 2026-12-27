// Package ent is the generated PostgreSQL client. Only internal/ent/schema is
// written by hand; run `make ent` after changing it, then `make migration
// NAME=...` to record the change as a migration.
//
// Nothing outside internal/postgres and the internal/repo/*/postgres adapters
// should import this package: repositories return proto messages, not entities.
package ent

//go:generate go tool ent generate --feature sql/lock,sql/modifier,sql/execquery,sql/upsert,sql/versioned-migration ./schema
