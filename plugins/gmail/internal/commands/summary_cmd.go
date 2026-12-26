package commands

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/config"
	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/summary"
	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/tagging"
)

func runSummarizeDay(ctx context.Context, d Deps, args []string) (ResponseEnvelope, error) {
	fs := newFlagSet("summarize-day", d.Stderr)
	dateStr := fs.String("date", "today", "Day to summarize (today|yesterday|YYYY-MM-DD)")
	query := fs.String("query", "", "Additional Gmail query filter")
	label := fs.String("label", "", "Restrict to label name or ID")
	includeSent := fs.Bool("include-sent", false, "Include sent messages")
	maxResults := fs.Int("max", d.Config.MaxResults, "Maximum messages to fetch")
	formatFlag := fs.String("format", d.Config.DefaultFormat, "Output format (markdown|json)")
	writePath := fs.String("write", "", "Optional relative path inside workspace to write the digest")
	if err := fs.Parse(args); err != nil {
		return ResponseEnvelope{}, err
	}

	loc, err := config.ResolveLocation(d.Config.Timezone)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	w, err := summary.DayWindow(*dateStr, loc, d.now())
	if err != nil {
		return ResponseEnvelope{}, err
	}
	return executeSummary(ctx, d, w, "period", *query, *label, *includeSent, resolveMax(*maxResults, d.Config.MaxResults), *formatFlag, *writePath)
}

func runSummarizeTime(ctx context.Context, d Deps, args []string) (ResponseEnvelope, error) {
	fs := newFlagSet("summarize-time", d.Stderr)
	lastStr := fs.String("last", "", "Relative duration (e.g., 30m, 4h, 24h, 7d)")
	sinceStr := fs.String("since", "", "Start timestamp (RFC3339, YYYY-MM-DD HH:MM, or YYYY-MM-DD)")
	untilStr := fs.String("until", "", "End timestamp (defaults to now)")
	bucket := fs.String("bucket", "hour", "Bucket mode (hour|period|day)")
	query := fs.String("query", "", "Additional Gmail query filter")
	label := fs.String("label", "", "Restrict to label name or ID")
	includeSent := fs.Bool("include-sent", false, "Include sent messages")
	maxResults := fs.Int("max", d.Config.MaxResults, "Maximum messages to fetch")
	formatFlag := fs.String("format", d.Config.DefaultFormat, "Output format (markdown|json)")
	writePath := fs.String("write", "", "Optional relative path inside workspace to write the digest")
	if err := fs.Parse(args); err != nil {
		return ResponseEnvelope{}, err
	}

	loc, err := config.ResolveLocation(d.Config.Timezone)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	w, err := summary.TimeWindow(*lastStr, *sinceStr, *untilStr, loc, d.now())
	if err != nil {
		return ResponseEnvelope{}, err
	}
	return executeSummary(ctx, d, w, *bucket, *query, *label, *includeSent, resolveMax(*maxResults, d.Config.MaxResults), *formatFlag, *writePath)
}

func executeSummary(ctx context.Context, d Deps, w summary.Window, bucketMode, extraQuery, label string, includeSent bool, maxResults int, formatFlag, writePath string) (ResponseEnvelope, error) {
	format, err := resolveFormat(formatFlag, d.Config.DefaultFormat)
	if err != nil {
		return ResponseEnvelope{}, err
	}

	// Validate --write path before making network calls.
	var targetPath string
	if strings.TrimSpace(writePath) != "" {
		targetPath, err = SafeWorkspacePath(d.WorkspaceDir, writePath)
		if err != nil {
			return ResponseEnvelope{}, err
		}
	}

	client, err := d.client(ctx, d.Config.Account, d.Config.CredentialsPath, false)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	labels, err := client.ListLabels(ctx)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	q := summary.BuildGmailQuery(w, extraQuery, label, includeSent)
	list, err := client.ListMessages(ctx, q, "", maxResults)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	msgs, err := client.GetMessagesBatch(ctx, list.IDs)
	if err != nil {
		return ResponseEnvelope{}, err
	}

	tagger := tagging.NewEngine(d.Config.ParsedRules, d.Config.ExcludedLabels)
	digest := summary.BuildDigest(w, msgs, labels, tagger, bucketMode, list.Truncated)

	var rendered string
	if format == "json" {
		rendered, err = summary.RenderJSON(digest)
		if err != nil {
			return ResponseEnvelope{}, err
		}
	} else {
		rendered = summary.RenderMarkdown(digest)
	}

	if targetPath != "" {
		if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
			return ResponseEnvelope{}, fmt.Errorf("create output directory: %w", err)
		}
		if err := os.WriteFile(targetPath, []byte(rendered+"\n"), 0o644); err != nil {
			return ResponseEnvelope{}, fmt.Errorf("write digest file: %w", err)
		}
		rendered = fmt.Sprintf("Wrote digest to `%s`.\n\n%s", writePath, rendered)
	}

	return okEnvelope(rendered, digest), nil
}
