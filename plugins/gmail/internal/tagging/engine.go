// Package tagging provides a deterministic Gmail label suggestion engine.
package tagging

import (
	"fmt"
	"net/mail"
	"sort"
	"strings"

	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/config"
	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/gmailapi"
)

const defaultMaxSuggestions = 3

// Suggestion represents a single candidate Gmail label for a message.
type Suggestion struct {
	Label           string   `json:"label"`
	ExistingLabelID string   `json:"existingLabelId,omitempty"`
	IsNew           bool     `json:"isNew"`
	Confidence      float64  `json:"confidence"`
	Reasons         []string `json:"reasons"`
}

// MessageSuggestions holds label suggestions for one email.
type MessageSuggestions struct {
	MessageID   string       `json:"messageId"`
	Subject     string       `json:"subject"`
	From        string       `json:"from"`
	Suggestions []Suggestion `json:"suggestions"`
}

// Engine suggests labels using custom rules, existing user labels, and built-in heuristics.
type Engine struct {
	rules          []config.TagRule
	excludedLabels map[string]struct{}
	maxSuggestions int
}

// NewEngine constructs a deterministic tagging Engine.
func NewEngine(rules []config.TagRule, excludedLabels []string) *Engine {
	excl := make(map[string]struct{}, len(excludedLabels))
	for _, l := range excludedLabels {
		excl[strings.ToLower(strings.TrimSpace(l))] = struct{}{}
	}
	return &Engine{
		rules:          rules,
		excludedLabels: excl,
		maxSuggestions: defaultMaxSuggestions,
	}
}

type builtinRule struct {
	label      string
	confidence float64
	keywords   []string
	check      func(msg gmailapi.Message, fromDomain string) (string, bool)
}

var builtinRules = []builtinRule{
	{
		label:      "Calendar-Invites",
		confidence: 0.92,
		keywords:   []string{"invitation:", "updated invitation:", "canceled event:", "accepted:", "declined:"},
		check: func(msg gmailapi.Message, _ string) (string, bool) {
			if msg.HasCalendar {
				return "contains text/calendar invite", true
			}
			return "", false
		},
	},
	{
		label:      "Security-Alerts",
		confidence: 0.90,
		keywords:   []string{"security alert", "new sign-in", "verification code", "password reset", "two-factor", "2fa"},
	},
	{
		label:      "Receipts-Finance",
		confidence: 0.85,
		keywords:   []string{"receipt", "invoice", "payment received", "order confirmation", "billing statement", "tax document"},
	},
	{
		label:      "Shipping",
		confidence: 0.84,
		keywords:   []string{"shipped", "tracking number", "out for delivery", "delivered", "shipment"},
	},
	{
		label:      "Travel",
		confidence: 0.84,
		keywords:   []string{"flight confirmation", "boarding pass", "itinerary", "hotel reservation", "check-in"},
	},
	{
		label:      "Newsletters",
		confidence: 0.82,
		keywords:   []string{"unsubscribe", "weekly digest", "newsletter"},
		check: func(msg gmailapi.Message, _ string) (string, bool) {
			if msg.Headers["list-unsubscribe"] != "" {
				return "has List-Unsubscribe header", true
			}
			return "", false
		},
	},
	{
		label:      "Automated-Notifications",
		confidence: 0.78,
		check: func(msg gmailapi.Message, fromDomain string) (string, bool) {
			if v := strings.ToLower(msg.Headers["auto-submitted"]); v != "" && v != "no" {
				return "has Auto-Submitted header", true
			}
			fromLower := strings.ToLower(msg.From)
			if strings.Contains(fromLower, "noreply") || strings.Contains(fromLower, "no-reply") {
				return fmt.Sprintf("automated sender (%s)", fromDomain), true
			}
			return "", false
		},
	},
	{
		label:      "Action-Required",
		confidence: 0.80,
		keywords:   []string{"action required", "please review", "please confirm", "follow up", "deadline", "eod", "asap", "waiting on your"},
		check: func(msg gmailapi.Message, _ string) (string, bool) {
			if strings.Contains(msg.Subject, "?") {
				return "subject contains a question", true
			}
			return "", false
		},
	},
}

// Suggest produces up to maxSuggestions deterministic label recommendations for msg.
func (e *Engine) Suggest(msg gmailapi.Message, existingLabels []gmailapi.Label) MessageSuggestions {
	res := MessageSuggestions{
		MessageID: msg.ID,
		Subject:   msg.Subject,
		From:      msg.From,
	}

	labelByLower := make(map[string]gmailapi.Label, len(existingLabels))
	for _, l := range existingLabels {
		labelByLower[strings.ToLower(l.Name)] = l
	}
	appliedIDs := make(map[string]struct{}, len(msg.LabelIDs))
	for _, id := range msg.LabelIDs {
		appliedIDs[id] = struct{}{}
	}

	fromDomain := extractDomain(msg.From)
	haystack := strings.ToLower(msg.From + " " + msg.Subject + " " + msg.Snippet)

	candidates := make(map[string]*Suggestion)
	addCandidate := func(label string, confidence float64, reason string) {
		key := strings.ToLower(strings.TrimSpace(label))
		if key == "" {
			return
		}
		if _, excluded := e.excludedLabels[key]; excluded {
			return
		}
		existing, hasExisting := labelByLower[key]
		if hasExisting {
			if _, applied := appliedIDs[existing.ID]; applied {
				return
			}
			if _, excluded := e.excludedLabels[strings.ToLower(existing.ID)]; excluded {
				return
			}
		}
		if c, ok := candidates[key]; ok {
			if confidence > c.Confidence {
				c.Confidence = confidence
			}
			c.Reasons = appendUnique(c.Reasons, reason)
			return
		}
		s := &Suggestion{
			Label:      label,
			IsNew:      !hasExisting,
			Confidence: confidence,
			Reasons:    []string{reason},
		}
		if hasExisting {
			s.Label = existing.Name
			s.ExistingLabelID = existing.ID
		}
		candidates[key] = s
	}

	// 1. Custom user rules (highest priority).
	for _, rule := range e.rules {
		for _, term := range rule.Terms {
			if strings.HasPrefix(term, "@") {
				if strings.HasSuffix(fromDomain, strings.TrimPrefix(term, "@")) {
					addCandidate(rule.Label, 0.96, fmt.Sprintf("custom rule matched sender domain %s", term))
					break
				}
			} else if strings.Contains(haystack, term) {
				addCandidate(rule.Label, 0.95, fmt.Sprintf("custom rule matched %q", term))
				break
			}
		}
	}

	// 2. Existing user labels (reuse existing taxonomy).
	for _, l := range existingLabels {
		if !strings.EqualFold(l.Type, "user") {
			continue
		}
		token := strings.ToLower(strings.TrimSpace(l.Name))
		if len(token) < 3 {
			continue
		}
		if strings.Contains(haystack, token) {
			addCandidate(l.Name, 0.88, fmt.Sprintf("matched existing label %q", l.Name))
		}
	}

	// 3. Built-in high-signal heuristics.
	for _, br := range builtinRules {
		if br.check != nil {
			if reason, ok := br.check(msg, fromDomain); ok {
				addCandidate(br.label, br.confidence, reason)
			}
		}
		for _, kw := range br.keywords {
			if strings.Contains(haystack, kw) {
				addCandidate(br.label, br.confidence, fmt.Sprintf("matched keyword %q", kw))
				break
			}
		}
	}

	if len(candidates) == 0 {
		return res
	}
	list := make([]Suggestion, 0, len(candidates))
	for _, c := range candidates {
		list = append(list, *c)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Confidence != list[j].Confidence {
			return list[i].Confidence > list[j].Confidence
		}
		return list[i].Label < list[j].Label
	})
	if len(list) > e.maxSuggestions {
		list = list[:e.maxSuggestions]
	}
	res.Suggestions = list
	return res
}

func extractDomain(from string) string {
	addr := from
	if parsed, err := mail.ParseAddress(from); err == nil {
		addr = parsed.Address
	}
	if at := strings.LastIndex(addr, "@"); at >= 0 {
		return strings.ToLower(strings.TrimSpace(addr[at+1:]))
	}
	return ""
}

func appendUnique(items []string, val string) []string {
	for _, existing := range items {
		if existing == val {
			return items
		}
	}
	return append(items, val)
}
