#!/usr/bin/env python3
"""Zero-dependency Blitz plugin validation script.

Validates plugin.toml, cli.toml, and config-parameters.json across all plugin
directories or explicitly provided directory paths.
"""

from __future__ import annotations

import json
import re
import sys
import tomllib
from pathlib import Path

NAME_PATTERN = re.compile(r"^[a-z0-9._-]+$")
ALLOWED_TYPES = {"string", "number", "boolean", "select", "string_array"}
RESERVED_NAMES = {"enable", "disable"}


def validate_plugin_toml(plugin_dir: Path, errors: list[str]) -> dict | None:
    path = plugin_dir / "plugin.toml"
    if not path.is_file():
        errors.append(f"{plugin_dir}: missing required 'plugin.toml'")
        return None

    try:
        data = tomllib.loads(path.read_text(encoding="utf-8"))
    except Exception as exc:
        errors.append(f"{path}: failed to parse TOML: {exc}")
        return None

    name = data.get("name")
    if not isinstance(name, str) or not (1 <= len(name) <= 64):
        errors.append(
            f"{path}: 'name' must be a string with 1-64 characters, got: {name!r}"
        )
    elif not NAME_PATTERN.match(name):
        errors.append(
            f"{path}: 'name' {name!r} contains invalid characters (allowed: lowercase letters, numbers, '.', '_', '-')"
        )
    elif name in RESERVED_NAMES:
        errors.append(f"{path}: 'name' {name!r} is reserved ('enable' and 'disable' are not allowed)")

    version = data.get("version")
    if not isinstance(version, str) or not version.strip():
        errors.append(f"{path}: 'version' must be a non-empty string, got: {version!r}")

    description = data.get("description")
    if not isinstance(description, str) or not description.strip():
        errors.append(
            f"{path}: 'description' must be a non-empty string, got: {description!r}"
        )

    for field in ("author", "homepage"):
        val = data.get(field)
        if not isinstance(val, str) or not val.strip():
            errors.append(f"{path}: '{field}' must be a non-empty string, got: {val!r}")

    return data


def validate_cli_toml(plugin_dir: Path, errors: list[str]) -> dict | None:
    path = plugin_dir / "cli.toml"
    if not path.exists():
        return None

    if not path.is_file():
        errors.append(f"{path}: expected a file")
        return None

    try:
        data = tomllib.loads(path.read_text(encoding="utf-8"))
    except Exception as exc:
        errors.append(f"{path}: failed to parse TOML: {exc}")
        return None

    protocol = data.get("protocol")
    if protocol != "blitz-plugin-cli/v1":
        errors.append(
            f"{path}: 'protocol' must be 'blitz-plugin-cli/v1', got: {protocol!r}"
        )

    runtime = data.get("runtime")
    if runtime not in ("go", "python"):
        errors.append(f"{path}: 'runtime' must be 'go' or 'python', got: {runtime!r}")
        return data

    if runtime == "go":
        source = data.get("source")
        if not isinstance(source, str) or not source.strip():
            errors.append(f"{path}: Go runtime requires a non-empty 'source' path")
        else:
            source_path = plugin_dir / source
            if not source_path.is_dir():
                errors.append(
                    f"{path}: Go runtime 'source' directory does not exist: {source_path}"
                )

        go_mod = plugin_dir / "go.mod"
        if not go_mod.is_file():
            errors.append(f"{plugin_dir}: Go runtime requires a 'go.mod' file")

        binary = data.get("binary")
        if not isinstance(binary, str) or not binary.strip():
            errors.append(f"{path}: Go runtime requires a non-empty 'binary' path template")

    elif runtime == "python":
        entrypoint = data.get("entrypoint")
        if not isinstance(entrypoint, str) or not entrypoint.strip():
            errors.append(f"{path}: Python runtime requires a non-empty 'entrypoint' path")
        else:
            entrypoint_path = plugin_dir / entrypoint
            if not entrypoint_path.is_file():
                errors.append(
                    f"{path}: Python runtime 'entrypoint' file does not exist: {entrypoint_path}"
                )

        python_ver = data.get("python")
        if not isinstance(python_ver, str) or not python_ver.strip():
            errors.append(
                f"{path}: Python runtime requires a 'python' version specifier string"
            )

        deps = data.get("dependencies")
        if deps is not None and not isinstance(deps, list):
            errors.append(
                f"{path}: Python runtime 'dependencies' must be a list of strings if present"
            )

    commands = data.get("commands")
    if commands is not None:
        if not isinstance(commands, list):
            errors.append(f"{path}: 'commands' must be an array of command tables")
        else:
            for idx, cmd in enumerate(commands):
                if not isinstance(cmd, dict):
                    errors.append(f"{path}: commands[{idx}] must be a table")
                    continue
                for req in ("name", "summary", "usage"):
                    if not isinstance(cmd.get(req), str) or not cmd.get(req, "").strip():
                        errors.append(
                            f"{path}: commands[{idx}] missing or empty required string field '{req}'"
                        )
                for bool_field in ("writes_workspace", "network", "reload_workspace"):
                    if not isinstance(cmd.get(bool_field), bool):
                        errors.append(
                            f"{path}: commands[{idx}] '{bool_field}' must be a boolean"
                        )

    return data


def validate_config_parameters(plugin_dir: Path, errors: list[str]) -> list[dict] | None:
    path = plugin_dir / "config-parameters.json"
    if not path.exists():
        return None

    if not path.is_file():
        errors.append(f"{path}: expected a file")
        return None

    try:
        data = json.loads(path.read_text(encoding="utf-8"))
    except Exception as exc:
        errors.append(f"{path}: failed to parse JSON: {exc}")
        return None

    if not isinstance(data, list):
        errors.append(f"{path}: top-level element must be a JSON array")
        return None

    required_keys = {"key", "display_name", "description", "type", "default_value"}
    for idx, item in enumerate(data):
        if not isinstance(item, dict):
            errors.append(f"{path}: item [{idx}] must be an object")
            continue

        missing = required_keys - set(item.keys())
        if missing:
            errors.append(
                f"{path}: item [{idx}] missing required keys: {sorted(missing)}"
            )

        item_type = item.get("type")
        if item_type not in ALLOWED_TYPES:
            errors.append(
                f"{path}: item [{idx}] has invalid type {item_type!r}. Allowed: {sorted(ALLOWED_TYPES)}"
            )

        if item_type == "select":
            list_values = item.get("list_values")
            if not isinstance(list_values, list) or len(list_values) == 0:
                errors.append(
                    f"{path}: item [{idx}] of type 'select' must have a non-empty 'list_values' array"
                )

    return data


def validate_plugin(plugin_dir: Path) -> list[str]:
    errors: list[str] = []
    if not plugin_dir.is_dir():
        errors.append(f"Plugin path is not a directory: {plugin_dir}")
        return errors

    validate_plugin_toml(plugin_dir, errors)
    validate_cli_toml(plugin_dir, errors)
    validate_config_parameters(plugin_dir, errors)
    return errors


def main() -> int:
    repo_root = Path(__file__).resolve().parent.parent

    if len(sys.argv) > 1:
        target_dirs = [Path(arg).resolve() for arg in sys.argv[1:]]
    else:
        plugins_root = repo_root / "plugins"
        if not plugins_root.is_dir():
            print(f"ERROR: plugins directory not found at {plugins_root}", file=sys.stderr)
            return 1
        target_dirs = [
            d for d in plugins_root.iterdir() if d.is_dir() and not d.name.startswith(".")
        ]

    if not target_dirs:
        print("No plugin directories found to validate.")
        return 0

    all_errors: list[str] = []
    print(f"Validating {len(target_dirs)} plugin(s)...")
    for plugin_dir in sorted(target_dirs):
        rel = plugin_dir.relative_to(repo_root) if plugin_dir.is_relative_to(repo_root) else plugin_dir
        print(f"  -> Checking {rel}")
        errs = validate_plugin(plugin_dir)
        if errs:
            all_errors.extend(errs)

    if all_errors:
        print("\nValidation failed with errors:", file=sys.stderr)
        for err in all_errors:
            print(f"  - {err}", file=sys.stderr)
        return 1

    print("\nAll plugins validated successfully!")
    return 0


if __name__ == "__main__":
    sys.exit(main())
