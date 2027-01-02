.PHONY: test contract vet vet-darwin build run app dmg release licenses tidy

test:
	go test ./...

# The client against the server's own handlers. -count=1, because go test does
# not see that the server changed.
contract:
	BUTTER_CONTRACT=1 go test -count=1 -timeout 5m ./internal/contract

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
# only.
app:
	go tool mygo build -skip-dmg -skip-notarize

# The disk image as it is released, but signed ad hoc.
dmg:
	scripts/release.sh --unsigned

# The release: signed and notarized. scripts/release.sh says what it needs.
release:
	scripts/release.sh

# The licenses in resources/, after a change of the dependencies.
licenses:
	go test -count=1 ./internal/licenses -run TestTheLicensesShip -update

tidy:
	go mod tidy
