# Gmail Blitz Plugin

Self-contained Go plugin (`blitz-plugin-cli/v1`) for authenticating with Gmail via OAuth 2.0 (Desktop PKCE loopback flow), reading/searching messages and labels, creating drafts and threaded replies, suggesting/applying Gmail labels deterministically, and generating daily or arbitrary time-window email digests.

## Google Cloud OAuth Setup

1. Open the [Google Cloud Console](https://console.cloud.google.com/) and create or select a project.
2. Enable the **Gmail API** under **APIs & Services → Library**.
3. Configure the **OAuth consent screen** (External or Internal; add your Google account as a Test User while in testing mode).
4. Under **APIs & Services → Credentials**, create an **OAuth client ID** with application type **Desktop app**.
5. Download the resulting `credentials.json` and store it **outside any git repository** (for example, `~/.config/blitz-gmail/credentials.json` with `chmod 600`).

## Configuration (`config-parameters.json`)

| Key | Type | Default | Description |
| --- | --- | --- | --- |
| `credentials_path` | `string` | `""` | Path to Google Desktop OAuth `credentials.json` (fallback: `GMAIL_CREDENTIALS_PATH`). |
| `account` | `string` | `"default"` | Named account profile used to isolate stored OAuth tokens. |
| `timezone` | `string` | `"Local"` | IANA timezone for digests (e.g., `America/Chicago`, `UTC`, `Local`). |
| `default_format` | `select` | `"markdown"` | Default output format (`markdown` or `json`). |
| `max_results` | `number` | `25` | Default maximum messages fetched per query (`1`–`500`). |
| `allow_direct_send` | `boolean` | `false` | Safety toggle required alongside `--send` (`reply`) or `--confirm` (`send-draft`). |
| `excluded_labels` | `string_array` | `["SPAM", "TRASH"]` | Labels excluded from tag suggestions. |
| `custom_tag_rules` | `string_array` | `[]` | Custom rules in the form `Label=term1,term2` or `Label=@domain.com`. |

## Security & Safety Model

- **External token storage:** OAuth tokens are stored outside `$BLITZ_WORKSPACE_DIR` at `$XDG_CONFIG_HOME/blitz-gmail/tokens/<account>.json` (default `~/.config/blitz-gmail/tokens/<account>.json`) with `0700` directory and atomic `0600` file permissions.
- **PKCE loopback login:** Uses random `state` validation and S256 PKCE bound to `127.0.0.1:0`. Tokens are never printed to stdout or stderr.
- **Draft-first sending (two-key safety gate):**
  - `reply` creates a threaded draft by default.
  - Direct sending via `reply --send` requires **both** `--send` **and** `allow_direct_send: true`.
  - Sending an existing draft via `send-draft` requires **both** `--confirm` **and** `allow_direct_send: true`.
- **Workspace write confinement:** `--write <rel-path>` on `summarize-day` and `summarize-time` rejects absolute paths and `..` traversal outside `$BLITZ_WORKSPACE_DIR`.

## Command Examples

```bash
# Authenticate (use --readonly for gmail.readonly scope, --no-browser for headless)
blitz plugin run gmail login --credentials ~/.config/blitz-gmail/credentials.json

# Check authentication status
blitz plugin run gmail status

# List and search messages
blitz plugin run gmail list --label INBOX --max 10
blitz plugin run gmail search "from:boss newer_than:7d" --format json

# Read a message or full thread
blitz plugin run gmail read --id <message-id>
blitz plugin run gmail read --id <thread-id> --thread

# Draft-first compose & reply
blitz plugin run gmail draft --to alice@example.com --subject "Update" --body "Draft text"
blitz plugin run gmail reply --id <message-id> --body "Thanks, I will review." --reply-all

# Direct send (only works when allow_direct_send = true in plugin config)
blitz plugin run gmail reply --id <message-id> --body "Approved." --send
blitz plugin run gmail send-draft --id <draft-id> --confirm

# Tag suggestions (dry-run by default)
blitz plugin run gmail suggest-tags --query "in:inbox" --max 25
blitz plugin run gmail suggest-tags --id <message-id> --apply --create-labels
blitz plugin run gmail apply-label --id <message-id> --label Clients --create

# Daily and time-window digests
blitz plugin run gmail summarize-day --date today --write digests/today.md
blitz plugin run gmail summarize-day --date yesterday --format json
blitz plugin run gmail summarize-time --last 4h --bucket hour
blitz plugin run gmail summarize-time --since "2026-04-01 09:00" --until "2026-04-01 17:00"

# Logout (add --revoke to revoke token with Google)
blitz plugin run gmail logout --revoke
```
