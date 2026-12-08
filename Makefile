.PHONY: deps test test-timed test-integration e2e readme-assets build run storybook image-size smoke image-check

BIN := bin/slidev-spot
IMAGE := slidev-spot:local
UNIT_BUDGET_SECONDS ?= 120
UNIT_REPORT_DIR := .cache/unit-report

# npm stops when its cache is not writable (a root-owned ~/.npm, as in some
# sandbox images); keep the cache inside the repo then. A cache that does not
# exist yet is fine when npm can create it.
ifneq ($(shell c="$$(npm config get cache 2>/dev/null)"; { test -w "$$c" || { ! test -e "$$c" && test -w "$$(dirname "$$c")"; }; } && echo ok),ok)
npm_cache_unwritable := 1
export npm_config_cache := $(CURDIR)/.cache/npm
endif

# npx (the CLI from /cli/slidev-spot.tgz) runs outside make and meets the
# same unwritable cache, so deps then points npm's user config (~/.npmrc) at
# ~/.cache/npm. Only then: a working cache is never changed.
deps:
ifdef npm_cache_unwritable
	mkdir -p "$$HOME/.cache/npm"
	npm config set cache "$$HOME/.cache/npm" --location=user
	@echo "deps: npm's cache was not writable; set cache=$$HOME/.cache/npm in $$(npm config get userconfig)" >&2
endif
	go mod download
	npm ci --prefix ui
	npm ci --prefix cli
	npm ci --prefix test/e2e

# With TEST_REPORT_DIR=<dir>, each runner also writes a machine-readable
# report there (go.jsonl, ui.json, cli.xml; read by
# test/e2e/tools/slowest-tests.ts) and still prints its failures and keeps its
# exit status. Without it the runners print as they always have.
ifdef TEST_REPORT_DIR
report_dir := $(abspath $(TEST_REPORT_DIR))
# make runs recipes with /bin/sh, which has no pipefail: go test's status is
# kept in a variable, and its plain output is printed back from the JSON.
go_test = mkdir -p '$(report_dir)' && { go test -json ./... > '$(report_dir)/go.jsonl'; status=$$?; \
	node test/e2e/tools/slowest-tests.ts --go-output '$(report_dir)/go.jsonl' && exit $$status; }
ui_test = npm --prefix ui run test -- --reporter=default --reporter=json --outputFile.json='$(report_dir)/ui.json'
cli_test = npm --prefix cli test -- --test-reporter=spec --test-reporter-destination=stdout \
	--test-reporter=junit --test-reporter-destination='$(report_dir)/cli.xml'
else
go_test = go test ./...
ui_test = npm --prefix ui run test
cli_test = npm --prefix cli test
endif

test:
	go vet ./...
	go vet -tags integration ./...
	$(go_test)
	npm --prefix ui run typecheck
	$(ui_test)
	npm --prefix cli run typecheck
	$(cli_test)
	npm --prefix test/e2e run typecheck
	npm --prefix test/e2e run test:unit

# make test with reports in $(UNIT_REPORT_DIR), timed: prints the 10 slowest
# tests (also when a test failed) and how long make test took, both appended
# to $$GITHUB_STEP_SUMMARY when it is set, and fails when make test failed,
# the report could not be made or make test took longer than
# UNIT_BUDGET_SECONDS.
test-timed:
	@rm -rf '$(UNIT_REPORT_DIR)' && mkdir -p '$(UNIT_REPORT_DIR)' || exit 1; \
	start=$$(date +%s%N); \
	$(MAKE) --no-print-directory test TEST_REPORT_DIR='$(UNIT_REPORT_DIR)'; status=$$?; \
	end=$$(date +%s%N); \
	echo; node test/e2e/tools/slowest-tests.ts '$(UNIT_REPORT_DIR)'; report=$$?; \
	line=$$(awk -v ns=$$((end - start)) -v budget='$(UNIT_BUDGET_SECONDS)' 'BEGIN { \
		printf "make test took %.1fs (budget %ss)%s", ns / 1e9, budget, (ns / 1e9 > budget ? ": over the budget" : "") }'); \
	echo "$$line"; \
	if [ -n "$$GITHUB_STEP_SUMMARY" ]; then printf '%s\n' "$$line" >> "$$GITHUB_STEP_SUMMARY"; fi; \
	if [ $$status -ne 0 ]; then echo "make test failed (exit $$status)"; exit $$status; fi; \
	if [ $$report -ne 0 ]; then echo "the slowest-tests report failed (exit $$report)"; exit $$report; fi; \
	case "$$line" in *"over the budget") exit 1;; esac

# Starts the built bin/slidev-spot on free ports with a fresh DATA_DIR and
# checks it over HTTP, once per combination of store (INTEGRATION_DB) and
# deck files (INTEGRATION_FILES): sqlite/volume always, postgres/volume
# when TEST_DATABASE_URL is set (a PostgreSQL 15 or later with ICU and
# pg_trgm, whose user may create databases; each product start in a fresh
# database spot_it_<random>, dropped at its end), sqlite/s3 when
# TEST_S3_ENDPOINT is set (with TEST_S3_ACCESS_KEY_ID,
# TEST_S3_SECRET_ACCESS_KEY, optionally TEST_S3_REGION; each product start
# in a fresh bucket on that S3-compatible server), and postgres/s3 when
# both are. With TEST_DATABASE_URL it also runs the PostgreSQL store's
# tests, the store contract (internal/store/storetest) among them, each in
# a fresh database spot_test_<random>; with TEST_S3_ENDPOINT the deck files
# contract on that server, in a fresh bucket per test. Every run is
# labelled and timed and all of them run; it fails when any did. -count=1:
# the result depends on the binary and the servers, which the test cache
# does not track.
integration_combinations := sqlite/volume \
	$(if $(TEST_DATABASE_URL),postgres/volume) \
	$(if $(TEST_S3_ENDPOINT),sqlite/s3) \
	$(if $(and $(TEST_DATABASE_URL),$(TEST_S3_ENDPOINT)),postgres/s3)
test-integration: build
	@failed=; \
	run() { name=$$1; shift; echo "== $$name: $$*"; start=$$(date +%s); \
		"$$@" || failed="$$failed, $$name"; \
		echo "== $$name: $$(( $$(date +%s) - start )) s"; }; \
	for c in $(integration_combinations); do \
		run "integration $$c" env INTEGRATION_DB=$${c%/*} INTEGRATION_FILES=$${c#*/} go test -count=1 -tags integration ./test/integration/...; \
	done; \
	$(if $(TEST_DATABASE_URL),run "PostgreSQL store" go test -count=1 -tags integration ./internal/store/postgres/...;) \
	$(if $(TEST_S3_ENDPOINT),run "S3 deck files" go test -count=1 -tags integration ./internal/store/s3/...;) \
	if [ -n "$$failed" ]; then echo "== integration tests failed: $${failed#, }"; exit 1; fi

# The end-to-end tests (test/e2e/harness/run.ts): builds the product, starts
# the test IdP and the product with SSO pointed at it, and runs
# test/e2e/suite/*.test.ts in Chrome and over HTTP, writing
# test/e2e/out/{measurements.json,summary.md,product.log}. E2E_TARGET=image
# (default) builds and runs the Docker image on ports 3000 and 3001;
# E2E_TARGET=binary runs bin/slidev-spot on free ports, without docker.
# E2E_SKIP_BUILD=1 uses the image or binary already built (CI builds the
# image with buildx first).
E2E_TARGET ?= image
e2e:
	E2E_TARGET='$(E2E_TARGET)' node test/e2e/harness/run.ts

# A smoke check of a running product (test/e2e/tools/smoke.ts) from the
# outside: the UI on SMOKE_APP_URL (the server's PUBLIC_URL origin), the admin's
# sign-in, a token that lists decks and publishes the onboarding fixture, and
# the deck on SMOKE_DECKS_URL (its DECKS_URL origin); all it made is deleted
# again. The admin is ADMIN_USERNAME (default admin) with ADMIN_PASSWORD, both
# from the environment.
SMOKE_APP_URL ?= http://localhost:3000
SMOKE_DECKS_URL ?= http://localhost:3001
smoke:
	node test/e2e/tools/smoke.ts '$(SMOKE_APP_URL)' '$(SMOKE_DECKS_URL)'

# The release-image check (test/e2e/tools/release-image-check.sh): builds
# $(IMAGE) (not with E2E_SKIP_BUILD=1, which checks the image already there),
# boots it as the README's Quick start does, on loopback ports
# CHECK_APP_PORT (default 3000) and CHECK_DECKS_PORT (default 3001) with a
# fresh volume and a generated admin password, waits for /healthz and runs the
# smoke check against it; the container and the volume are removed again.
# It needs docker and stops with one line, before building, when docker is
# not reachable.
image-check:
	@docker info >/dev/null 2>&1 || { echo "image-check: docker is not reachable (docker info failed), so $(IMAGE) cannot be built or checked here" >&2; exit 1; }
	if [ "$$E2E_SKIP_BUILD" != 1 ]; then docker build -t $(IMAGE) .; fi && sh test/e2e/tools/release-image-check.sh $(IMAGE)

# The README's screenshots (test/e2e/tools/readme-assets/capture.ts): builds
# the product (not with E2E_SKIP_BUILD=1), starts it fresh with the test IdP
# and sample data only, and writes docs/assets/<screen>-<lang>-<theme>.webp
# in en and ja, light and dark, then records the animated demo of the core
# loop (the served CLI publishes a deck, the app opens it) on another fresh
# product per language: docs/assets/demo-en.webp and demo-ja.webp. It fails
# when a frame would show a secret, a still is over 500 KB, or a demo is over
# 5 MB or 15 s. It runs bin/slidev-spot unless E2E_TARGET=image is given.
readme-assets:
	E2E_TARGET='$(if $(filter file,$(origin E2E_TARGET)),binary,$(E2E_TARGET))' node test/e2e/tools/readme-assets/capture.ts

# The component catalogue, built to ui/storybook-static.
storybook:
	npm --prefix ui run build-storybook

# Built with the Dockerfile's flags, so the size of $(BIN) approximates what
# the image adds to its distroless base (only the VCS stamp differs: the image
# is built without .git in its context). The CLI is packed into
# internal/web/cli (not dist, which vite empties) for the binary to serve
# at /cli/slidev-spot.tgz.
build:
	npm --prefix ui run build
	npm --prefix cli run build
	cd cli && tgz=$$(npm pack --silent --pack-destination ../internal/web/cli) && \
		mv "../internal/web/cli/$$tgz" ../internal/web/cli/slidev-spot.tgz
	CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o $(BIN) ./cmd/slidev-spot

# The environment (PORT, DECKS_PORT, DATA_DIR, PUBLIC_URL, DECKS_URL, ...) is
# passed through unchanged; exec keeps the server in the foreground.
run: build
	exec ./$(BIN)

# One line for e2e/measure.sh, nothing else on stdout. When docker can build
# the Dockerfile: `<N>MB image`, the image size; with E2E_SKIP_BUILD=1 (make
# e2e in CI, after buildx built and loaded the image with its cache) the
# existing $(IMAGE) is measured without building it (and it fails without
# docker or the image). Otherwise (no docker, as in
# the sandbox): `<N>MB contents`, the size of $(BIN) with the UI embedded,
# about all the image puts on top of distroless. MB is 10^6 bytes. Errors go
# to stderr. An existing $(BIN) is measured as it is: measure.sh runs this
# while `make run` (which has just built it) is executing it, and rebuilding
# a running binary fails with "Text file busy".
image-size:
	@if docker info >/dev/null 2>&1; then \
		if [ "$$E2E_SKIP_BUILD" = 1 ] || docker build -q -t $(IMAGE) . >/dev/null; then \
			size=$$(docker image inspect -f '{{.Size}}' $(IMAGE)) || exit 1; \
			echo "$$size" | awk '{ printf "%.1fMB image\n", $$1 / 1000000 }'; \
			exit 0; \
		fi; \
		echo "image-size: docker build failed; printing the size of $(BIN) instead" >&2; \
	fi; \
	if [ "$$E2E_SKIP_BUILD" = 1 ]; then echo "image-size: E2E_SKIP_BUILD=1, but docker is not reachable" >&2; exit 1; fi; \
	test -f $(BIN) || $(MAKE) -s build >/dev/null || exit 1; \
	wc -c < $(BIN) | awk '{ printf "%.1fMB contents\n", $$1 / 1000000 }'
