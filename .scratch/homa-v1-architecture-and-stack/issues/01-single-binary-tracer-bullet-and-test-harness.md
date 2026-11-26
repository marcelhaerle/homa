# 01: Single-Binary Tracer Bullet & Test Harness

**What to build:** A runnable, single-binary homelab application that boots cleanly with embedded SQLite (automatic migrations on startup), serves an OpenAPI 3.1 REST API with interactive API documentation, and serves the embedded React web application shell in dark-mode-first styling with a theme toggle. Operators can build and run Homa locally via Make or package it as a multi-architecture Docker container (`linux/amd64` and `linux/arm64`) with zero external service dependencies, while developers have the foundational Go HTTP-boundary test harness, frontend Vitest + MSW test harness, OpenAPI-to-TypeScript client generation, and linting wired end to end.

**Blocked by:** None (can start immediately)

**Status:** ready-for-agent

- [x] Starting the compiled static Go binary (`CGO_ENABLED=0`) initializes an embedded SQLite database (WAL mode, foreign keys enabled, busy timeout configured) and runs embedded migrations automatically on startup without requiring external services.
- [x] The server exposes a versioned OpenAPI 3.1 specification, interactive API documentation, and a system health/status endpoint built with Huma v2 and Chi.
- [x] Navigating to the server root loads the embedded React + Vite + TanStack Router/Query + Tailwind CSS v4 + shadcn/ui application shell implementing Homa's sharp spacing-first design language: strict `0px` corner radius everywhere, neutral cool-slate dark-first theme with light-mode toggle and steel-blue primary accent, subtle tonal surface stepping without boxed cards, self-hosted Inter + JetBrains Mono fonts bundled with zero external CDN requests, a slim collapsible left navigation sidebar + minimal top utility bar, and live system status fetched via the auto-generated `openapi-typescript` / `openapi-fetch` client.
- [x] Root Make targets build the frontend, regenerate `sqlc` and OpenAPI TypeScript types, run Go (`golangci-lint`) and frontend (`Biome`) lint checks, and execute both Go and Vitest test suites using Go 1.26 pinned dev tools and `pnpm`.
- [x] A multi-stage Dockerfile builds a minimal multi-arch (`linux/amd64`, `linux/arm64`) single-container image that serves both the API and embedded web UI on one HTTP port.
- [x] Foundational test harnesses are verified green: a Go HTTP-boundary integration test suite booting the real Huma/Chi router against an in-memory SQLite database with real migrations, and a Vitest + Testing Library + MSW frontend test rendering the shell against OpenAPI-typed mocked responses.
