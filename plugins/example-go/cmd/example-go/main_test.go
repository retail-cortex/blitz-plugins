package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestRun_MissingSubcommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	getenv := func(key string) string {
		if key == "BLITZ_WORKSPACE_DIR" {
			return "/path/to/workspace"
		}
		return ""
	}

	code := Run([]string{"example-go"}, getenv, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("expected exit code 1, got %d", code)
	}
	if !strings.Contains(stderr.String(), "missing required subcommand") {
		t.Errorf("expected missing subcommand error, got: %s", stderr.String())
	}
}

func TestRun_MissingWorkspaceDir(t *testing.T) {
	var stdout, stderr bytes.Buffer
	getenv := func(key string) string {
		return ""
	}

	code := Run([]string{"example-go", "greet"}, getenv, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("expected exit code 1, got %d", code)
	}
	if !strings.Contains(stderr.String(), "BLITZ_WORKSPACE_DIR environment variable is required") {
		t.Errorf("expected missing BLITZ_WORKSPACE_DIR error, got: %s", stderr.String())
	}
}

func TestRun_GreetSuccess_DefaultConfig(t *testing.T) {
	var stdout, stderr bytes.Buffer
	getenv := func(key string) string {
		if key == "BLITZ_WORKSPACE_DIR" {
			return "/test/workspace"
		}
		return ""
	}

	code := Run([]string{"example-go", "greet", "Alice"}, getenv, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d (stderr: %s)", code, stderr.String())
	}

	var envelope ResponseEnvelope
	if err := json.Unmarshal(stdout.Bytes(), &envelope); err != nil {
		t.Fatalf("failed to unmarshal JSON envelope: %v (raw: %s)", err, stdout.String())
	}

	if envelope.Protocol != "blitz-plugin-cli/v1" {
		t.Errorf("expected protocol 'blitz-plugin-cli/v1', got %q", envelope.Protocol)
	}
	if envelope.Status != "ok" {
		t.Errorf("expected status 'ok', got %q", envelope.Status)
	}
	if envelope.Reload != false {
		t.Errorf("expected reload false, got %v", envelope.Reload)
	}
	expectedMsg := "Hello, Alice! (workspace: /test/workspace, env: development)"
	if envelope.Message != expectedMsg {
		t.Errorf("expected message %q, got %q", expectedMsg, envelope.Message)
	}
}

func TestRun_GreetSuccess_CustomConfig(t *testing.T) {
	var stdout, stderr bytes.Buffer
	getenv := func(key string) string {
		switch key {
		case "BLITZ_WORKSPACE_DIR":
			return "/app/production"
		case "BLITZ_PLUGIN_CONFIG":
			return `{"greeting_prefix": "Greetings", "target_env": "production"}`
		default:
			return ""
		}
	}

	code := Run([]string{"example-go", "greet"}, getenv, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d", code)
	}

	var envelope ResponseEnvelope
	if err := json.Unmarshal(stdout.Bytes(), &envelope); err != nil {
		t.Fatalf("failed to unmarshal JSON envelope: %v", err)
	}

	expectedMsg := "Greetings, world! (workspace: /app/production, env: production)"
	if envelope.Message != expectedMsg {
		t.Errorf("expected message %q, got %q", expectedMsg, envelope.Message)
	}
}

func TestRun_UnrecognizedCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	getenv := func(key string) string {
		if key == "BLITZ_WORKSPACE_DIR" {
			return "/workspace"
		}
		return ""
	}

	code := Run([]string{"example-go", "unknown"}, getenv, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("expected exit code 1, got %d", code)
	}
	if !strings.Contains(stderr.String(), "unrecognized command: unknown") {
		t.Errorf("expected unrecognized command error, got: %s", stderr.String())
	}
}
