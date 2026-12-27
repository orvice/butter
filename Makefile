.PHONY: build butter butter-daemon buf

BUILD_COMMIT ?= $(shell git rev-parse HEAD 2>/dev/null || echo unknown)
SERVER_LDFLAGS := -X main.serverCommit=$(BUILD_COMMIT)
DAEMON_LDFLAGS := -X main.daemonCommit=$(BUILD_COMMIT)

build: butter butter-daemon

butter:
	go build -ldflags "$(SERVER_LDFLAGS)" -o bin/butter ./cmd/butter

butter-daemon:
	go build -ldflags "$(DAEMON_LDFLAGS)" -o bin/butter-daemon ./cmd/butter-daemon

buf:
	buf generate
	protoc-go-inject-tag -input="pkg/proto/agents/v1/*.pb.go"

# Regenerate the PostgreSQL client after editing internal/ent/schema.
.PHONY: ent
ent:
	go generate ./internal/ent

# Record schema changes as a goose migration: make migration NAME=add_things
# BUTTER_DEV_PG_URI must name an empty scratch database.
.PHONY: migration
migration: ent
	go run ./internal/postgres/migratediff $(NAME)
