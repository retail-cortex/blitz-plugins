# 003. CI and Release

Status: draft
Depends on: 001-overview, 002-plugin-contract

## Context
GitHub Actions automates schema validation, path-filtered testing per language, and tagged release packaging for individual plugins.

## Goals
- Run fast, targeted CI only on plugins modified in a pull request.
- Cross-compile Go plugins for supported platforms and package clean release archives on prefixed tags.

## Non-goals
- No monolithic test run for unmodified plugins on pull requests.

## Requirements
- **CI-01**: `.github/workflows/validate.yml` runs `python scripts/validate_plugins.py` on `pull_request` and `push` to `main` touching `plugins/**` or `scripts/validate_plugins.py`.
- **CI-02**: `.github/workflows/ci-go.yml` detects changed `plugins/<name>` directories with `runtime = "go"` via `git diff`, then runs `go vet ./...` and `go test -race ./...` in a dynamic matrix with Go dependency caching (`go.sum`).
- **CI-03**: `.github/workflows/ci-python.yml` detects changed `plugins/<name>` directories with `runtime = "python"` via `git diff`, reads `dependencies` from `cli.toml` via `tomllib`, and runs `pytest` via `uv` (skipping gracefully if no tests exist).
- **REL-01**: `.github/workflows/release.yml` triggers on pushed tags matching `*/v*` (`<plugin-name>/vX.Y.Z`), parses `<plugin-name>` and `<version>`, and verifies `plugins/<plugin-name>` exists.
- **REL-02**: For Go plugins, `release.yml` cross-compiles static binaries (`CGO_ENABLED=0`) into `bin/{os}-{arch}/<plugin-name>` for `darwin/arm64`, `darwin/amd64`, `linux/amd64`, and `linux/arm64`.
- **REL-03**: `release.yml` packages the plugin directory into `<plugin-name>-<version>.zip` (preserving directory structure and POSIX executable bits, and excluding `tests/`, `*_test.go`, `__pycache__/`, `*.pyc`, `.pytest_cache/`) and publishes a GitHub Release via `softprops/action-gh-release@v2`. Blitz imports and installs plugins from `.zip` archives.

## Done when
- All four workflow files exist under `.github/workflows/` and pass YAML syntax validation.

## Open questions
- None.
