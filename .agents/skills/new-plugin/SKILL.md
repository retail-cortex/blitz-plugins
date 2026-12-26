---
name: new-plugin
description: Scaffold a new self-contained Go or Python Blitz plugin under plugins/<name>/ with manifests, entrypoint, tests, and go.work registration. Use when asked to create or add a new plugin.
---

# New Plugin

Serves specs `001-overview` (`MONO-01`, `MONO-02`, `MONO-03`) and `002-plugin-contract` (`CONT-01`..`CONT-06`).

## Steps

1. Confirm the plugin `name` (1–64 chars, `^[a-z0-9._-]+$`, not `enable`/`disable`), `runtime` (`go` or `python`), and short `description`.
2. Run the scaffolding script:
   ```bash
   python3 .agents/scripts/new-plugin.py <name> <go|python> --description "<description>"
   ```
   - For Go plugins, this creates `plugin.toml`, `cli.toml`, `config-parameters.json`, `go.mod`, `go.sum`, `cmd/<name>/main.go`, `cmd/<name>/main_test.go`, and adds `./plugins/<name>` to `go.work`.
   - For Python plugins, this creates `plugin.toml`, `cli.toml`, `config-parameters.json`, `cli/main.py`, and `tests/test_main.py` (no `pyproject.toml`).
3. Customize the commands in `cli.toml`, configuration schema in `config-parameters.json`, handler logic, and unit tests. Keep all runtime code self-contained inside `plugins/<name>/`.
4. Verify with `python3 scripts/validate_plugins.py plugins/<name>` and run the plugin's unit tests (`go test -race ./...` or `uv run --with pytest pytest`).
