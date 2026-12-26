# Contributing to Blitz Plugins

Thank you for your interest in contributing to the Blitz Multi-Language Plugin Monorepo!

This repository contains independent, self-contained plugins for the [Blitz CLI and Desktop Application](https://github.com/retail-cortex/blitz) written in Go and Python.

---

## 1. Licensing & Contributor Agreement

All contributions to this repository must be released under the **MIT + NO CLAUDE License (MITNC-1.0)** found in [`LICENSE`](./LICENSE).

By submitting a pull request, issue, or code contribution to this repository, you agree that your contribution is licensed under the terms of the **MIT + NO CLAUDE License (MITNC-1.0)**, including Section 2 (NO CLAUDE EXCLUSION AND RESERVATION OF RIGHTS). All plugins, source code, and assets contributed must comply with this license.

---

## 2. Monorepo Principles & Invariants

To keep plugins modular, relocatable, and independently distributable:

1. **Strict Plugin Isolation**: Every plugin must live exclusively in its own directory under `plugins/<plugin-name>/`. No plugin may import or depend on sibling plugins or shared runtime code outside its folder.
2. **Standard Manifests**: Every plugin must define:
   - `plugin.toml`: Name, version, description, author, and homepage.
   - `cli.toml`: `protocol = "blitz-plugin-cli/v1"`, runtime (`go` or `python`), entrypoints, and `[[commands]]` declarations.
   - `config-parameters.json`: Configuration schema declaring user-configurable settings.
3. **No `pyproject.toml` for Python Plugins**: Python dependencies must be declared exclusively in `cli.toml` under `dependencies = [...]`.
4. **No Committed Binaries**: Compiled executables under `plugins/*/bin/` are excluded by `.gitignore` and must never be committed.

---

## 3. The 4-Stage Plugin SDLC

All contributions must follow the 4-phase Software Development Lifecycle:

### Stage 1: Scaffold & Develop
- **Scaffold**: Use `.agents/scripts/new-plugin.py <name> <go|python> --description "..."`.
- **Go Workspace**: New Go plugins must be added to root `go.work` (`use ./plugins/<name>`).

### Stage 2: Verify (Pre-Commit Gate)
Run the local validation and test suite before staging any commit:
1. **Contract Validation**:
   ```bash
   python3 scripts/validate_plugins.py plugins/<plugin-name>
   ```
2. **Go Plugins**:
   ```bash
   cd plugins/<plugin-name>
   gofmt -l .                   # Must return 0 diffs
   go vet ./...                 # Static analysis
   go test -race -count=1 ./... # Correctness & data race detection
   ```
3. **Python Plugins**:
   ```bash
   cd plugins/<plugin-name>
   uv run --with pytest pytest
   ```

### Stage 3: Dist Dry-Run (Pre-PR Gate)
Verify that release packaging and cross-compilation succeed:
```bash
# Run dist verification for your plugin
.agents/scripts/dist-plugin.sh <plugin-name>

# Run monorepo check across all plugins
.agents/scripts/check-all.sh
```

### Stage 4: Branching, PR & Release
1. **Branch Naming**:
   - `feat/<plugin-name>/<feature>`
   - `fix/<plugin-name>/<bug>`
   - `docs/<plugin-name>/<topic>`
   - `infra/<component>`
2. **PR Scope**: Keep each pull request strictly scoped to a single `plugins/<name>/` directory (plus `go.work` registration for Go plugins).
3. **Commit Messages**: Use conventional commits with plugin scope:
   `feat(<plugin-name>): add feature description` or `fix(<plugin-name>): resolve bug`.
4. **Releases**: Once merged to `main`, individual plugin releases are triggered by pushing a version tag: `<plugin-name>/vX.Y.Z`.
