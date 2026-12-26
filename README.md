# Blitz Multi-Language Plugin Monorepo

A single GitHub monorepo hosting self-contained, standalone plugins for the [Blitz CLI](https://github.com/retail-cortex/blitz) and Desktop Application written in **Go** and **Python**.

Each directory under `plugins/` conforms to the Blitz plugin contract and can be loaded dynamically or installed via:
```bash
blitz --plugin-dir ./plugins/<plugin-name>
blitz plugin install ./plugins/<plugin-name>
```

---

## 1. Repository Layout

```text
.
├── .github/
│   └── workflows/
│       ├── ci-go.yml             # Path-filtered CI for changed Go plugins
│       ├── ci-python.yml         # Path-filtered CI for changed Python plugins
│       ├── validate.yml          # Validates plugin.toml, cli.toml, config-parameters.json
│       └── release.yml           # Cross-compiles Go binaries & packages releases on prefixed tags
├── plugins/
│   ├── example-go/               # Minimal working Go plugin
│   │   ├── plugin.toml
│   │   ├── cli.toml
│   │   ├── config-parameters.json
│   │   ├── go.mod
│   │   ├── go.sum
│   │   └── cmd/
│   │       └── example-go/
│   │           ├── main.go
│   │           └── main_test.go
│   └── example-py/               # Minimal working Python plugin
│       ├── plugin.toml
│       ├── cli.toml
│       ├── config-parameters.json
│       ├── cli/
│       │   └── main.py
│       └── tests/
│           └── test_main.py
├── scripts/
│   └── validate_plugins.py       # Zero-dependency Python 3.11+ validator for CI
├── go.work                       # Links Go plugins for local development
├── .gitignore
└── README.md
```

### Architectural Invariants
1. **Self-Contained Plugins:** When Blitz installs a plugin (`blitz plugin install ./plugins/<name>`), it copies and hashes *only* that plugin's directory. No cross-plugin runtime imports or external shared libraries outside `plugins/<name>/` are allowed.
2. **Single Source of Truth for Python Dependencies:** Blitz reads `python` and `dependencies` directly from `cli.toml` to provision isolated `PyEnvs` virtual environments. No `pyproject.toml` is required.
3. **Go Workspace:** The root `go.work` references local Go plugins so editors and language servers (gopls) function across the repository.

---

## 2. Blitz Plugin Contract

Every plugin directory must contain:

- **`plugin.toml`**: Metadata including `name`, `version`, `description`, `author`, and `homepage`. Names must match `^[a-z0-9._-]+$` and cannot be `enable` or `disable`.
- **`cli.toml`**: Command specifications specifying `protocol = "blitz-plugin-cli/v1"`, `runtime` (`"go"` or `"python"`), entrypoints, and `[[commands]]` declarations.
- **`config-parameters.json`**: JSON array declaring user configuration schema (`key`, `display_name`, `description`, `type`, `default_value`). Allowed types: `string`, `number`, `boolean`, `select` (requires `list_values`), and `string_array`.

### Runtime Execution & Output Envelope
When invoked, plugins receive:
- `argv[1]`: Subcommand name (e.g. `greet`).
- `BLITZ_WORKSPACE_DIR`: Absolute path to active workspace. Plugins must exit non-zero if this variable is unset or empty.
- `BLITZ_PLUGIN_CONFIG`: JSON-encoded plugin configuration string.

Plugins output a JSON envelope to standard output:
```json
{
  "protocol": "blitz-plugin-cli/v1",
  "status": "ok",
  "message": "Hello, world! (workspace: /path/to/workspace, env: development)",
  "reload": false
}
```

---

## 3. Adding a New Plugin

### Adding a Go Plugin
1. Create directory `plugins/<plugin-name>/`.
2. Add `plugin.toml`, `cli.toml`, and `config-parameters.json`:
   ```toml
   # cli.toml
   protocol = "blitz-plugin-cli/v1"
   runtime = "go"
   binary = "bin/{os}-{arch}/<plugin-name>"
   source = "cmd/<plugin-name>"
   timeout = "60s"

   [[commands]]
   name = "run"
   summary = "Execute command"
   usage = "<plugin-name> run"
   writes_workspace = false
   network = false
   reload_workspace = false
   ```
3. Initialize Go module:
   ```bash
   cd plugins/<plugin-name>
   go mod init github.com/retail-cortex/blitz-plugins/plugins/<plugin-name>
   ```
4. Register the module in root `go.work`:
   ```go
   use (
       ./plugins/example-go
       ./plugins/<plugin-name>
   )
   ```
5. Place your Go source and unit tests under `cmd/<plugin-name>/`.

### Adding a Python Plugin
1. Create directory `plugins/<plugin-name>/`.
2. Add `plugin.toml`, `cli.toml`, and `config-parameters.json`:
   ```toml
   # cli.toml
   protocol = "blitz-plugin-cli/v1"
   runtime = "python"
   entrypoint = "cli/main.py"
   python = ">=3.11"
   dependencies = []
   timeout = "60s"

   [[commands]]
   name = "run"
   summary = "Execute command"
   usage = "<plugin-name> run"
   writes_workspace = false
   network = false
   reload_workspace = false
   ```
3. Create `cli/main.py` implementing the command handler and JSON envelope output.
4. Add tests under `tests/` (e.g. `tests/test_main.py`).

---

## 4. Local Testing & Verification

### Validate Plugin Schemas
Run the zero-dependency Python 3.11+ validator against all plugins or a specific directory:
```bash
# Validate all plugins
python3 scripts/validate_plugins.py

# Validate a specific plugin directory
python3 scripts/validate_plugins.py plugins/example-go
```

### Run Plugin Test Suites & Builds

#### Building & Testing Go Plugins
In Go workspace mode (`go.work`), running `go build ./...` directly from the root will fail because the root directory itself does not contain a `go.mod`. You can build and test Go plugins using either pattern below:

**Option A: Inside the plugin directory (standard SDLC pattern)**
```bash
cd plugins/gmail
go vet ./...
go test -race -count=1 ./...
go build ./cmd/gmail
```

**Option B: From the monorepo root (specifying module paths)**
```bash
# Vet and test all Go plugins across the monorepo:
go vet ./plugins/example-go/... ./plugins/gmail/...
go test -race -count=1 ./plugins/example-go/... ./plugins/gmail/...

# Build all Go plugin binaries from root:
go build ./plugins/example-go/cmd/... ./plugins/gmail/cmd/...

# Or build a specific plugin binary from root:
go build -o .agents/scratch/gmail ./plugins/gmail/cmd/gmail
```

#### Running Python Plugin Tests
```bash
cd plugins/example-py
uv run --with pytest pytest
```

#### Monorepo Automated Pre-PR Check
```bash
# Runs validator, Go vet/tests (-race), and Python tests across all plugins
.agents/scripts/check-all.sh

# Verifies distribution packaging & Go cross-compilation for a specific plugin
.agents/scripts/dist-plugin.sh <plugin-name>
```

### Local Blitz CLI Commands
```bash
# Load directly during a session
blitz --plugin-dir ./plugins/example-go

# Install into Blitz plugin registry
blitz plugin install ./plugins/example-go
blitz plugin install ./plugins/example-py

# Run commands
blitz plugin run example-go greet "Developer"
blitz plugin run example-py greet "Developer"
```

---

## 5. Continuous Integration & Releases

### CI Workflows
- **`validate.yml`**: Triggers on PR and push to `main` touching `plugins/**` or `scripts/validate_plugins.py` to ensure schema contracts are maintained.
- **`ci-go.yml`**: Detects modified Go plugins using `git diff`, sets up Go with `go.sum` dependency caching, and runs `go vet` and `go test -race ./...` in parallel via a dynamic matrix.
- **`ci-python.yml`**: Detects modified Python plugins, dynamically extracts dependencies declared in `cli.toml`, and runs `pytest` via `uv`.

### Releasing via Prefixed Git Tags
Releases are triggered by pushing a Git tag prefixed with the plugin name and version:
`<plugin-name>/vX.Y.Z` (e.g. `example-go/v0.1.0` or `example-py/v1.0.0`).

When pushed:
1. The `release.yml` workflow parses the plugin name and version from the tag.
2. For Go plugins, cross-compiles static binaries (`CGO_ENABLED=0`) across:
   - `darwin/arm64`
   - `darwin/amd64`
   - `linux/amd64`
   - `linux/arm64`
3. Packages the plugin into `<plugin-name>-<version>.zip` (preserving directory structure and POSIX permissions, excluding test files and build caches). Blitz natively imports and installs plugins from `.zip` packages.
## 6. Contributing & License

### Contributing
Please read [`CONTRIBUTING.md`](./CONTRIBUTING.md) for details on our code of conduct, development lifecycle, and pull request process.

### License
This repository and all contributed plugins are licensed under the **MIT + NO CLAUDE License (MITNC-1.0)**. See [`LICENSE`](./LICENSE) for the full text. All users and contributors must release their plugins under this license.
