package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

// ResponseEnvelope represents the standard Blitz CLI plugin response contract.
type ResponseEnvelope struct {
	Protocol string `json:"protocol"`
	Status   string `json:"status"`
	Message  string `json:"message"`
	Reload   bool   `json:"reload"`
}

// PluginConfig represents the configuration settings passed via BLITZ_PLUGIN_CONFIG.
type PluginConfig struct {
	GreetingPrefix string `json:"greeting_prefix"`
	TargetEnv      string `json:"target_env"`
}

func parseConfig(raw string) PluginConfig {
	cfg := PluginConfig{
		GreetingPrefix: "Hello",
		TargetEnv:      "development",
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return cfg
	}
	_ = json.Unmarshal([]byte(trimmed), &cfg)
	if cfg.GreetingPrefix == "" {
		cfg.GreetingPrefix = "Hello"
	}
	if cfg.TargetEnv == "" {
		cfg.TargetEnv = "development"
	}
	return cfg
}

// Run executes the CLI logic with explicit environment, args, and output writers.
func Run(args []string, getenv func(string) string, stdout io.Writer, stderr io.Writer) int {
	if len(args) < 2 {
		fmt.Fprintln(stderr, "error: missing required subcommand. Usage: example-go <command> [args...]")
		return 1
	}

	subcommand := args[1]

	workspaceDir := getenv("BLITZ_WORKSPACE_DIR")
	if strings.TrimSpace(workspaceDir) == "" {
		fmt.Fprintln(stderr, "error: BLITZ_WORKSPACE_DIR environment variable is required but missing or empty")
		return 1
	}

	config := parseConfig(getenv("BLITZ_PLUGIN_CONFIG"))

	var message string
	switch subcommand {
	case "greet":
		target := "world"
		if len(args) > 2 && strings.TrimSpace(args[2]) != "" {
			target = strings.Join(args[2:], " ")
		}
		message = fmt.Sprintf("%s, %s! (workspace: %s, env: %s)", config.GreetingPrefix, target, workspaceDir, config.TargetEnv)

	case "version":
		message = "example-go v0.1.0"

	default:
		fmt.Fprintf(stderr, "error: unrecognized command: %s\n", subcommand)
		return 1
	}

	envelope := ResponseEnvelope{
		Protocol: "blitz-plugin-cli/v1",
		Status:   "ok",
		Message:  message,
		Reload:   false,
	}

	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(envelope); err != nil {
		fmt.Fprintf(stderr, "error: failed to encode response envelope: %v\n", err)
		return 1
	}

	return 0
}

func main() {
	code := Run(os.Args, os.Getenv, os.Stdout, os.Stderr)
	if code != 0 {
		os.Exit(code)
	}
}
