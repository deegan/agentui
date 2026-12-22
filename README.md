# AgentUI

A local Linux terminal dashboard for Claude Code, Codex, Antigravity CLI
(`agy`) and OpenCode. Run `./agentui` in a UTF-8 terminal. The Linux x86-64 executable is
self-contained. You can move it without the source tree, Go or SQLite tools.

A 120 × 32 terminal shows the token chart, per-session sparklines and a
breakdown for the selected session. At 40 rows or more, the weekly heatmap
appears alongside the other views. The compact layout works down to 52 × 16.

## Controls

| Key | Action |
| --- | --- |
| ↑ ↓ or k j | Move between sessions |
| Home / End or g / G | Jump to the first or last session |
| Enter | Inspect the selected session, including exact counts and reset times |
| ← → or h l | Switch among 1 hour, 6 hours, 24 hours and 7 days |
| w | Toggle the hourly heatmap for the last seven calendar dates |
| 1 / 2 / 3 | Filter the charts and sessions to Claude, Codex or agy |
| 4 | Filter to OpenCode when detected |
| o | View OpenCode providers, models and Go quotas. Use ↑ ↓ to scroll |
| 0 | Clear the filter |
| a or Tab | Toggle full history |
| p or Space | Pause or resume automatic reads |
| r | Read local sources immediately, including while paused |
| ? | Open the guide and check source warnings |
| Esc | Close a detail view or clear the filter |
| q or Ctrl+C | Quit |

For a single frame, use `./agentui --snapshot --width 120 --height 40`.
The snapshot includes project paths and pane names. Check it before sharing.

## Configuration

AgentUI creates `~/.config/agentui/config.json` on first launch using the
[embedded defaults](config.json). It leaves existing files intact. If it
cannot create the file, it uses defaults and shows a warning. Restart the
dashboard after editing, or use `./agentui --config /path/to/config.json`.

| Setting | Default | Meaning |
| --- | --- | --- |
| `refresh_seconds` | `2` | Seconds between reads, from 1 to 3600 |
| `chart_range` | `"1h"` | Initial chart window, one of `1h`, `6h`, `24h`, `7d` |
| `show_history` | `false` | Start with all sessions instead of tracked sessions |
| `stale_after_minutes` | `20` | Mark old quota samples with `!`, from 1 to 10080 |
| `colors` | See [config.json](config.json) | Per-agent colors in `#RRGGBB` format |
| `paths` | Empty strings | Override individual sources with absolute or `~/` paths |

You can supply just the fields you want to change. To start with six hours of
data, a five-second refresh and a different Codex color, use

```json
{
  "chart_range": "6h",
  "refresh_seconds": 5,
  "colors": { "codex": "#65DBAD" }
}
```

## OpenCode

The fourth panel appears automatically when AgentUI finds OpenCode
configuration, a session or an account limit. Existing AgentUI settings
inherit the new defaults without a rewrite.

Press `o` to compare the model reported by the session with your default model
and explicitly configured providers and models. AgentUI reads local JSON and
JSONC, including [global, project and managed settings](https://opencode.ai/docs/config/).
Project overrides are resolved from the directory where you start AgentUI.
For a matching model, `limit.context` enables a context percentage.
AgentUI reads literal model IDs and skips file and environment substitutions.
It does not load plugins, retrieve credentials or contact providers.

Press `4` to see sessions and usage across all providers used through
OpenCode. AgentUI reads the local database, including uncheckpointed writes,
and falls back to legacy JSON storage when no database exists. It counts
OpenCode requests once under OpenCode, including when you use a third-party
model. Omarchy's OpenCode Go limits apply to that subscription only.
The `o` panel also shows the monthly meter when available.

## Understanding the numbers

- **Session and weekly gauges** show the fraction of the account quota used
  and time until reset. AgentUI reads Omarchy's local reports and newer Codex
  rate-limit events. The dashboard refresh interval controls local reads.
  Omarchy updates account data separately. `caps 5m` means the oldest displayed
  reading is five minutes old. A missing window says `not reported`. A passed
  reset time says `reset due` until a new reading arrives.
- **Tokens** include fresh input, output, cache reads and cache writes. Cached
  Codex input is counted once. Reasoning already in output is counted once.
  The selected session includes child usage. The context column refers to the
  root's latest reported context or recent request size. A percentage appears
  when a context maximum is known. Cache hit is cache reads divided by all input.
- **Time** uses the local timezone. The header covers all agents, with the
  tokens-per-minute rate averaged over five minutes. Each provider card
  shows today and the last seven calendar dates. The activity chart uses a
  rolling window with one time bin per column. `~ timing` marks usage from
  cumulative counters assigned to the preceding Claude log time or the
  latest OpenCode session timestamp. Session
  sparklines use five-minute bins scaled to each row's peak. The weekly
  heatmap uses logarithmic intensity per hour.
- **Sessions** include open conversations, saved entries and logs active in
  the past 15 minutes. A matching process or a held conversation lock counts
  as open, even if the client is idle. A saved entry does not confirm a live
  process. Unavailable terminal data appears as a dash. The model comes from
  the most recent matching session's records, so model changes can take until
  the next logged request to appear.

## Local sources

| Path setting | Default | Data |
| --- | --- | --- |
| `claude` | `~/.claude` or `CLAUDE_CONFIG_DIR` | Project JSONL and interactive session registry |
| `codex` | `~/.codex` or `CODEX_HOME` | Rollout JSONL, quota events, writer locks |
| `agy` | `~/.gemini/antigravity-cli` | SQLite conversation metadata and presence locks |
| `opencode` | `~/.local/share/opencode` or `OPENCODE_DB` | OpenCode data directory or SQLite file |
| `opencode_config` | `~/.config/opencode` | Global OpenCode settings directory |
| `herdr_session` | `~/.config/herdr/session.json` | Session IDs, pane numbers and names |
| `omarchy_usage` | `~/.local/state/omarchy/agents/usage` | Account limits and plan labels |

OpenCode, Herdr and Omarchy paths respect the corresponding XDG config,
data and state directories. A saved OpenCode tab is marked as saved until
a matching live terminal process is found. OpenCode reads can be redirected
using `OPENCODE_DB` (relative names resolve inside the data directory),
`OPENCODE_CONFIG`, `OPENCODE_CONFIG_DIR` and `OPENCODE_CONFIG_CONTENT`.
Without Omarchy, Claude, agy and OpenCode quota gauges are unavailable. Session
accounting still works with the agents' local files. Usage covers retained
logs in the configured directories. JSONL rows larger than 8 MiB are skipped.
Local formats can change when agent CLIs update.

AgentUI reads local files and Linux process metadata. It makes no provider
requests, and stores no transcript copies. It checks for held locks using a
nonblocking shared lock probe and immediately closes the descriptor. For
same-user agent processes it checks Herdr markers and Rex's
[`REX_BLOCK`](https://www.superlogical.com/rex/docs/automate/cli#command-targets)
or [legacy `REX_SESSION`](https://www.superlogical.com/rex/changelog?platform=server).
Restricted process visibility can prevent terminal attribution. Ambiguous
processes can appear as separate rows with unknown token counts.

## Build and test

Use Go 1.24 or newer. Run `make` to build a single stripped binary with
`CGO_ENABLED=0`. Run `make test` for the Go tests or `make check` to include
vet and race detection. The race detector needs a C compiler.

If Go is installed through mise without a default version, use
`mise exec go@1.25 -- make` and `mise exec go@1.25 -- make check`.
