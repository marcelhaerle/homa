VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "0.1.0-dev")
PNPM := corepack pnpm
GO_TOOL := go tool -modfile=tools.mod

.PHONY: help generate generate-sqlc generate-api web-install web-build build test test-go test-web lint lint-go lint-web dev-api dev-web docker-build docker-build-multiarch clean

help: ## Show available Make targets
	@grep -E '^[a-zA-Z0-9_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-22s %s\n", $$1, $$2}'

generate-sqlc: ## Regenerate Go SQL code via pinned sqlc
	$(GO_TOOL) sqlc generate

generate-api: ## Export OpenAPI 3.1 spec and regenerate frontend TypeScript types
	go run ./cmd/homa -export-openapi openapi.json
	cd web && $(PNPM) generate:api

generate: generate-sqlc generate-api ## Regenerate sqlc and OpenAPI TypeScript client

web-install: ## Install frontend dependencies with pnpm
	cd web && $(PNPM) install

web-build: ## Typecheck and build the embedded React frontend
	cd web && $(PNPM) build

build: web-build ## Build single static Go binary with embedded frontend
	mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o bin/homa ./cmd/homa

test-go: ## Run Go test suite
	go test -v ./...

test-web: ## Run frontend Vitest + MSW test suite
	cd web && $(PNPM) test

test: test-go test-web ## Run all backend and frontend tests

lint-go: ## Run pinned golangci-lint on Go packages
	$(GO_TOOL) golangci-lint run ./...

lint-web: ## Run Biome lint/format check and TypeScript typecheck
	cd web && $(PNPM) lint && $(PNPM) typecheck

lint: lint-go lint-web ## Run all backend and frontend lint checks

dev-api: ## Run Go backend with Air live reload
	$(GO_TOOL) air

dev-web: ## Run Vite frontend dev server
	cd web && $(PNPM) dev

docker-build: ## Build local container image
	docker build --build-arg VERSION=$(VERSION) -t homa:local .

docker-build-multiarch: ## Build multi-architecture container image (amd64 + arm64)
	docker buildx build --platform linux/amd64,linux/arm64 --build-arg VERSION=$(VERSION) -t homa:local .

clean: ## Remove generated build artifacts
	rm -rf bin openapi.json
