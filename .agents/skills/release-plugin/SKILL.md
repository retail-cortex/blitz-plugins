---
name: release-plugin
description: Prepare and tag a release for an individual Blitz plugin using the <plugin-name>/vX.Y.Z tag format that triggers .github/workflows/release.yml.
---

# Release Plugin

Serves spec `003-ci-and-release` (`REL-01`, `REL-02`, `REL-03`).

## Steps

1. Confirm the target `<plugin-name>` and semantic version `X.Y.Z`.
2. Update `version = "X.Y.Z"` in `plugins/<plugin-name>/plugin.toml`.
3. Validate and test the plugin:
   ```bash
   python3 scripts/validate_plugins.py plugins/<plugin-name>
   ```
   - Go: `cd plugins/<plugin-name> && go vet ./... && go test -race ./...`
   - Python: `cd plugins/<plugin-name> && uv run --with pytest pytest`
4. Commit the version bump using conventional commits:
   `chore(<plugin-name>): release vX.Y.Z`
5. Create and push the prefixed tag to trigger `.github/workflows/release.yml`:
   ```bash
   git tag <plugin-name>/vX.Y.Z
   git push origin main <plugin-name>/vX.Y.Z
   ```
6. Note that `release.yml` cross-compiles Go binaries (`darwin/arm64`, `darwin/amd64`, `linux/amd64`, `linux/arm64` with `CGO_ENABLED=0`), packages `<plugin-name>-vX.Y.Z.zip` (for native Blitz import), and publishes the GitHub Release.
