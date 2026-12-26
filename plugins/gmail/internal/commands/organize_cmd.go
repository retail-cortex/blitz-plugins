package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/gmailapi"
	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/tagging"
)

func runSuggestTags(ctx context.Context, d Deps, args []string) (ResponseEnvelope, error) {
	fs := newFlagSet("suggest-tags", d.Stderr)
	query := fs.String("query", "in:inbox", "Gmail query for messages to analyze")
	msgID := fs.String("id", "", "Analyze a single message ID instead of querying")
	maxResults := fs.Int("max", d.Config.MaxResults, "Maximum messages to analyze")
	apply := fs.Bool("apply", false, "Apply suggested labels to messages")
	createLabels := fs.Bool("create-labels", false, "Create missing Gmail labels when used with --apply")
	formatFlag := fs.String("format", d.Config.DefaultFormat, "Output format (markdown|json)")
	if err := fs.Parse(args); err != nil {
		return ResponseEnvelope{}, err
	}
	format, err := resolveFormat(*formatFlag, d.Config.DefaultFormat)
	if err != nil {
		return ResponseEnvelope{}, err
	}

	client, err := d.client(ctx, d.Config.Account, d.Config.CredentialsPath, false)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	labels, err := client.ListLabels(ctx)
	if err != nil {
		return ResponseEnvelope{}, err
	}

	var msgs []gmailapi.Message
	if strings.TrimSpace(*msgID) != "" {
		m, err := client.GetMessage(ctx, *msgID)
		if err != nil {
			return ResponseEnvelope{}, err
		}
		msgs = []gmailapi.Message{m}
	} else {
		list, err := client.ListMessages(ctx, *query, "", resolveMax(*maxResults, d.Config.MaxResults))
		if err != nil {
			return ResponseEnvelope{}, err
		}
		msgs, err = client.GetMessagesBatch(ctx, list.IDs)
		if err != nil {
			return ResponseEnvelope{}, err
		}
	}

	eng := tagging.NewEngine(d.Config.ParsedRules, d.Config.ExcludedLabels)
	results := make([]tagging.MessageSuggestions, 0, len(msgs))
	appliedCount := 0

	labelByLower := make(map[string]gmailapi.Label, len(labels))
	for _, l := range labels {
		labelByLower[strings.ToLower(l.Name)] = l
	}

	for _, m := range msgs {
		ms := eng.Suggest(m, labels)
		results = append(results, ms)
		if !*apply || len(ms.Suggestions) == 0 {
			continue
		}
		var addIDs []string
		for _, sg := range ms.Suggestions {
			if sg.ExistingLabelID != "" {
				addIDs = append(addIDs, sg.ExistingLabelID)
				continue
			}
			if !*createLabels {
				continue
			}
			key := strings.ToLower(sg.Label)
			lbl, exists := labelByLower[key]
			if !exists {
				created, err := client.CreateLabel(ctx, sg.Label)
				if err != nil {
					return ResponseEnvelope{}, err
				}
				lbl = created
				labelByLower[key] = lbl
				labels = append(labels, lbl)
			}
			addIDs = append(addIDs, lbl.ID)
		}
		if len(addIDs) > 0 {
			if _, err := client.ModifyMessageLabels(ctx, m.ID, addIDs, nil); err != nil {
				return ResponseEnvelope{}, err
			}
			appliedCount++
		}
	}

	payload := map[string]any{"suggestions": results, "applied": *apply, "appliedMessages": appliedCount}
	if format == "json" {
		b, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return ResponseEnvelope{}, err
		}
		return okEnvelope(string(b), payload), nil
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "# Tag Suggestions (%d messages)\n", len(results))
	if *apply {
		fmt.Fprintf(&sb, "- Applied labels to %d messages.\n", appliedCount)
	} else {
		sb.WriteString("- Dry-run mode (pass `--apply` to apply).\n")
	}
	for _, r := range results {
		if len(r.Suggestions) == 0 {
			continue
		}
		fmt.Fprintf(&sb, "\n- **%s** (`%s`, %s)\n", r.Subject, r.MessageID, r.From)
		for _, sg := range r.Suggestions {
			state := "existing"
			if sg.IsNew {
				state = "new"
			}
			fmt.Fprintf(&sb, "  - `%s` (%s, %.0f%%): %s\n", sg.Label, state, sg.Confidence*100, strings.Join(sg.Reasons, "; "))
		}
	}
	return okEnvelope(sb.String(), payload), nil
}

func runApplyLabel(ctx context.Context, d Deps, args []string) (ResponseEnvelope, error) {
	fs := newFlagSet("apply-label", d.Stderr)
	id := fs.String("id", "", "Message ID")
	labelName := fs.String("label", "", "Label name or ID")
	create := fs.Bool("create", false, "Create label if it does not exist")
	if err := fs.Parse(args); err != nil {
		return ResponseEnvelope{}, err
	}
	if strings.TrimSpace(*id) == "" || strings.TrimSpace(*labelName) == "" {
		return ResponseEnvelope{}, fmt.Errorf("missing required flags: --id and --label are required")
	}

	client, err := d.client(ctx, d.Config.Account, d.Config.CredentialsPath, false)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	labels, err := client.ListLabels(ctx)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	lbl, ok := findLabelID(labels, *labelName)
	if !ok {
		if !*create {
			return ResponseEnvelope{}, fmt.Errorf("label %q not found (pass --create to create it)", *labelName)
		}
		created, err := client.CreateLabel(ctx, *labelName)
		if err != nil {
			return ResponseEnvelope{}, err
		}
		lbl = created
	}
	msg, err := client.ModifyMessageLabels(ctx, *id, []string{lbl.ID}, nil)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	return okEnvelope(fmt.Sprintf("Applied label %q (`%s`) to message `%s`.", lbl.Name, lbl.ID, msg.ID), msg), nil
}
