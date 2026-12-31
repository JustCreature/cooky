.DEFAULT_GOAL := help
GOLANGCI_VERSION := 2.16.0
LINT := bin/golangci-lint
# What the caller sets wins over .env, for example: DATA_DIR=./data-dev make run
LOAD_ENV := given=$$(export -p); if [ -f .env ]; then set -a; . ./.env; set +a; fi; eval "$$given"
NPM := npm --prefix web

.PHONY: help setup dev dev-web build build-web run lint lint-go lint-web fmt test test-go test-web e2e \
	exam openapi secrets check backup journal serve-https build-pi deploy-pi laptop-start laptop-stop

help: ## Show this help
	@awk 'BEGIN {FS = ":.*## "} /^[a-z0-9-]+:.*## / {printf "  %-14s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

$(LINT):
	./scripts/install-golangci-lint.sh $(GOLANGCI_VERSION)

web/node_modules: web/package-lock.json
	$(NPM) ci --no-fund --no-audit
	@touch $@

setup: $(LINT) web/node_modules ## Install dependencies and pinned tools
	go mod download

dev: ## Run the server from source (serves the last web build)
	@$(LOAD_ENV); go run ./cmd/server

dev-web: web/node_modules ## Run the web app with hot reload; needs "make dev" running
	@$(LOAD_ENV); $(NPM) run dev

build-web: web/node_modules ## Export the web app
	$(NPM) run build

build: build-web ## Build bin/cooky with the web app inside
	CGO_ENABLED=0 go build -tags embedweb -trimpath -o bin/cooky ./cmd/server

run: build ## Build and run the binary
	@$(LOAD_ENV); ./bin/cooky

lint: lint-go lint-web ## Run all linters and type checks

lint-go: $(LINT)
	$(LINT) run

lint-web: web/node_modules
	$(NPM) run typecheck
	$(NPM) run lint
	@$(NPM) run api-types -- --check || { echo "web/src/api/schema.d.ts is stale: run make openapi" >&2; exit 1; }

fmt: $(LINT) ## Format the Go code
	$(LINT) fmt

test: test-go test-web ## Run all tests except Playwright

test-go:
	go test -race ./...

test-web: web/node_modules
	$(NPM) test

# Playwright stops its servers only after an INT. The shell reacts to signals at once only while it waits.
e2e: build ## Run Playwright against the real binary
	@trap 'kill -INT $$first $$second 2>/dev/null; wait; exit 130' INT TERM; \
	$(NPM) run e2e -- --shard=1/2 & first=$$!; \
	E2E_PORT=18190 $(NPM) run e2e -- --shard=2/2 & second=$$!; \
	wait $$first; status=$$?; wait $$second && exit $$status

# MODEL=gemini-3.1-flash-lite, CASES=timer (part of a name), REPEAT=3, REQUESTS=100 (at most), COMPARE=<earlier results>, RESUME=<results of a run
# that has stopped>, NOTE="what has changed". With RESUME and COMPARE of complete results, it only compares them. Limits of another key:
# PER_MINUTE=, TOKENS_PER_MINUTE=. A complete exam gets a line in docs/exam-history.md, and all answers are in data/exams
exam: ## Measure the assistant with real Gemini questions and a made-up kitchen; costs about 200 requests
	@$(LOAD_ENV); go run ./cmd/exam -version "$$(git describe --always --dirty)" $(if $(MODEL),-model "$(MODEL)") $(if $(CASES),-cases "$(CASES)") \
		$(if $(REPEAT),-repeat "$(REPEAT)") $(if $(REQUESTS),-requests "$(REQUESTS)") $(if $(PER_MINUTE),-per-minute "$(PER_MINUTE)") \
		$(if $(TOKENS_PER_MINUTE),-tokens-per-minute "$(TOKENS_PER_MINUTE)") $(if $(RESUME),-resume "$(RESUME)") $(if $(COMPARE),-compare "$(COMPARE)") $(if $(NOTE),-note "$(NOTE)")

openapi: web/node_modules ## Regenerate the API spec and TypeScript types after API changes
	go run ./cmd/server openapi > docs/openapi.yaml.tmp
	mv docs/openapi.yaml.tmp docs/openapi.yaml
	$(NPM) run api-types

secrets: ## Check tracked and staged files for keys
	./scripts/check-secrets.sh

check: lint test secrets ## Everything to run before a push (faster with: make -j4 check)

backup: build ## Snapshot the database and upload it to RCLONE_REMOTE
	@./scripts/backup.sh

journal: ## Print what people have asked for on a day: make journal DAY=2026-12-30 FROM=18:00 TO=19:30
	@$(LOAD_ENV); go run ./cmd/server journal $(DAY) $(FROM) $(TO)

serve-https: ## Publish the local server to your tailnet over HTTPS
	@$(LOAD_ENV); port=$${ADDR##*:}; tailscale serve --bg "http://127.0.0.1:$${port:-8080}"

laptop-start: build ## Keep the app running on this Mac, also after a restart; run it again to update
	./deploy/laptop.sh start

laptop-stop: ## Stop the background service on this Mac
	./deploy/laptop.sh stop

build-pi: build-web ## Build bin/cooky-arm64 for a Raspberry Pi with a 64-bit system
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -tags embedweb -trimpath -o bin/cooky-arm64 ./cmd/server

deploy-pi: build-pi ## Install or update the app on a Raspberry Pi: make deploy-pi PI=pi@raspberrypi.local
	./deploy/deploy-pi.sh "$(PI)"
