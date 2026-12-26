#!/usr/bin/env sh
# Run schema validation and tests for all plugins in the repository.
#
# Usage:
#   .agents/scripts/check-all.sh
#
# Needs:
#   python3 (>=3.11), go (>=1.22), and uv (for Python plugin pytest runs).

set -eu

REPO_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$REPO_ROOT"

echo "==> Validating plugin manifests"
python3 scripts/validate_plugins.py

for plugin_dir in plugins/*; do
  [ -d "$plugin_dir" ] || continue
  [ -f "$plugin_dir/cli.toml" ] || continue

  if grep -q 'runtime = "go"' "$plugin_dir/cli.toml"; then
    echo "==> Checking Go plugin: $plugin_dir"
    (cd "$plugin_dir" && go vet ./... && go test -race ./...)
  elif grep -q 'runtime = "python"' "$plugin_dir/cli.toml"; then
    echo "==> Checking Python plugin: $plugin_dir"
    if [ -d "$plugin_dir/tests" ]; then
      deps=$(python3 -c '
import tomllib
with open("'"$plugin_dir"'/cli.toml", "rb") as f:
    data = tomllib.load(f)
print(" ".join(f"--with {d}" for d in data.get("dependencies", [])))
')
      # shellcheck disable=SC2086
      (cd "$plugin_dir" && uv run --with pytest $deps pytest)
    else
      echo "    (no tests directory, skipping)"
    fi
  fi
done

echo "==> All checks passed!"
