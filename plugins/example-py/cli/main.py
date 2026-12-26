#!/usr/bin/env python3
"""Minimal Blitz Python plugin entrypoint."""

from __future__ import annotations

import json
import os
import sys
from typing import Mapping, Sequence


def parse_config(raw: str | None) -> dict[str, str]:
    defaults = {
        "greeting_prefix": "Hello",
        "target_env": "development",
    }
    if not raw or not raw.strip():
        return defaults
    try:
        data = json.loads(raw)
        if isinstance(data, dict):
            return {
                "greeting_prefix": str(data.get("greeting_prefix") or defaults["greeting_prefix"]),
                "target_env": str(data.get("target_env") or defaults["target_env"]),
            }
    except Exception:
        pass
    return defaults


def run(argv: Sequence[str], env: Mapping[str, str], stdout=sys.stdout, stderr=sys.stderr) -> int:
    if len(argv) < 2:
        print(
            "error: missing required subcommand. Usage: example-py <command> [args...]",
            file=stderr,
        )
        return 1

    subcommand = argv[1]

    workspace_dir = env.get("BLITZ_WORKSPACE_DIR")
    if not workspace_dir or not workspace_dir.strip():
        print(
            "error: BLITZ_WORKSPACE_DIR environment variable is required but missing or empty",
            file=stderr,
        )
        return 1

    config = parse_config(env.get("BLITZ_PLUGIN_CONFIG"))

    if subcommand == "greet":
        target = " ".join(argv[2:]).strip() if len(argv) > 2 else "world"
        message = (
            f"{config['greeting_prefix']}, {target}! "
            f"(workspace: {workspace_dir}, env: {config['target_env']})"
        )
    elif subcommand == "version":
        message = "example-py v0.1.0"
    else:
        print(f"error: unrecognized command: {subcommand}", file=stderr)
        return 1

    envelope = {
        "protocol": "blitz-plugin-cli/v1",
        "status": "ok",
        "message": message,
        "reload": False,
    }

    json.dump(envelope, stdout, indent=2)
    stdout.write("\n")
    return 0


def main() -> None:
    code = run(sys.argv, os.environ, sys.stdout, sys.stderr)
    if code != 0:
        sys.exit(code)


if __name__ == "__main__":
    main()
