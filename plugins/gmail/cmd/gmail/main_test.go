package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/commands"
	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/gmailapi"
)

type stubClient struct {
	gmailapi.Client
}

func (stubClient) GetProfile(context.Context) (gmailapi.Profile, error) {
	return gmailapi.Profile{EmailAddress: "me@example.com", MessagesTotal: 10, ThreadsTotal: 5}, nil
}

func TestRunContract(t *testing.T) {
	t.Parallel()

	t.Run("missing subcommand exits non-zero", func(t *testing.T) {
		t.Parallel()
		var out, errBuf bytes.Buffer
		code := Run([]string{"gmail"}, func(string) string { return "" }, &out, &errBuf)
		if code == 0 || !strings.Contains(errBuf.String(), "missing required subcommand") {
			t.Fatalf("code=%d stderr=%q", code, errBuf.String())
		}
	})

	t.Run("missing BLITZ_WORKSPACE_DIR exits non-zero", func(t *testing.T) {
		t.Parallel()
		var out, errBuf bytes.Buffer
		code := Run([]string{"gmail", "status"}, func(string) string { return "" }, &out, &errBuf)
		if code == 0 || !strings.Contains(errBuf.String(), "BLITZ_WORKSPACE_DIR") {
			t.Fatalf("code=%d stderr=%q", code, errBuf.String())
		}
	})

	t.Run("unknown command exits non-zero", func(t *testing.T) {
		t.Parallel()
		var out, errBuf bytes.Buffer
		env := func(k string) string {
			if k == "BLITZ_WORKSPACE_DIR" {
				return t.TempDir()
			}
			return ""
		}
		code := Run([]string{"gmail", "does-not-exist"}, env, &out, &errBuf)
		if code == 0 || !strings.Contains(errBuf.String(), "unrecognized command") {
			t.Fatalf("code=%d stderr=%q", code, errBuf.String())
		}
	})

	t.Run("status emits valid CONT-05 envelope", func(t *testing.T) {
		t.Parallel()
		var out, errBuf bytes.Buffer
		ws := t.TempDir()
		env := func(k string) string {
			switch k {
			case "BLITZ_WORKSPACE_DIR":
				return ws
			case "BLITZ_PLUGIN_CONFIG":
				return `{"account":"default"}`
			default:
				return ""
			}
		}
		deps := commands.Deps{
			ClientFactory: func(context.Context, string, string, bool) (gmailapi.Client, error) {
				return stubClient{}, nil
			},
		}
		code := RunWithDeps(context.Background(), []string{"gmail", "status"}, env, &out, &errBuf, deps)
		if code != 0 {
			t.Fatalf("code=%d stderr=%q", code, errBuf.String())
		}
		var parsed commands.ResponseEnvelope
		if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
			t.Fatalf("invalid json stdout: %v\n%s", err, out.String())
		}
		if parsed.Protocol != commands.ProtocolVersion || parsed.Status != "ok" || parsed.Reload {
			t.Fatalf("unexpected envelope: %+v", parsed)
		}
		if !strings.Contains(parsed.Message, "me@example.com") {
			t.Fatalf("unexpected message: %q", parsed.Message)
		}
	})
}
