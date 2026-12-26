package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/commands"
	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/config"
)

// Run executes the gmail Blitz plugin CLI entrypoint (CONT-05).
func Run(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	return RunWithDeps(context.Background(), args, getenv, stdout, stderr, commands.Deps{})
}

// RunWithDeps executes the CLI with optional pre-populated dependencies for testing.
func RunWithDeps(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer, deps commands.Deps) int {
	if len(args) < 2 {
		fmt.Fprintln(stderr, "error: missing required subcommand. Usage: gmail <command> [args...]")
		return 1
	}
	workspaceDir := strings.TrimSpace(getenv("BLITZ_WORKSPACE_DIR"))
	if workspaceDir == "" {
		fmt.Fprintln(stderr, "error: BLITZ_WORKSPACE_DIR environment variable is required")
		return 1
	}

	deps.WorkspaceDir = workspaceDir
	deps.Config = config.Parse(getenv("BLITZ_PLUGIN_CONFIG"), getenv)
	deps.Getenv = getenv
	deps.Stderr = stderr

	env, err := commands.Dispatch(ctx, deps, args[1], args[2:])
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(env); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

func main() {
	if code := Run(os.Args, os.Getenv, os.Stdout, os.Stderr); code != 0 {
		os.Exit(code)
	}
}
