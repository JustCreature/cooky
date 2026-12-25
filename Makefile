.DEFAULT_GOAL := help
GOLANGCI_VERSION := 2.16.0
LINT := bin/golangci-lint
LOAD_ENV := if [ -f .env ]; then set -a; . ./.env; set +a; fi

.PHONY: help setup dev build run lint lint-go fmt test test-go openapi secrets check backup serve-https

help: ## Show this help
	@awk 'BEGIN {FS = ":.*## "} /^[a-z0-9-]+:.*## / {printf "  %-14s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

$(LINT):
	./scripts/install-golangci-lint.sh $(GOLANGCI_VERSION)

setup: $(LINT) ## Install dependencies and pinned tools
	go mod download

dev: ## Run the server from source
	@$(LOAD_ENV); go run ./cmd/server

build: ## Build bin/cooky
	CGO_ENABLED=0 go build -trimpath -o bin/cooky ./cmd/server

run: build ## Build and run the binary
	@$(LOAD_ENV); ./bin/cooky

lint: lint-go ## Run all linters and type checks

lint-go: $(LINT)
	$(LINT) run

fmt: $(LINT) ## Format the code
	$(LINT) fmt

test: test-go ## Run all tests except Playwright

test-go:
	go test -race ./...

openapi: ## Regenerate docs/openapi.yaml after API changes
	go run ./cmd/server openapi > docs/openapi.yaml.tmp
	mv docs/openapi.yaml.tmp docs/openapi.yaml

secrets: ## Check tracked and staged files for keys
	./scripts/check-secrets.sh

check: lint test secrets ## Everything to run before a push

backup: build ## Snapshot the database into data/backups
	@$(LOAD_ENV); ./bin/cooky backup

serve-https: ## Publish the local server to your tailnet over HTTPS
	tailscale serve --bg http://127.0.0.1:8080
