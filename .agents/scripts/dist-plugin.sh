#!/usr/bin/env bash
# .agents/scripts/dist-plugin.sh
# Verifies distribution packaging / cross-compilation for a plugin before PR.
#
# Usage:
#   .agents/scripts/dist-plugin.sh <plugin-name>
#   .agents/scripts/dist-plugin.sh plugins/<name>
#
# Examples:
#   .agents/scripts/dist-plugin.sh gmail
#   .agents/scripts/dist-plugin.sh plugins/example-py

set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
SCRATCH_DIR="${REPO_ROOT}/.agents/scratch/dist"

if [[ $# -lt 1 ]]; then
  echo "Usage: $0 <plugin-name-or-path>"
  echo "Example: $0 gmail"
  exit 1
fi

RAW_INPUT="$1"
PLUGIN_NAME="$(basename "${RAW_INPUT}")"
PLUGIN_DIR="${REPO_ROOT}/plugins/${PLUGIN_NAME}"

if [[ ! -d "${PLUGIN_DIR}" ]]; then
  echo "Error: plugin directory not found: ${PLUGIN_DIR}" >&2
  exit 1
fi

echo "=================================================="
echo " Dist Dry-Run Verification: ${PLUGIN_NAME}"
echo "=================================================="

# 1. Manifest Validation
echo "==> [1/4] Validating plugin contract manifests..."
python3 "${REPO_ROOT}/scripts/validate_plugins.py" "${PLUGIN_DIR}"

# Determine runtime from cli.toml
CLI_TOML="${PLUGIN_DIR}/cli.toml"
if [[ ! -f "${CLI_TOML}" ]]; then
  echo "Error: cli.toml missing in ${PLUGIN_DIR}" >&2
  exit 1
fi

RUNTIME="$(python3 -c "import tomllib, pathlib; data = tomllib.loads(pathlib.Path('${CLI_TOML}').read_text()); print(data.get('runtime', ''))")"
VERSION="$(python3 -c "import tomllib, pathlib; data = tomllib.loads(pathlib.Path('${PLUGIN_DIR}/plugin.toml').read_text()); print(data.get('version', '0.0.0'))")"

echo "    Plugin:  ${PLUGIN_NAME}"
echo "    Runtime: ${RUNTIME}"
echo "    Version: ${VERSION}"

# Clean scratch output directory
mkdir -p "${SCRATCH_DIR}"
rm -rf "${SCRATCH_DIR:?}/${PLUGIN_NAME}"
mkdir -p "${SCRATCH_DIR}/${PLUGIN_NAME}"

# 2. Build / Package Verification
if [[ "${RUNTIME}" == "go" ]]; then
  echo "==> [2/4] Cross-compiling static Go binaries (CGO_ENABLED=0)..."
  TARGETS=("darwin/arm64" "darwin/amd64" "linux/amd64" "linux/arm64")
  
  for target in "${TARGETS[@]}"; do
    os="${target%/*}"
    arch="${target#*/}"
    out_bin="${SCRATCH_DIR}/${PLUGIN_NAME}/bin/${os}-${arch}/${PLUGIN_NAME}"
    mkdir -p "$(dirname "${out_bin}")"
    echo "    Building ${os}/${arch} -> ${out_bin#${REPO_ROOT}/}..."
    (
      cd "${PLUGIN_DIR}"
      CGO_ENABLED=0 GOOS="${os}" GOARCH="${arch}" \
        go build -ldflags="-s -w" -o "${out_bin}" "./cmd/${PLUGIN_NAME}"
    )
  done

elif [[ "${RUNTIME}" == "python" ]]; then
  echo "==> [2/4] Verifying Python package dependencies and syntax..."
  # Check python files compile cleanly
  python3 -m py_compile $(find "${PLUGIN_DIR}" -name "*.py" ! -path "*/.*")
  echo "    All Python files compiled cleanly."

else
  echo "Error: unsupported runtime: ${RUNTIME}" >&2
  exit 1
fi

# 3. Simulate Release Archive Packaging (matching .github/workflows/release.yml)
echo "==> [3/4] Creating simulated release zip archive..."
ZIPFILE="${SCRATCH_DIR}/${PLUGIN_NAME}-${VERSION}.zip"
rm -f "${ZIPFILE}"

(
  cd "${REPO_ROOT}/plugins"
  zip -r -q "${ZIPFILE}" "${PLUGIN_NAME}" \
    -x "${PLUGIN_NAME}/tests/*" \
    -x "${PLUGIN_NAME}/*_test.go" \
    -x "${PLUGIN_NAME}/**/__pycache__/*" \
    -x "${PLUGIN_NAME}/**/*.pyc" \
    -x "${PLUGIN_NAME}/.pytest_cache/*" \
    -x "${PLUGIN_NAME}/.venv/*" \
    -x "${PLUGIN_NAME}/*.out" \
    -x "${PLUGIN_NAME}/*.test" \
    -x "${PLUGIN_NAME}/.DS_Store"
)

echo "    Created: ${ZIPFILE#${REPO_ROOT}/} ($(du -h "${ZIPFILE}" | cut -f1))"

# 4. Inspect Archive Contents & Invariants
echo "==> [4/4] Verifying archive contents & monorepo invariants..."

# Verify no test files leaked into release archive
LEAKED_TESTS="$(unzip -l "${ZIPFILE}" | grep -E "(_test\.go$|/tests/|\.pytest_cache|__pycache__)" || true)"
if [[ -n "${LEAKED_TESTS}" ]]; then
  echo "Error: test files leaked into distribution archive:" >&2
  echo "${LEAKED_TESTS}" >&2
  exit 1
fi

# Verify no dirty binaries in the actual source plugin directory
if [[ -d "${PLUGIN_DIR}/bin" ]] && [[ -n "$(ls -A "${PLUGIN_DIR}/bin" 2>/dev/null)" ]]; then
  echo "Warning: ${PLUGIN_DIR}/bin contains files in working tree! (Must be gitignored and not committed)" >&2
fi

echo "=================================================="
echo " Dist verification PASSED for ${PLUGIN_NAME} v${VERSION}"
echo " Archive ready in .agents/scratch/dist/"
echo "=================================================="
