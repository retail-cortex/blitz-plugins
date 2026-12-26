# 001. Overview

Status: draft
Kind: software
Depends on: none

## Context
This repository is a multi-language GitHub monorepo housing self-contained Blitz plugins written in Go and Python. Each directory under `plugins/` is an independent, installable unit compatible with `blitz --plugin-dir <path>` and `blitz plugin install <path>`.

## Goals
- Host multiple standalone Go and Python Blitz plugins in one repository.
- Enforce strict isolation so installing a single plugin directory works without external shared libraries.
- Provide working reference examples (`example-go` and `example-py`) and developer scaffolding.
- Automate validation, path-filtered testing, and tagged binary/archive releases via GitHub Actions.

## Non-goals
- No shared runtime library directory outside `plugins/<name>/` imported by plugins at runtime.
- No `pyproject.toml` requirement for Python plugins; `cli.toml` is the single source of truth for Python dependencies.
- No unified monorepo-wide release version; each plugin is versioned and released independently.

## Requirements
- **MONO-01**: Every directory under `plugins/` must be a self-contained Blitz plugin with no runtime imports from sibling plugins or root shared folders.
- **MONO-02**: Root `go.work` must list all Go plugin modules under `plugins/` so local `go` tooling works across the repository.
- **MONO-03**: Root `.gitignore` must exclude `plugins/*/bin/`, `__pycache__/`, `*.pyc`, `.pytest_cache/`, `.venv/`, and OS junk files (`.DS_Store`, `Thumbs.db`).
- **MONO-04**: Primary audience is internal and external Blitz plugin developers adding, testing, and maintaining Go and Python plugins.

## Done when
- `plugins/example-go` and `plugins/example-py` exist and pass validation and unit tests.
- Root `go.work`, `.gitignore`, `scripts/validate_plugins.py`, and `.github/workflows/` are in place and documented in `README.md`.

## Open questions
- None.
