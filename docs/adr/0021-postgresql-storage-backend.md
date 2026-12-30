# ADR-0021: PostgreSQL is a storage backend of its own, beside Redis and S3

- Status: Accepted
- Date: 2026-12-28
- Issue: BUTTER-1 (BUTTER-4 to BUTTER-11)
- Follows: ADR-0004 (skill content in S3), ADR-0009 (Telegram retry boundary),
  ADR-0010 (Agent ID as the logical key), ADR-0016 (runs that outlive their
  request)

## Context

Butter kept everything durable in MongoDB: about 60 collections behind 42
packages. Claims were loops of read, decide and compare-and-swap, changes to
several documents could stop halfway, and images were stored inside session
events. Several stores connected to MongoDB even when `storage_backend` was
`memory`, so no other backend could exist.

## Decision

Add `storage_backend: postgres`, which provides every store. A deployment uses
one backend; there is no mixed mode and no dual write.

**Three stores, by what they hold.**

- PostgreSQL holds what must outlive a restart.
- Redis holds what is short-lived or coordinates Pods: sign-in sessions, queues,
  leases, Run Logs. The states of OAuth sign-ins and of Linear and Plane
  installations are used once and within minutes, so they move there from the
  database.
- S3 holds content: skills, Agent Files, and the binary parts of messages over
  16 KiB. It is required. Without it, content would fall back to memory and be
  gone after a restart, while the rows that refer to it stay.

**ent for access, goose for migrations.** The schema is declared in
`internal/ent/schema`, and migrations are generated from its difference to the
last one. They are embedded in the program and applied when it starts, under an
advisory lock. ent types stay inside the adapters, which return proto messages
as the other backends do. Queries that ent expresses badly are SQL over the same
connection.

**Columns for what is queried, `json` for the rest.** Every field that a query
filters, sorts or keeps unique is a column. The rest of the message is one
`json` document. It is not `jsonb`, because `jsonb` refuses `\u0000`, which tool
output can contain. Strings that are sorted use `COLLATE "C"`, the order of Go.
The full list is in `internal/ent/schema/common.go`.

**Locks instead of retry loops.** A claim locks the row, decides, and writes in
one transaction, or is one conditional statement. Versions that the API exposes
(`revision`, `version`) are still compared, so an outdated client gets a
conflict as before.

**Expiry in two steps.** Reads leave out expired rows. A janitor deletes them
every minute, on one Pod at a time. Sessions and records of agent runs are kept
for 90 days unless configured otherwise.

**No history is carried over.** A deployment that switches starts with an empty
database. The adapters have no code for older record formats.

**One contract per store.** Every backend passes the same contract suite, and an
end-to-end test runs the real program on PostgreSQL and on MongoDB.

**Amendment (2026-12-30, BUTTER-28).** Each workspace has session IDs of its own:
the workspace is part of the key of sessions, messages and attachments.
`storetest.RunWorkspaces` holds the PostgreSQL and memory stores to that. The
MongoDB store is the one exception to the common suite. It keeps one session per
ID for all workspaces, because its stored messages name no workspace and it is
about to be removed.

MongoDB stays the default, and its implementation stays for one release after
the switch. It is then removed, together with `inputpart`, which only cleans up
what a retired feature left there.

**Amendment (2026-12-30, BUTTER-21).** The MongoDB implementation is removed as
soon as PostgreSQL runs in production, not one release later, since no data is
carried over. PostgreSQL is the default. `storage_backend: mongo` refuses to
start, so that a configuration nobody changed does not go on with an empty
database unnoticed. The memory backend stays, for development and tests, and holds
the shared contract suites together with PostgreSQL. ADRs before this one describe
MongoDB as it was.

## Alternatives considered

- **sqlc**: closer to SQL, but every table needs its queries written by hand. The
  relational part is mostly create, read, update and delete.
- **Copying the data from MongoDB**: it would need a reader for every old record
  format, tested against real data, to be used once.
- **Images in the database**: simpler, but they would dominate its size and its
  backups.
- **`jsonb` for whole messages**: can be indexed, but nothing queries them, and
  text with `\u0000` could not be saved.

## Consequences

- A deployment needs a database, a private bucket and Redis. Local development
  can use the memory backend.
- After a switch, all IDs are new. Tokens, webhook addresses at Linear and Plane,
  and memories in mem0, which are filed under the workspace ID, do not carry
  over. `docs/postgres.md` lists what to recreate.
- Redis keys do not name the environment. Two deployments, such as one on each
  backend, must not share a Redis.
- Rows and objects are not written in one transaction. The session store
  therefore records an object before it uploads it, and the janitor removes
  objects that no message refers to.
- Migrations and the janitor hold session-level locks, which rules out a
  connection pooler in transaction mode.
- ent generates a large amount of code, and its lock, upsert and migration
  features are marked experimental. Its version is pinned.
