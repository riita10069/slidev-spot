.PHONY: deps test test-integration build run storybook image-size

BIN := bin/slidev-spot
IMAGE := slidev-spot:local
CLI_TGZ_DIR := internal/web/dist/cli

# npm stops when its cache is not writable (a root-owned ~/.npm, as in some
# sandbox images); keep the cache inside the repo then. A cache that does not
# exist yet is fine when npm can create it.
ifneq ($(shell c="$$(npm config get cache 2>/dev/null)"; { test -w "$$c" || { ! test -e "$$c" && test -w "$$(dirname "$$c")"; }; } && echo ok),ok)
npm_cache_unwritable := 1
export npm_config_cache := $(CURDIR)/.cache/npm
endif

<<<<<<< HEAD
# npx (the CLI from /cli/slidev-spot.tgz) runs outside make and meets the
# same unwritable cache, so deps then points npm's user config (~/.npmrc) at
# ~/.cache/npm. Only then: a working cache is never changed.
deps:
ifdef npm_cache_unwritable
	mkdir -p "$$HOME/.cache/npm"
	npm config set cache "$$HOME/.cache/npm" --location=user
	@echo "deps: npm's cache was not writable; set cache=$$HOME/.cache/npm in $$(npm config get userconfig)" >&2
endif
=======
# npx runs the CLI from a server (see README) with npm's own cache, outside
# this Makefile; when that cache exists but is not writable (the root-owned
# ~/.npm above), point the user's npm config at ~/.cache/npm once, so npx
# works in every shell. Nothing changes when the cache is fine or missing.
deps:
	@c=$$(env -u npm_config_cache npm config get cache 2>/dev/null); \
	if [ -n "$$c" ] && [ -e "$$c" ] && [ ! -w "$$c" ]; then \
		echo "deps: npm's cache $$c is not writable; setting cache=$$HOME/.cache/npm in ~/.npmrc" >&2; \
		mkdir -p "$$HOME/.cache/npm" && env -u npm_config_cache npm config set cache "$$HOME/.cache/npm" --location=user; \
	fi
>>>>>>> origin/main
	go mod download
	npm ci --prefix ui
	npm ci --prefix cli

test:
	go test ./...
	npm --prefix ui run typecheck
	npm --prefix ui run test
	npm --prefix cli run typecheck
	npm --prefix cli test

# Starts the built bin/slidev-spot on free ports with a fresh DATA_DIR and
# checks it over HTTP. -count=1: the result depends on the binary, which the
# test cache does not track.
test-integration: build
	go test -count=1 -tags integration ./test/integration/...

# The component catalogue, built to ui/storybook-static.
storybook:
	npm --prefix ui run build-storybook

# Built with the Dockerfile's flags, so the size of $(BIN) approximates what
# the image adds to its distroless base (only the VCS stamp differs: the image
<<<<<<< HEAD
# is built without .git in its context). The CLI is packed into
# internal/web/cli (not dist, which vite empties) for the binary to serve
# at /cli/slidev-spot.tgz.
build:
	npm --prefix ui run build
	npm --prefix cli run build
	cd cli && tgz=$$(npm pack --silent --pack-destination ../internal/web/cli) && \
		mv "../internal/web/cli/$$tgz" ../internal/web/cli/slidev-spot.tgz
=======
# is built without .git in its context).
# The CLI (TypeScript, compiled by tsc into cli/dist) is packed after the UI,
# whose build empties internal/web/dist, and is served from there as
# /cli/slidev-spot.tgz (see internal/appserver).
build:
	npm --prefix ui run build
	npm --prefix cli run build
	mkdir -p $(CLI_TGZ_DIR)
	npm pack ./cli --pack-destination $(CLI_TGZ_DIR) --silent >/dev/null
	mv $(CLI_TGZ_DIR)/slidev-spot-*.tgz $(CLI_TGZ_DIR)/slidev-spot.tgz
>>>>>>> origin/main
	CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o $(BIN) ./cmd/slidev-spot

# The environment (PORT, DECKS_PORT, DATA_DIR, PUBLIC_URL, DECKS_URL, ...) is
# passed through unchanged; exec keeps the server in the foreground.
run: build
	exec ./$(BIN)

# One line for e2e/measure.sh, nothing else on stdout. When docker can build
# the Dockerfile: `<N>MB image`, the image size. Otherwise (no docker, as in
# the sandbox): `<N>MB contents`, the size of $(BIN) with the UI embedded,
# about all the image puts on top of distroless. MB is 10^6 bytes. Errors go
# to stderr. An existing $(BIN) is measured as it is: measure.sh runs this
# while `make run` (which has just built it) is executing it, and rebuilding
# a running binary fails with "Text file busy".
image-size:
	@if docker info >/dev/null 2>&1; then \
		if docker build -q -t $(IMAGE) . >/dev/null; then \
			docker image inspect -f '{{.Size}}' $(IMAGE) | awk '{ printf "%.1fMB image\n", $$1 / 1000000 }'; \
			exit 0; \
		fi; \
		echo "image-size: docker build failed; printing the size of $(BIN) instead" >&2; \
	fi; \
	test -f $(BIN) || $(MAKE) -s build >/dev/null || exit 1; \
	wc -c < $(BIN) | awk '{ printf "%.1fMB contents\n", $$1 / 1000000 }'
