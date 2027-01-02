.PHONY: test vet vet-darwin build run app tidy

test:
	go test ./...

vet:
	go vet ./...

# The window code is macOS-only; this type-checks it from any host.
vet-darwin:
	GOOS=darwin CGO_ENABLED=0 go vet ./...

build:
	go build -o bin/butter-desktop ./cmd/butter-desktop

run:
	go run ./cmd/butter-desktop

# build/darwin-<arch>/Butter Desktop.app, signed ad hoc: it opens on this Mac
# only. Developer ID, notarization and the disk image belong to M3.
app:
	go tool mygo build -skip-dmg -skip-notarize

tidy:
	go mod tidy
