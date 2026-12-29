# Planus

Planus is a personal to-do manager written in Go: a CLI, a terminal UI and an MCP server over one SQLite database.

## Project rules

- Use TDD for all development: write a failing test, verify the expected failure, implement the minimum code to pass, verify success, then refactor while keeping tests green.
- Keep 100% statement coverage of the Go code: `make cover` must pass. Reach it with real failures (a closed database, a file where a folder must be, a failing writer), not with mocks or interfaces made for tests.
- Use the same packages as Finux and no others: GORM with its SQLite driver, Lip Gloss, Bubbles and Bubble Tea. Add another dependency only when the user asks for it.
- Write the smallest code that fully solves the task. No abstraction, option or setting that nobody asked for.
- Format Go code with `gofmt`. Use tabs in Go files and Makefile recipes and two spaces in other files, as configured in `.editorconfig`.
- Keep project rules in this file; do not duplicate them as ai-memory pages.

## Validation

- Run `make cover` and `go vet ./...`.
- Build development mode with `make dev` and run `./bin/planus-dev`.
- Build production mode with `make prod` and run `./bin/planus`.

## Commits

- Always write commit messages in the commitlint (Conventional Commits) pattern: `type(scope?): subject`, e.g. `feat: add login page`, `fix(api): handle empty body`.
- Never add a `Co-Authored-By` trailer (or any other attribution) for an AI agent to a commit.
