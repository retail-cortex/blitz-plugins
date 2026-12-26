// Package config parses and normalizes Blitz Gmail plugin configuration.
package config

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

const (
	// DefaultAccount is the fallback account profile name.
	DefaultAccount = "default"
	// DefaultTimezone is the fallback timezone for digests.
	DefaultTimezone = "Local"
	// DefaultFormat is the fallback rendering format.
	DefaultFormat = "markdown"
	// DefaultMaxResults is the fallback per-query message limit.
	DefaultMaxResults = 25
	// MinMaxResults is the lower bound for max_results.
	MinMaxResults = 1
	// MaxMaxResults is the upper bound for max_results.
	MaxMaxResults = 500
)

var validAccountPattern = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

// TagRule represents a parsed custom tagging rule of the form Label=term1,term2.
type TagRule struct {
	Label string
	Terms []string
}

// PluginConfig holds the normalized configuration matching config-parameters.json.
type PluginConfig struct {
	CredentialsPath string    `json:"credentials_path"`
	Account         string    `json:"account"`
	Timezone        string    `json:"timezone"`
	DefaultFormat   string    `json:"default_format"`
	MaxResults      int       `json:"max_results"`
	AllowDirectSend bool      `json:"allow_direct_send"`
	ExcludedLabels  []string  `json:"excluded_labels"`
	CustomTagRules  []string  `json:"custom_tag_rules"`
	ParsedRules     []TagRule `json:"-"`
}

// Defaults returns a PluginConfig populated with safe defaults.
func Defaults() PluginConfig {
	return PluginConfig{
		Account:        DefaultAccount,
		Timezone:       DefaultTimezone,
		DefaultFormat:  DefaultFormat,
		MaxResults:     DefaultMaxResults,
		ExcludedLabels: []string{"SPAM", "TRASH"},
	}
}

// Parse decodes raw JSON from BLITZ_PLUGIN_CONFIG, applies safe defaults on empty
// or malformed input (CONT-05), falls back to GMAIL_CREDENTIALS_PATH when
// credentials_path is unset, clamps bounds, validates account names, and parses
// custom_tag_rules.
func Parse(raw string, getenv func(string) string) PluginConfig {
	cfg := Defaults()
	if trimmed := strings.TrimSpace(raw); trimmed != "" {
		// Intentionally fall back to defaults if config JSON is malformed.
		_ = json.Unmarshal([]byte(trimmed), &cfg)
	}

	cfg.CredentialsPath = strings.TrimSpace(cfg.CredentialsPath)
	if cfg.CredentialsPath == "" && getenv != nil {
		cfg.CredentialsPath = strings.TrimSpace(getenv("GMAIL_CREDENTIALS_PATH"))
	}

	if err := ValidateAccount(cfg.Account); err != nil {
		cfg.Account = DefaultAccount
	}

	cfg.Timezone = strings.TrimSpace(cfg.Timezone)
	if cfg.Timezone == "" {
		cfg.Timezone = DefaultTimezone
	}

	cfg.DefaultFormat = strings.ToLower(strings.TrimSpace(cfg.DefaultFormat))
	if cfg.DefaultFormat != "markdown" && cfg.DefaultFormat != "json" {
		cfg.DefaultFormat = DefaultFormat
	}

	if cfg.MaxResults == 0 {
		cfg.MaxResults = DefaultMaxResults
	} else if cfg.MaxResults < MinMaxResults {
		cfg.MaxResults = MinMaxResults
	} else if cfg.MaxResults > MaxMaxResults {
		cfg.MaxResults = MaxMaxResults
	}

	if cfg.ExcludedLabels == nil {
		cfg.ExcludedLabels = []string{"SPAM", "TRASH"}
	} else {
		cleaned := make([]string, 0, len(cfg.ExcludedLabels))
		for _, lbl := range cfg.ExcludedLabels {
			if t := strings.TrimSpace(lbl); t != "" {
				cleaned = append(cleaned, t)
			}
		}
		cfg.ExcludedLabels = cleaned
	}

	cfg.ParsedRules = ParseTagRules(cfg.CustomTagRules)
	return cfg
}

// ValidateAccount rejects empty or unsafe account names to prevent path traversal.
func ValidateAccount(account string) error {
	trimmed := strings.TrimSpace(account)
	if trimmed == "" {
		return fmt.Errorf("account name must not be empty")
	}
	if strings.Contains(trimmed, "..") {
		return fmt.Errorf("account name %q must not contain '..'", account)
	}
	if !validAccountPattern.MatchString(trimmed) {
		return fmt.Errorf("account name %q contains invalid characters", account)
	}
	return nil
}

// ParseTagRules parses entries of the form "Label=term1,term2" or "Label=@domain.com".
// Malformed entries without '=' or without a label/terms are skipped.
func ParseTagRules(raw []string) []TagRule {
	if len(raw) == 0 {
		return nil
	}
	rules := make([]TagRule, 0, len(raw))
	for _, entry := range raw {
		idx := strings.Index(entry, "=")
		if idx <= 0 {
			continue
		}
		label := strings.TrimSpace(entry[:idx])
		if label == "" {
			continue
		}
		rawTerms := strings.Split(entry[idx+1:], ",")
		terms := make([]string, 0, len(rawTerms))
		for _, rt := range rawTerms {
			if t := strings.ToLower(strings.TrimSpace(rt)); t != "" {
				terms = append(terms, t)
			}
		}
		if len(terms) == 0 {
			continue
		}
		rules = append(rules, TagRule{Label: label, Terms: terms})
	}
	return rules
}

// ResolveLocation converts "Local", "UTC", or an IANA timezone name to a *time.Location.
func ResolveLocation(tz string) (*time.Location, error) {
	trimmed := strings.TrimSpace(tz)
	if trimmed == "" || strings.EqualFold(trimmed, "Local") {
		return time.Local, nil
	}
	if strings.EqualFold(trimmed, "UTC") {
		return time.UTC, nil
	}
	loc, err := time.LoadLocation(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid timezone %q: %w", tz, err)
	}
	return loc, nil
}
