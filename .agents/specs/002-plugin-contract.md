# 002. Plugin Contract

Status: draft
Depends on: 001-overview

## Context
Every plugin under `plugins/<name>/` must follow the Blitz plugin CLI contract so it can be validated automatically in CI and executed reliably by Blitz.

## Goals
- Standardize manifest files (`plugin.toml`, `cli.toml`, `config-parameters.json`).
- Standardize CLI runtime inputs, error handling, and JSON output envelope.
- Enforce all contract rules with a zero-dependency Python 3.11+ validator (`scripts/validate_plugins.py`).

## Non-goals
- Does not require a specific internal code layout beyond the declared `source` (Go) or `entrypoint` (Python) paths.

## Requirements
- **CONT-01**: `plugin.toml` must exist and declare non-empty `name`, `version`, `description`, `author`, and `homepage`. `name` must be 1–64 chars matching `^[a-z0-9._-]+$` and must not be `enable` or `disable`.
- **CONT-02**: `cli.toml` must set `protocol = "blitz-plugin-cli/v1"` and `runtime` to `"go"` or `"python"`.
  - Go plugins require `binary`, `source` (existing directory), `go.mod`, and `timeout`.
  - Python plugins require `entrypoint` (existing file), `python` version specifier, `dependencies` list (may be empty), and `timeout`.
- **CONT-03**: `cli.toml` must define at least one `[[commands]]` entry with `name`, `summary`, `usage`, `writes_workspace`, `network`, and `reload_workspace`.
- **CONT-04**: `config-parameters.json` (when present) must be a JSON array of objects with `key`, `display_name`, `description`, `type`, and `default_value`. Allowed types: `string`, `number`, `boolean`, `select` (requires non-empty `list_values`), `string_array`.
- **CONT-05**: At runtime, plugins read the subcommand from `argv[1]`, require non-empty `BLITZ_WORKSPACE_DIR` (exiting non-zero with stderr message if missing), parse `BLITZ_PLUGIN_CONFIG` as JSON (defaulting cleanly if empty), and write a JSON envelope to stdout with `protocol`, `status`, `message`, and `reload`.
- **CONT-06**: `scripts/validate_plugins.py` must use only the Python 3.11+ standard library (`tomllib`, `json`, `re`, `pathlib`, `sys`), accept optional plugin paths, default to all directories under `plugins/`, and exit `1` on any contract violation.

## Done when
- `python3 scripts/validate_plugins.py` exits `0` for all plugins in the repository.
- Both `example-go` and `example-py` have unit tests verifying subcommand dispatch, missing `BLITZ_WORKSPACE_DIR`, config parsing, and JSON envelope output.

## Open questions
- None.
