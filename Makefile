.PHONY: deps test test-integration build run storybook

BIN := bin/slidev-spot

# npm stops when its cache is not writable (a root-owned ~/.npm, as in some
# sandbox images); keep the cache inside the repo then.
ifneq ($(shell test -w "$$(npm config get cache 2>/dev/null)" && echo ok),ok)
export npm_config_cache := $(CURDIR)/.cache/npm
endif

deps:
	go mod download
	npm ci --prefix ui

test:
	go test ./...
	npm --prefix ui run typecheck
	npm --prefix ui run test

# Starts the built bin/slidev-spot on free ports with a fresh DATA_DIR and
# checks it over HTTP. -count=1: the result depends on the binary, which the
# test cache does not track.
test-integration: build
	go test -count=1 -tags integration ./test/integration/...

# The component catalogue, built to ui/storybook-static.
storybook:
	npm --prefix ui run build-storybook

build:
	npm --prefix ui run build
	CGO_ENABLED=0 go build -o $(BIN) ./cmd/slidev-spot

# The environment (PORT, DECKS_PORT, DATA_DIR, PUBLIC_URL, DECKS_URL, ...) is
# passed through unchanged; exec keeps the server in the foreground.
run: build
	exec ./$(BIN)
