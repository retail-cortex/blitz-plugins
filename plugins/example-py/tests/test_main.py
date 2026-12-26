from __future__ import annotations

import io
import json
import os
import subprocess
import sys
from pathlib import Path

# Add cli directory to sys.path so we can test both direct function calls and CLI execution
CLI_DIR = Path(__file__).resolve().parent.parent / "cli"
if str(CLI_DIR) not in sys.path:
    sys.path.insert(0, str(CLI_DIR))

import main  # noqa: E402


def test_missing_subcommand() -> None:
    stdout = io.StringIO()
    stderr = io.StringIO()
    code = main.run(["example-py"], {"BLITZ_WORKSPACE_DIR": "/workspace"}, stdout, stderr)
    assert code == 1
    assert "missing required subcommand" in stderr.getvalue()


def test_missing_workspace_dir() -> None:
    stdout = io.StringIO()
    stderr = io.StringIO()
    code = main.run(["example-py", "greet"], {}, stdout, stderr)
    assert code == 1
    assert "BLITZ_WORKSPACE_DIR environment variable is required" in stderr.getvalue()


def test_greet_default_config() -> None:
    stdout = io.StringIO()
    stderr = io.StringIO()
    code = main.run(
        ["example-py", "greet", "Bob"],
        {"BLITZ_WORKSPACE_DIR": "/my/workspace"},
        stdout,
        stderr,
    )
    assert code == 0
    raw = stdout.getvalue()
    payload = json.loads(raw)
    assert payload["protocol"] == "blitz-plugin-cli/v1"
    assert payload["status"] == "ok"
    assert payload["reload"] is False
    assert payload["message"] == "Hello, Bob! (workspace: /my/workspace, env: development)"


def test_greet_custom_config() -> None:
    stdout = io.StringIO()
    stderr = io.StringIO()
    code = main.run(
        ["example-py", "greet"],
        {
            "BLITZ_WORKSPACE_DIR": "/prod/workspace",
            "BLITZ_PLUGIN_CONFIG": json.dumps(
                {"greeting_prefix": "Welcome", "target_env": "staging"}
            ),
        },
        stdout,
        stderr,
    )
    assert code == 0
    payload = json.loads(stdout.getvalue())
    assert payload["message"] == "Welcome, world! (workspace: /prod/workspace, env: staging)"


def test_unrecognized_command() -> None:
    stdout = io.StringIO()
    stderr = io.StringIO()
    code = main.run(["example-py", "unknown"], {"BLITZ_WORKSPACE_DIR": "/workspace"}, stdout, stderr)
    assert code == 1
    assert "unrecognized command: unknown" in stderr.getvalue()


def test_cli_subprocess_invocation() -> None:
    script_path = CLI_DIR / "main.py"
    env = {
        **os.environ,
        "BLITZ_WORKSPACE_DIR": "/subprocess/workspace",
        "BLITZ_PLUGIN_CONFIG": json.dumps({"greeting_prefix": "Hi"}),
    }
    result = subprocess.run(
        [sys.executable, str(script_path), "greet", "Subprocess"],
        capture_output=True,
        text=True,
        env=env,
    )
    assert result.returncode == 0
    payload = json.loads(result.stdout)
    assert payload["status"] == "ok"
    assert payload["message"] == "Hi, Subprocess! (workspace: /subprocess/workspace, env: development)"
