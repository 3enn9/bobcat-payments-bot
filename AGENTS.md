# Repository Guidelines

## Project Structure

This is a Go 1.23 service. `cmd/main.go` is the application entry point. Business logic and integrations live under `internal/`: `domain/` defines core types, `usecase/` holds application operations, and packages such as `banks/`, `db/`, `tg/`, `scheduler/`, and `config/` provide supporting services. HTTP handlers are in `transport/http/handlers/`, with routing in `transport/router.go`. The repository currently has no dedicated test or asset directories. Docker deployment files are at the root.

## Build, Test, and Development

- `go run ./cmd` starts the service locally; configure required values in a local `.env` file.
- `go build ./cmd` compiles the application.
- `go test ./...` runs all Go tests (there are no test files yet).
- `go vet ./...` runs Go's static checks.
- `docker compose up --build` builds and starts the app with Caddy; Compose expects `.env` and the configured external network.

Run `gofmt -w <changed.go files>` before submitting Go changes. Keep dependencies managed through `go.mod` and `go.sum`.

## Style and Naming

Follow standard Go formatting and idioms: tabs as produced by `gofmt`, exported identifiers in `MixedCaps`, and unexported identifiers in `mixedCaps`. Keep package names short and lowercase. Use descriptive filenames and keep implementation close to its owning package. Place reusable business types in `internal/domain/` rather than transport handlers.

## Testing

Add tests alongside the package they cover, using `*_test.go` and Go's `testing` package. Name tests `Test<Behavior>` and cover normal and failure paths, especially payment and integration logic. Run `go test ./...` after changes; use focused package tests while iterating.

## Commits and Pull Requests

Recent commits use short, imperative summaries, sometimes with prefixes such as `fix`; examples include `fix bugs` and `add shutdown`. Keep commit subjects concise and action-oriented. PRs should explain the behavior change, list relevant configuration or deployment effects, link related issues when available, and include test results. Add screenshots only when a change affects a user-visible interface.

## Configuration and Secrets

Keep credentials and environment-specific values in `.env`; do not commit secrets. Docker Compose loads this file for the app and mounts it read-only for Caddy. Update deployment documentation when adding required configuration keys.
