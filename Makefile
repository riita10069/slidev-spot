.PHONY: deps test build run

BIN := bin/slidev-spot

deps:
	go mod download

test:
	go test ./...

build:
	CGO_ENABLED=0 go build -o $(BIN) ./cmd/slidev-spot

# The environment (PORT, DECKS_PORT, DATA_DIR, PUBLIC_URL, DECKS_URL, ...) is
# passed through unchanged; exec keeps the server in the foreground.
run: build
	exec ./$(BIN)
