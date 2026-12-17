# Common tasks. Run `make help`.
SHELL := /bin/bash
.DEFAULT_GOAL := help
DEV_COMPOSE := docker compose -f dev/docker-compose.dev.yml
DEV_PASSWORD := slynk-dev-pass

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2}'

build: ## Build the panel binary into ./bin
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/slynk ./cmd/slynk

test: ## Go unit + API tests (race detector on)
	go test -race -count=1 ./...

lint: ## go vet, golangci-lint, JS lint + type-check, contrast check
	go vet ./...
	golangci-lint run ./...
	cd e2e && npm run --silent lint && npm run --silent typecheck && npm run --silent typecheck:web
	node scripts/contrast.mjs > /dev/null

demo-build: ## Build the no-Docker demo
	go build -o bin/slynk-demo ./cmd/slynk-demo

demo: demo-build ## Run the demo on http://127.0.0.1:8443 (fake VPN/qBittorrent/Jellyfin, sample data)
	bin/slynk-demo

e2e: demo-build ## Browser tests (Playwright) against the demo, incl. accessibility
	cd e2e && npx playwright test --project=demo

dev-stack: ## Start REAL qBittorrent + Jellyfin + panel with a fake VPN (needs Docker)
	mkdir -p dev/data/{qbittorrent,jellyfin/config,jellyfin/cache,slynk,scan,clamav,media/library}
	chmod -R 777 dev/data
	DEV_PASSWORD_HASH=$$(echo $(DEV_PASSWORD) | go run ./cmd/slynk hashpw) $(DEV_COMPOSE) up -d --build
	node e2e/stack/bootstrap.mjs
	DEV_PASSWORD_HASH=$$(echo $(DEV_PASSWORD) | go run ./cmd/slynk hashpw) $(DEV_COMPOSE) up -d --force-recreate slynk
	@echo "Panel: http://127.0.0.1:18443  (password: $(DEV_PASSWORD))   Jellyfin: http://127.0.0.1:18096"

dev-stack-down: ## Stop the dev stack and remove its containers/networks (delete dev/data yourself for a clean slate)
	DEV_PASSWORD_HASH=x $(DEV_COMPOSE) down -v

e2e-stack: ## Browser tests against the real dev stack (run `make dev-stack` first)
	cd e2e && npx playwright test --project=stack

screenshots: demo-build ## Regenerate README screenshots from the demo
	cd e2e && node screenshots.mjs

brand: ## Regenerate logos, icons, favicons and social images
	cd e2e && node brand.mjs

secrets-scan: ## Scan the working tree and git history for secrets
	gitleaks git --redact -v
	gitleaks dir --redact -v .

.PHONY: help build test lint demo-build demo e2e dev-stack dev-stack-down e2e-stack screenshots brand secrets-scan
