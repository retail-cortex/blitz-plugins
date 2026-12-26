# Blitz Multi-Language Plugin Monorepo

## How to work here
- Follow the 4-phase SDLC below for any plugin addition or change.
- Run `python3 scripts/validate_plugins.py` and the affected plugin's tests before finishing any change.
- Keep pull requests and edits scoped to a single plugin whenever possible.
- Use conventional commits with the plugin name as scope (e.g., `feat(example-go): add flag`).
- Update `.agents/specs/` when changing the plugin contract or CI/release behavior.

## Plugin SDLC (Software Development Lifecycle)
All plugins follow a uniform 4-stage lifecycle ensuring consistency across development, testing, distribution, and release:

```
[1. Scaffold & Develop] ──> [2. Verify (Pre-Commit)] ──> [3. Dist (Pre-PR)] ──> [4. PR & Release]
```

### Phase 1: Scaffold & Develop
- **Scaffold**: `python3 .agents/scripts/new-plugin.py <name> <go|python> --description "..."`
- **Isolation rule**: All code, dependencies, and assets must live under `plugins/<name>/`.
  - Go: add modules to `go.work` at root (`go.work use ./plugins/<name>`), never import sibling plugins.
  - Python: list dependencies exclusively in `cli.toml` (`[dependencies]`), never create `pyproject.toml`.
- **Runtime contract**: Implement CLI envelope on stdout (`protocol = "blitz-plugin-cli/v1"`), read commands from `argv[1]`, require `BLITZ_WORKSPACE_DIR`, and parse `BLITZ_PLUGIN_CONFIG` safely.

### Phase 2: Verify (Pre-Commit Gate)
Run the complete test and lint suite locally before staging files:
1. **Contract validation**:
   ```bash
   python3 scripts/validate_plugins.py plugins/<name>
   ```
2. **Unit tests & static analysis**:
   - Go plugins:
     ```bash
     cd plugins/<name>
     gofmt -l .                   # Must return 0 diffs
     go vet ./...                 # Static checks
     go test -race -count=1 ./... # Concurrency & correctness
     ```
   - Python plugins:
     ```bash
     cd plugins/<name>
     uv run --with pytest pytest  # Add --with <dep> for dependencies in cli.toml
     ```
3. **Repository hygiene**:
   - Pre-commit secret scanning hook active (`.githooks/pre-commit`).
   - Check `git status` — confirm no binaries exist under `plugins/*/bin/` and working files stay in `.agents/scratch/`.

### Phase 3: Dist & Dry-Run Packaging (Pre-PR Gate)
Simulate the full CI build and release archive packaging before opening a pull request:
1. **Run the dist verification script**:
   ```bash
   .agents/scripts/dist-plugin.sh <name>
   ```
   This automated gate:
   - Validates manifests against schema (`validate_plugins.py`).
   - For Go: cross-compiles static binaries (`CGO_ENABLED=0`) across all 4 release targets (`darwin/arm64`, `darwin/amd64`, `linux/amd64`, `linux/arm64`) into `.agents/scratch/dist/`.
   - For Python: validates bytecode compilation and syntax.
   - Builds simulated release archive `<name>-<version>.zip` and verifies no tests (`*_test.go`, `tests/`), `.venv`, or bytecode leak into the archive.
2. **Full monorepo check**:
   ```bash
   .agents/scripts/check-all.sh
   ```

### Phase 4: PR & Release Tagging
1. **Branching & PR scoping**:
   - Follow the **Branching Strategy** below: branch from `main`, keep PRs scoped strictly to `plugins/<name>/` (+ `go.work` for Go).
   - Commit message: `feat(<name>): <description>` (conventional commits).
   - Trace requirements to specs if applicable (`Implements: CONT-01`).
2. **Release tagging**:
   - Once merged to `main`, push a version-prefixed tag to trigger `.github/workflows/release.yml`:
     ```bash
     git tag <plugin-name>/vX.Y.Z
     git push origin <plugin-name>/vX.Y.Z
     ```

### Branching Strategy & Monorepo Isolation
Because this monorepo hosts multiple independent plugins released on decoupled schedules, strict branch scoping is enforced:

#### 1. Branch Naming Taxonomy
Every branch must be prefixed with the change type and scoped to the plugin:
- `feat/<plugin-name>/<feature>` — new plugin or feature (e.g. `feat/gmail/auth-flow`)
- `fix/<plugin-name>/<bug>` — bug fix (e.g. `fix/gmail/mime-crlf-handling`)
- `docs/<plugin-name>/<topic>` — plugin documentation (e.g. `docs/gmail/oauth-setup`)
- `infra/<component>` — monorepo CI or harness changes (e.g. `infra/ci-go-cache`)

#### 2. Isolation Rules
- **Single-Plugin Scope**: A feature/fix branch touches exactly one `plugins/<name>/` directory (plus root `go.work` when registering a Go module). Never mix changes across multiple plugins in the same branch.
- **Base Branch**: Always branch from `origin/main`. Rebase onto `main` before opening a pull request (`git rebase origin/main`).
- **Parallel Development via Worktrees**: For working on multiple plugins in parallel without checkout conflicts:
  ```bash
  git worktree add ../blitz-<plugin> -b feat/<plugin>/<feature> main
  ```

#### 3. PR & Merge Policy
- **Merge Style**: Squash-and-merge or rebase-and-merge to `main`.
- **Commit Format**: Conventional commit syntax with plugin scope: `feat(<name>): <description>` or `fix(<name>): <description>`.
- **Independent Tagged Releases**: Releases are triggered solely from `main` via `<plugin-name>/vX.Y.Z` tags, ensuring completely decoupled release lifecycles.

## Project
A multi-language GitHub monorepo housing self-contained Blitz plugins written in Go and Python. Each directory under `plugins/` is an independent plugin compatible with `blitz --plugin-dir <path>` and `blitz plugin install <path>`.

Kind: `software`

## Stack & Commands
- **Validation (zero-dep Python 3.11+):** `python3 scripts/validate_plugins.py` (or pass specific `plugins/<name>` paths)
- **Go plugins (`go.work` at root, Go 1.22+):**
  - Test all in a plugin: `cd plugins/<name> && go test -race ./...`
  - Single test: `cd plugins/<name> && go test -race -run TestName ./...`
  - Vet: `cd plugins/<name> && go vet ./...`
  - Build: `cd plugins/<name> && go build ./cmd/<name>`
- **Python plugins (Python >=3.11, deps in `cli.toml`):**
  - Test all in a plugin: `cd plugins/<name> && uv run --with pytest pytest`
  - Single test: `cd plugins/<name> && uv run --with pytest pytest tests/test_main.py::test_name`
- **Local Blitz testing:** `blitz --plugin-dir ./plugins/<name>`, `blitz plugin install ./plugins/<name>`, `blitz plugin run <name> <command>`

## Layout
- `plugins/<name>/`: Self-contained Go or Python plugin (`plugin.toml`, `cli.toml`, `config-parameters.json`, source, tests).
- `plugins/example-go/`: Reference Go plugin (`go.mod`, `go.sum`, `cmd/example-go/`).
- `plugins/example-py/`: Reference Python plugin (`cli/main.py`, `tests/test_main.py`).
- `scripts/validate_plugins.py`: Zero-dependency schema/contract validator used by CI.
- `.github/workflows/`: `validate.yml`, `ci-go.yml`, `ci-python.yml`, `release.yml`.
- `go.work`: Workspace linking all Go plugins for local tooling.
- `.agents/`: Shared agent instructions, specs, skills, scripts, agents, rules, and guardrails.

Working files (downloads, drafts, test data) go in `.agents/scratch/`, which git ignores.

## Scripts
- `.agents/scripts/new-plugin.py`: Scaffolds a new Go or Python plugin under `plugins/<name>/` and registers Go plugins in `go.work` (`python3 .agents/scripts/new-plugin.py <name> <go|python>`).
- `.agents/scripts/dist-plugin.sh`: Dry-run dist script that verifies cross-compilation (Go) or dependencies (Python) and release archive packaging before PR (`.agents/scripts/dist-plugin.sh <name>`).
- `.agents/scripts/check-all.sh`: Runs `scripts/validate_plugins.py`, Go vet/tests (`-race`), and Python `pytest` across all plugins (`.agents/scripts/check-all.sh`).

## Specifications
The specs in `.agents/specs/` (indexed in `.agents/specs/README.md`) define what this project must do:
- `001-overview.md` — Purpose, audience, and monorepo invariants.
- `002-plugin-contract.md` — Manifest schemas, runtime JSON envelope, and validator.
- `003-ci-and-release.md` — Path-filtered CI workflows and tagged releases.

When a spec changes, revisit the skills with `/skills update` and the agents with `/agents update`.

## Conventions
- `plugin.toml` `name`: 1–64 lowercase chars (`a-z`, `0-9`, `.`, `_`, `-`); cannot be `enable` or `disable`.
- `cli.toml`: `protocol = "blitz-plugin-cli/v1"`, `runtime` is `"go"` or `"python"`.
- Runtime output: JSON envelope on stdout with `protocol`, `status`, `message`, `reload`. Missing `BLITZ_WORKSPACE_DIR` exits non-zero with a stderr error.
- Releases: Push prefixed tag `<plugin-name>/vX.Y.Z` to trigger `.github/workflows/release.yml`.

## Boundaries
- Never add shared runtime libraries outside `plugins/<name>/` imported by plugins at runtime.
- Never add `pyproject.toml` inside Python plugins; `cli.toml` is the single source of truth for Python dependencies.
- Never commit compiled binaries under `plugins/*/bin/`.
- Never commit secrets or credentials (enforced by `.githooks/pre-commit`).

## Gotchas
- `go.work` must be updated whenever a new Go plugin module is added.
- `release.yml` cross-compiles Go plugins with `CGO_ENABLED=0` for `darwin/arm64`, `darwin/amd64`, `linux/amd64`, and `linux/arm64`, and excludes `tests/` and `*_test.go` from the release `.zip` archive.

## Harness Locations
- Skills: `.agents/skills/<name>/SKILL.md`
- Support scripts: `.agents/scripts/`
- Agents: `.agents/agents/<name>.md`
- Rules & guardrails: `.agents/rules/`, `.agents/guardrails/`
- Scheduled workers: `.agents/workers/`

@EXPERIENCE.md
