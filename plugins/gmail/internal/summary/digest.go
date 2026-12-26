package summary

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/gmailapi"
	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/tagging"
)

// SenderCount tracks message volume per sender.
type SenderCount struct {
	Sender string `json:"sender"`
	Count  int    `json:"count"`
}

// LabelCount tracks message volume per label.
type LabelCount struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

// ActionItem highlights a message that likely needs follow-up.
type ActionItem struct {
	MessageID string `json:"messageId"`
	ThreadID  string `json:"threadId"`
	From      string `json:"from"`
	Subject   string `json:"subject"`
	Reason    string `json:"reason"`
	Unread    bool   `json:"unread"`
}

// ThreadSummary is a compact representation of a conversation thread.
type ThreadSummary struct {
	ThreadID      string   `json:"threadId"`
	Subject       string   `json:"subject"`
	LatestFrom    string   `json:"latestFrom"`
	LatestAt      string   `json:"latestAt"`
	MessageCount  int      `json:"messageCount"`
	Unread        bool     `json:"unread"`
	Snippet       string   `json:"snippet"`
	SuggestedTags []string `json:"suggestedTags,omitempty"`
}

// Bucket groups message counts by time period (e.g., Morning, 14:00, 2026-01-02).
type Bucket struct {
	Name         string `json:"name"`
	MessageCount int    `json:"messageCount"`
	UnreadCount  int    `json:"unreadCount"`
}

// Digest holds the structured summary for a day or arbitrary time window.
type Digest struct {
	Window        Window          `json:"window"`
	TotalMessages int             `json:"totalMessages"`
	TotalThreads  int             `json:"totalThreads"`
	UnreadCount   int             `json:"unreadCount"`
	Truncated     bool            `json:"truncated"`
	Buckets       []Bucket        `json:"buckets,omitempty"`
	ActionItems   []ActionItem    `json:"actionItems,omitempty"`
	TopSenders    []SenderCount   `json:"topSenders,omitempty"`
	LabelCounts   []LabelCount    `json:"labelCounts,omitempty"`
	Threads       []ThreadSummary `json:"threads,omitempty"`
}

// BuildDigest aggregates messages in w into a structured Digest.
func BuildDigest(w Window, msgs []gmailapi.Message, labels []gmailapi.Label, tagger *tagging.Engine, bucketMode string, truncated bool) Digest {
	loc := w.Start.Location()
	if loc == nil {
		loc = time.Local
	}
	labelNames := make(map[string]string, len(labels))
	for _, l := range labels {
		labelNames[l.ID] = l.Name
	}

	d := Digest{
		Window:    w,
		Truncated: truncated,
	}

	bucketMap := make(map[string]*Bucket)
	senderMap := make(map[string]int)
	labelMap := make(map[string]int)
	threadMap := make(map[string][]gmailapi.Message)

	for _, msg := range msgs {
		if !w.Contains(msg.InternalDate) {
			continue
		}
		d.TotalMessages++
		unread := msg.HasLabel("UNREAD")
		if unread {
			d.UnreadCount++
		}

		bName := bucketKey(msg.InternalDate.In(loc), bucketMode)
		b, ok := bucketMap[bName]
		if !ok {
			b = &Bucket{Name: bName}
			bucketMap[bName] = b
		}
		b.MessageCount++
		if unread {
			b.UnreadCount++
		}

		if msg.From != "" {
			senderMap[msg.From]++
		}
		for _, id := range msg.LabelIDs {
			name := labelNames[id]
			if name == "" {
				name = id
			}
			labelMap[name]++
		}

		tid := msg.ThreadID
		if tid == "" {
			tid = msg.ID
		}
		threadMap[tid] = append(threadMap[tid], msg)

		if reason, ok := detectAction(msg, labels, tagger); ok {
			d.ActionItems = append(d.ActionItems, ActionItem{
				MessageID: msg.ID,
				ThreadID:  tid,
				From:      msg.From,
				Subject:   msg.Subject,
				Reason:    reason,
				Unread:    unread,
			})
		}
	}

	d.TotalThreads = len(threadMap)
	d.Buckets = sortedBuckets(bucketMap, bucketMode)
	d.TopSenders = topSenders(senderMap, 10)
	d.LabelCounts = sortedLabels(labelMap, 10)

	threads := make([]ThreadSummary, 0, len(threadMap))
	for tid, tmsgs := range threadMap {
		sort.Slice(tmsgs, func(i, j int) bool {
			return tmsgs[i].InternalDate.Before(tmsgs[j].InternalDate)
		})
		latest := tmsgs[len(tmsgs)-1]
		anyUnread := false
		for _, m := range tmsgs {
			if m.HasLabel("UNREAD") {
				anyUnread = true
				break
			}
		}
		var tags []string
		if tagger != nil {
			s := tagger.Suggest(latest, labels)
			for _, sg := range s.Suggestions {
				tags = append(tags, sg.Label)
			}
		}
		threads = append(threads, ThreadSummary{
			ThreadID:      tid,
			Subject:       latest.Subject,
			LatestFrom:    latest.From,
			LatestAt:      latest.InternalDate.In(loc).Format("2006-01-02 15:04"),
			MessageCount:  len(tmsgs),
			Unread:        anyUnread,
			Snippet:       latest.Snippet,
			SuggestedTags: tags,
		})
	}
	sort.Slice(threads, func(i, j int) bool {
		return threads[i].LatestAt > threads[j].LatestAt
	})
	d.Threads = threads
	return d
}

// RenderMarkdown renders d as a concise Markdown digest.
func RenderMarkdown(d Digest) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "# Gmail Digest: %s\n\n", d.Window.Label)
	fmt.Fprintf(&sb, "- **Window:** `%s` to `%s` (%s)\n", d.Window.Start.Format(time.RFC3339), d.Window.End.Format(time.RFC3339), d.Window.Timezone)
	fmt.Fprintf(&sb, "- **Messages:** %d | **Threads:** %d | **Unread:** %d\n", d.TotalMessages, d.TotalThreads, d.UnreadCount)
	if d.Truncated {
		sb.WriteString("- **Note:** Results truncated at max limit; pass `--max` for more.\n")
	}
	if d.TotalMessages == 0 {
		sb.WriteString("\nNo messages found in this window.\n")
		return sb.String()
	}

	if len(d.ActionItems) > 0 {
		sb.WriteString("\n## Action Items\n")
		for _, a := range d.ActionItems {
			unreadMark := ""
			if a.Unread {
				unreadMark = " [UNREAD]"
			}
			fmt.Fprintf(&sb, "- **%s** from %s — %s%s (`%s`)\n", a.Subject, a.From, a.Reason, unreadMark, a.MessageID)
		}
	}

	if len(d.Buckets) > 0 {
		sb.WriteString("\n## Activity Breakdown\n")
		for _, b := range d.Buckets {
			fmt.Fprintf(&sb, "- %s: %d messages (%d unread)\n", b.Name, b.MessageCount, b.UnreadCount)
		}
	}

	if len(d.TopSenders) > 0 {
		sb.WriteString("\n## Top Senders\n")
		for _, s := range d.TopSenders {
			fmt.Fprintf(&sb, "- %s (%d)\n", s.Sender, s.Count)
		}
	}

	if len(d.Threads) > 0 {
		sb.WriteString("\n## Threads\n")
		for _, t := range d.Threads {
			unread := ""
			if t.Unread {
				unread = " [UNREAD]"
			}
			tags := ""
			if len(t.SuggestedTags) > 0 {
				tags = " | tags: " + strings.Join(t.SuggestedTags, ", ")
			}
			fmt.Fprintf(&sb, "- **%s** (%d)%s — %s (%s)%s\n", t.Subject, t.MessageCount, unread, t.LatestFrom, t.LatestAt, tags)
			if t.Snippet != "" {
				fmt.Fprintf(&sb, "  > %s\n", t.Snippet)
			}
		}
	}
	return sb.String()
}

// RenderJSON renders d as pretty-printed JSON.
func RenderJSON(d Digest) (string, error) {
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func bucketKey(t time.Time, mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "hour":
		return t.Format("2006-01-02 15:00")
	case "day":
		return t.Format("2006-01-02")
	default:
		h := t.Hour()
		switch {
		case h >= 5 && h < 12:
			return "Morning"
		case h >= 12 && h < 17:
			return "Afternoon"
		case h >= 17 && h < 21:
			return "Evening"
		default:
			return "Night"
		}
	}
}

func sortedBuckets(m map[string]*Bucket, mode string) []Bucket {
	out := make([]Bucket, 0, len(m))
	for _, b := range m {
		out = append(out, *b)
	}
	if strings.EqualFold(mode, "hour") || strings.EqualFold(mode, "day") {
		sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
		return out
	}
	order := map[string]int{"Morning": 0, "Afternoon": 1, "Evening": 2, "Night": 3}
	sort.Slice(out, func(i, j int) bool { return order[out[i].Name] < order[out[j].Name] })
	return out
}

func topSenders(m map[string]int, limit int) []SenderCount {
	out := make([]SenderCount, 0, len(m))
	for s, c := range m {
		out = append(out, SenderCount{Sender: s, Count: c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Sender < out[j].Sender
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func sortedLabels(m map[string]int, limit int) []LabelCount {
	out := make([]LabelCount, 0, len(m))
	for l, c := range m {
		out = append(out, LabelCount{Label: l, Count: c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Label < out[j].Label
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func detectAction(msg gmailapi.Message, labels []gmailapi.Label, tagger *tagging.Engine) (string, bool) {
	if strings.Contains(msg.Subject, "?") {
		return "question in subject", true
	}
	if tagger != nil {
		s := tagger.Suggest(msg, labels)
		for _, sg := range s.Suggestions {
			if sg.Label == "Action-Required" && len(sg.Reasons) > 0 {
				return sg.Reasons[0], true
			}
		}
	}
	return "", false
}
