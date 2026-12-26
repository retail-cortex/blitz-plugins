#!/usr/bin/env python3
"""Scaffold a new self-contained Go or Python Blitz plugin under plugins/<name>/.

Usage:
    python3 .agents/scripts/new-plugin.py <name> <go|python> [--description "..."] [--author "..."]

Needs:
    Python 3.11+ (standard library only).

For Go plugins, also registers ./plugins/<name> in root go.work if not already present.
"""

from __future__ import annotations

import argparse
import json
import re
import sys
from pathlib import Path

NAME_PATTERN = re.compile(r"^[a-z0-9._-]+$")
RESERVED_NAMES = {"enable", "disable"}
DEFAULT_HOMEPAGE = "https://github.com/retail-cortex/blitz-plugins"
DEFAULT_AUTHOR = "Blitz Core Team"


def validate_name(name: str) -> None:
    if not (1 <= len(name) <= 64) or not NAME_PATTERN.match(name):
        raise ValueError(
            f"Invalid plugin name {name!r}: must be 1-64 chars matching ^[a-z0-9._-]+$"
        )
    if name in RESERVED_NAMES:
        raise ValueError(f"Invalid plugin name {name!r}: reserved name")


def write_common_files(plugin_dir: Path, name: str, description: str, author: str) -> None:
    plugin_toml = f"""name = "{name}"
version = "0.1.0"
description = "{description}"
author = "{author}"
homepage = "{DEFAULT_HOMEPAGE}"
"""
    (plugin_dir / "plugin.toml").write_text(plugin_toml, encoding="utf-8")

    config_params = [
        {
            "key": "greeting_prefix",
            "display_name": "Greeting Prefix",
            "description": "Salutation prefix prepended to greetings",
            "type": "string",
            "default_value": "Hello",
        }
    ]
    (plugin_dir / "config-parameters.json").write_text(
        json.dumps(config_params, indent=2) + "\n", encoding="utf-8"
    )


def register_go_work(repo_root: Path, name: str) -> None:
    go_work = repo_root / "go.work"
    entry = f"\t./plugins/{name}"
    if not go_work.is_file():
        go_work.write_text(f"go 1.22\n\nuse (\n{entry}\n)\n", encoding="utf-8")
        return

    text = go_work.read_text(encoding="utf-8")
    if f"./plugins/{name}" in text:
        return

    if "use (" in text:
        updated = re.sub(r"(use \(\n)", rf"\1{entry}\n", text, count=1)
        go_work.write_text(updated, encoding="utf-8")
    else:
        go_work.write_text(text.rstrip() + f"\n\nuse (\n{entry}\n)\n", encoding="utf-8")


def scaffold_go(repo_root: Path, plugin_dir: Path, name: str) -> None:
    cli_toml = f"""protocol = "blitz-plugin-cli/v1"
runtime = "go"
binary = "bin/{{os}}-{{arch}}/{name}"
source = "cmd/{name}"
timeout = "60s"

[[commands]]
name = "greet"
summary = "Print a greeting using plugin configuration and workspace context"
usage = "{name} greet [name]"
writes_workspace = false
network = false
reload_workspace = false
"""
    (plugin_dir / "cli.toml").write_text(cli_toml, encoding="utf-8")

    go_mod = f"""module github.com/retail-cortex/blitz-plugins/plugins/{name}

go 1.22
"""
    (plugin_dir / "go.mod").write_text(go_mod, encoding="utf-8")
    (plugin_dir / "go.sum").write_text("", encoding="utf-8")

    cmd_dir = plugin_dir / "cmd" / name
    cmd_dir.mkdir(parents=True, exist_ok=True)

    main_go = f"""package main

import (
\t"encoding/json"
\t"fmt"
\t"io"
\t"os"
\t"strings"
)

type ResponseEnvelope struct {{
\tProtocol string `json:"protocol"`
\tStatus   string `json:"status"`
\tMessage  string `json:"message"`
\tReload   bool   `json:"reload"`
}}

type PluginConfig struct {{
\tGreetingPrefix string `json:"greeting_prefix"`
}}

func parseConfig(raw string) PluginConfig {{
\tcfg := PluginConfig{{GreetingPrefix: "Hello"}}
\tif trimmed := strings.TrimSpace(raw); trimmed != "" {{
\t\t_ = json.Unmarshal([]byte(trimmed), &cfg)
\t}}
\tif cfg.GreetingPrefix == "" {{
\t\tcfg.GreetingPrefix = "Hello"
\t}}
\treturn cfg
}}

func Run(args []string, getenv func(string) string, stdout, stderr io.Writer) int {{
\tif len(args) < 2 {{
\t\tfmt.Fprintln(stderr, "error: missing required subcommand. Usage: {name} <command> [args...]")
\t\treturn 1
\t}}
\tworkspaceDir := strings.TrimSpace(getenv("BLITZ_WORKSPACE_DIR"))
\tif workspaceDir == "" {{
\t\tfmt.Fprintln(stderr, "error: BLITZ_WORKSPACE_DIR environment variable is required")
\t\treturn 1
\t}}
\tcfg := parseConfig(getenv("BLITZ_PLUGIN_CONFIG"))
\tvar message string
\tswitch args[1] {{
\tcase "greet":
\t\ttarget := "world"
\t\tif len(args) > 2 && strings.TrimSpace(args[2]) != "" {{
\t\t\ttarget = strings.Join(args[2:], " ")
\t\t}}
\t\tmessage = fmt.Sprintf("%s, %s! (workspace: %s)", cfg.GreetingPrefix, target, workspaceDir)
\tdefault:
\t\tfmt.Fprintf(stderr, "error: unrecognized command: %s\\n", args[1])
\t\treturn 1
\t}}
\tenc := json.NewEncoder(stdout)
\tenc.SetIndent("", "  ")
\tif err := enc.Encode(ResponseEnvelope{{
\t\tProtocol: "blitz-plugin-cli/v1",
\t\tStatus:   "ok",
\t\tMessage:  message,
\t\tReload:   false,
\t}}); err != nil {{
\t\tfmt.Fprintf(stderr, "error: %v\\n", err)
\t\treturn 1
\t}}
\treturn 0
}}

func main() {{
\tif code := Run(os.Args, os.Getenv, os.Stdout, os.Stderr); code != 0 {{
\t\tos.Exit(code)
\t}}
}}
"""
    (cmd_dir / "main.go").write_text(main_go, encoding="utf-8")

    main_test = f"""package main

import (
\t"bytes"
\t"encoding/json"
\t"testing"
)

func TestRunGreet(t *testing.T) {{
\tvar stdout, stderr bytes.Buffer
\tgetenv := func(k string) string {{
\t\tif k == "BLITZ_WORKSPACE_DIR" {{
\t\t\treturn "/workspace"
\t\t}}
\t\treturn ""
\t}}
\tif code := Run([]string{{"{name}", "greet", "Blitz"}}, getenv, &stdout, &stderr); code != 0 {{
\t\tt.Fatalf("expected 0, got %d (stderr: %s)", code, stderr.String())
\t}}
\tvar env ResponseEnvelope
\tif err := json.Unmarshal(stdout.Bytes(), &env); err != nil {{
\t\tt.Fatalf("invalid json: %v", err)
\t}}
\tif env.Protocol != "blitz-plugin-cli/v1" || env.Status != "ok" {{
\t\tt.Fatalf("unexpected envelope: %+v", env)
\t}}
}}

func TestRunMissingWorkspace(t *testing.T) {{
\tvar stdout, stderr bytes.Buffer
\tif code := Run([]string{{"{name}", "greet"}}, func(string) string {{ return "" }}, &stdout, &stderr); code != 1 {{
\t\tt.Fatalf("expected 1, got %d", code)
\t}}
}}
"""
    (cmd_dir / "main_test.go").write_text(main_test, encoding="utf-8")
    register_go_work(repo_root, name)


def scaffold_python(plugin_dir: Path, name: str) -> None:
    cli_toml = f"""protocol = "blitz-plugin-cli/v1"
runtime = "python"
entrypoint = "cli/main.py"
python = ">=3.11"
dependencies = []
timeout = "60s"

[[commands]]
name = "greet"
summary = "Print a greeting using plugin configuration and workspace context"
usage = "{name} greet [name]"
writes_workspace = false
network = false
reload_workspace = false
"""
    (plugin_dir / "cli.toml").write_text(cli_toml, encoding="utf-8")

    cli_dir = plugin_dir / "cli"
    tests_dir = plugin_dir / "tests"
    cli_dir.mkdir(parents=True, exist_ok=True)
    tests_dir.mkdir(parents=True, exist_ok=True)

    main_py = f"""#!/usr/bin/env python3
\"\"\"Blitz Python plugin entrypoint for {name}.\"\"\"

from __future__ import annotations

import json
import os
import sys
from typing import Mapping, Sequence


def parse_config(raw: str | None) -> dict[str, str]:
    defaults = {{"greeting_prefix": "Hello"}}
    if not raw or not raw.strip():
        return defaults
    try:
        data = json.loads(raw)
        if isinstance(data, dict):
            return {{"greeting_prefix": str(data.get("greeting_prefix") or defaults["greeting_prefix"])}}
    except Exception:
        pass
    return defaults


def run(argv: Sequence[str], env: Mapping[str, str], stdout=sys.stdout, stderr=sys.stderr) -> int:
    if len(argv) < 2:
        print("error: missing required subcommand. Usage: {name} <command> [args...]", file=stderr)
        return 1
    workspace_dir = (env.get("BLITZ_WORKSPACE_DIR") or "").strip()
    if not workspace_dir:
        print("error: BLITZ_WORKSPACE_DIR environment variable is required", file=stderr)
        return 1
    cfg = parse_config(env.get("BLITZ_PLUGIN_CONFIG"))
    subcommand = argv[1]
    if subcommand == "greet":
        target = " ".join(argv[2:]).strip() if len(argv) > 2 else "world"
        message = f"{{cfg['greeting_prefix']}}, {{target}}! (workspace: {{workspace_dir}})"
    else:
        print(f"error: unrecognized command: {{subcommand}}", file=stderr)
        return 1

    json.dump(
        {{
            "protocol": "blitz-plugin-cli/v1",
            "status": "ok",
            "message": message,
            "reload": False,
        }},
        stdout,
        indent=2,
    )
    stdout.write("\\n")
    return 0


def main() -> None:
    if (code := run(sys.argv, os.environ, sys.stdout, sys.stderr)) != 0:
        sys.exit(code)


if __name__ == "__main__":
    main()
"""
    (cli_dir / "main.py").write_text(main_py, encoding="utf-8")

    test_py = f"""from __future__ import annotations

import io
import json
import sys
from pathlib import Path

CLI_DIR = Path(__file__).resolve().parent.parent / "cli"
if str(CLI_DIR) not in sys.path:
    sys.path.insert(0, str(CLI_DIR))

import main  # noqa: E402


def test_greet() -> None:
    out, err = io.StringIO(), io.StringIO()
    code = main.run(["{name}", "greet", "Blitz"], {{"BLITZ_WORKSPACE_DIR": "/workspace"}}, out, err)
    assert code == 0
    payload = json.loads(out.getvalue())
    assert payload["protocol"] == "blitz-plugin-cli/v1"
    assert payload["status"] == "ok"


def test_missing_workspace() -> None:
    out, err = io.StringIO(), io.StringIO()
    code = main.run(["{name}", "greet"], {{}}, out, err)
    assert code == 1
"""
    (tests_dir / "test_main.py").write_text(test_py, encoding="utf-8")


def main() -> int:
    parser = argparse.ArgumentParser(description="Scaffold a new Blitz plugin.")
    parser.add_argument("name", help="Plugin name (lowercase, 1-64 chars)")
    parser.add_argument("runtime", choices=["go", "python"], help="Plugin runtime")
    parser.add_argument("--description", default="", help="Short plugin description")
    parser.add_argument("--author", default=DEFAULT_AUTHOR, help="Plugin author")
    args = parser.parse_args()

    try:
        validate_name(args.name)
    except ValueError as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        return 1

    repo_root = Path(__file__).resolve().parents[2]
    plugin_dir = repo_root / "plugins" / args.name
    if plugin_dir.exists():
        print(f"ERROR: {plugin_dir} already exists", file=sys.stderr)
        return 1

    description = args.description or f"{args.runtime.capitalize()} Blitz plugin: {args.name}"
    plugin_dir.mkdir(parents=True)
    write_common_files(plugin_dir, args.name, description, args.author)

    if args.runtime == "go":
        scaffold_go(repo_root, plugin_dir, args.name)
    else:
        scaffold_python(plugin_dir, args.name)

    print(f"Created {args.runtime} plugin at {plugin_dir.relative_to(repo_root)}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
