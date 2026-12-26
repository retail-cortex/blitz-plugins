---
name: validate-and-test
description: Validate Blitz plugin manifests and run Go/Python unit tests for one or all plugins. Use before finishing plugin edits or preparing a pull request.
---

# Validate and Test

Serves specs `002-plugin-contract` (`CONT-06`) and `003-ci-and-release` (`CI-01`, `CI-02`, `CI-03`).

## Steps

1. For all plugins at once, run:
   ```bash
   .agents/scripts/check-all.sh
   ```
2. For a single plugin (Pre-Commit Gate):
   - Always validate manifests first:
     ```bash
     python3 scripts/validate_plugins.py plugins/<name>
     ```
   - Go plugin:
     ```bash
     cd plugins/<name> && gofmt -l . && go vet ./... && go test -race -count=1 ./...
     ```
   - Python plugin:
     ```bash
     cd plugins/<name> && uv run --with pytest pytest
     ```
     (Add `--with <dep>` for any entries listed under `dependencies` in `cli.toml`.)
3. Pre-PR Dist Verification:
   - Run the dist packaging dry-run before opening a PR:
     ```bash
     .agents/scripts/dist-plugin.sh <name>
     ```
4. Fix any contract violations, test failures, or packaging leaks before reporting completion.
