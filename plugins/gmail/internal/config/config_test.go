package config

import (
	"reflect"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	t.Parallel()

	envWithCreds := func(k string) string {
		if k == "GMAIL_CREDENTIALS_PATH" {
			return "/env/credentials.json"
		}
		return ""
	}
	emptyEnv := func(string) string { return "" }

	tests := []struct {
		name string
		raw  string
		env  func(string) string
		want PluginConfig
	}{
		{
			name: "empty config uses defaults and env credentials",
			raw:  "",
			env:  envWithCreds,
			want: PluginConfig{
				CredentialsPath: "/env/credentials.json",
				Account:         DefaultAccount,
				Timezone:        DefaultTimezone,
				DefaultFormat:   DefaultFormat,
				MaxResults:      DefaultMaxResults,
				AllowDirectSend: false,
				ExcludedLabels:  []string{"SPAM", "TRASH"},
			},
		},
		{
			name: "malformed json falls back to defaults",
			raw:  "{not-valid-json",
			env:  emptyEnv,
			want: Defaults(),
		},
		{
			name: "partial overrides and clamps",
			raw: `{
				"credentials_path": "/cfg/creds.json",
				"account": "work.main",
				"timezone": "UTC",
				"default_format": "JSON",
				"max_results": 999,
				"allow_direct_send": true,
				"excluded_labels": ["PROMOTIONS", " "],
				"custom_tag_rules": ["Clients=@acme.com,proposal", "bad-entry", "Empty="]
			}`,
			env: envWithCreds,
			want: PluginConfig{
				CredentialsPath: "/cfg/creds.json",
				Account:         "work.main",
				Timezone:        "UTC",
				DefaultFormat:   "json",
				MaxResults:      MaxMaxResults,
				AllowDirectSend: true,
				ExcludedLabels:  []string{"PROMOTIONS"},
				CustomTagRules:  []string{"Clients=@acme.com,proposal", "bad-entry", "Empty="},
				ParsedRules: []TagRule{
					{Label: "Clients", Terms: []string{"@acme.com", "proposal"}},
				},
			},
		},
		{
			name: "negative max_results clamped to minimum",
			raw:  `{"max_results": -5, "account": "../escape", "default_format": "xml"}`,
			env:  emptyEnv,
			want: PluginConfig{
				Account:        DefaultAccount,
				Timezone:       DefaultTimezone,
				DefaultFormat:  DefaultFormat,
				MaxResults:     MinMaxResults,
				ExcludedLabels: []string{"SPAM", "TRASH"},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := Parse(tc.raw, tc.env)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("Parse() mismatch\ngot:  %+v\nwant: %+v", got, tc.want)
			}
		})
	}
}

func TestValidateAccount(t *testing.T) {
	t.Parallel()

	tests := []struct {
		account string
		wantErr bool
	}{
		{"default", false},
		{"work-1.test_2", false},
		{"", true},
		{"../secret", true},
		{"a/b", true},
		{"bad name", true},
	}

	for _, tc := range tests {
		t.Run(tc.account, func(t *testing.T) {
			t.Parallel()
			err := ValidateAccount(tc.account)
			if (err != nil) != tc.wantErr {
				t.Fatalf("ValidateAccount(%q) err=%v, wantErr=%v", tc.account, err, tc.wantErr)
			}
		})
	}
}

func TestResolveLocation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		tz      string
		want    *time.Location
		wantErr bool
	}{
		{"", time.Local, false},
		{"Local", time.Local, false},
		{"UTC", time.UTC, false},
		{"Invalid/Zone_Name", nil, true},
	}

	for _, tc := range tests {
		t.Run(tc.tz, func(t *testing.T) {
			t.Parallel()
			got, err := ResolveLocation(tc.tz)
			if (err != nil) != tc.wantErr {
				t.Fatalf("ResolveLocation(%q) err=%v, wantErr=%v", tc.tz, err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			if got.String() != tc.want.String() {
				t.Fatalf("ResolveLocation(%q) = %s, want %s", tc.tz, got, tc.want)
			}
		})
	}
}
