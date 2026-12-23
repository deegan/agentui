# ![AgentUI](agentui-banner.jpeg)

<p align="center">
  <strong>A terminal dashboard for Claude Code, Codex, Antigravity CLI (agy) and OpenCode.</strong>
</p>
<p align="center">
  <a href="#downloads">Downloads</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#windows-and-wsl">Windows and WSL</a> ·
  <a href="#dashboard">Dashboard</a> ·
  <a href="#controls">Controls</a> ·
  <a href="#configuration">Configuration</a> ·
  <a href="#data-sources">Data sources</a> ·
  <a href="#development">Development</a>
</p>

AgentUI shows which projects are using tokens, which models are active and
when your account limits reset. It reads local agent files and, on Linux,
process metadata. It makes no provider requests and stores no copies of
your conversations.

## Downloads

Look for the archive that matches your system under **Assets** on
[GitHub Releases](https://github.com/deegan/agentui/releases). Each contains
one executable with SQLite built in. You can run it without installing Go.

| System | Processor | Archive |
| --- | --- | --- |
| Linux or WSL | Intel or AMD 64-bit | `agentui-linux-amd64.tar.gz` |
| macOS | Apple Silicon | `agentui-darwin-arm64.tar.gz` |
| macOS | Intel | `agentui-darwin-amd64.tar.gz` |
| Windows | Intel or AMD 64-bit | `agentui-windows-amd64.zip` |
| Windows | ARM64 | `agentui-windows-arm64.zip` |

Extract the archive and run `./agentui` in a terminal or `.\agentui.exe`
in PowerShell. For agents running inside WSL, use the Linux build in the
[same distro](#windows-and-wsl). The macOS downloads are not notarized.

<details>
<summary><strong>Verify a download</strong></summary>

Download `SHA256SUMS` from the same release. Compare the hash beside your
archive’s name with the output of the matching command. Substitute the
filename you downloaded.

```sh
# Linux or WSL
sha256sum agentui-linux-amd64.tar.gz

# macOS
shasum -a 256 agentui-darwin-arm64.tar.gz
```

```powershell
Get-FileHash .\agentui-windows-amd64.zip -Algorithm SHA256
```

</details>

## Quick start

On **Linux, macOS or WSL**, build with Git, Make and **Go 1.24 or newer**.
Run AgentUI in a UTF-8 terminal.

```sh
git clone https://github.com/deegan/agentui.git
cd agentui
make
./agentui
```

The build produces a single executable with SQLite support built in.
To run it from any project, install it in a directory on your
`PATH`, such as `~/.local/bin`.

```sh
mkdir -p "$HOME/.local/bin"
install -m 755 agentui "$HOME/.local/bin/agentui"
```

On first launch, AgentUI creates [its configuration](#configuration) and
looks for local sessions. Press <kbd>a</kbd> to include past sessions or
<kbd>?</kbd> to check for source warnings.

On **macOS and native Windows**, AgentUI reads local usage, saved sessions
and conversation locks. Live terminal detection for Herdr and Rex requires
Linux `/proc`. Saved Herdr panes can still appear on all three platforms.

### Windows and WSL

Run AgentUI in the same environment as the agent CLI. Windows Terminal can
host both PowerShell and WSL tabs, each with a different home directory.

| Where the agents run | Which build to use | AgentUI settings |
| --- | --- | --- |
| Linux tools in WSL | Build and run `./agentui` in the same distro as the same user | `~/.config/agentui/config.json` |
| Native Windows tools, including an `.exe` launched from WSL | Run `agentui.exe` under the same Windows account | `%USERPROFILE%\.config\agentui\config.json` |

For **native Windows**, use PowerShell with Git and Go 1.24 or newer.

```powershell
git clone https://github.com/deegan/agentui.git
Set-Location agentui
$env:CGO_ENABLED = "0"
go build -mod=readonly -buildvcs=false -trimpath -ldflags="-s -w" -o agentui.exe .
.\agentui.exe
```

For **mixed setups**, run a copy in each environment to follow both sets
of sessions. A single instance reads one root per agent. To read a Windows
Codex log directory from WSL, set `paths.codex` to a
[mounted Windows path](https://learn.microsoft.com/en-us/windows/wsl/filesystems)
such as `/mnt/c/Users/Alex/.codex`. That replaces the WSL Codex directory
for this instance. Linux process detection only sees the Linux side.

## Dashboard

![AgentUI showing four agent cards, quota gauges, a stacked token chart and six sessions in Herdr and Rex](docs/dashboard.png)

*Example dashboard with simulated usage. Try 120 × 32 for the chart and session
breakdown. At 40 rows, the weekly heatmap appears too. The compact view fits
in 52 × 16.*

**Follow a spike.** In the example above, Codex accounts for 443k tokens
in the last hour. Press <kbd>2</kbd> to isolate Codex in the chart and
session list. Compare the sparklines for `atlas` and `worker` to see when
each project was active. Select a row and press <kbd>Enter</kbd> for exact
token counts, cache reads and writes, context use and reset times.

**Check your limits.** The session and weekly bars show the percentage of
your account quota **used** and the time until reset. In the example, Codex
has used 78% of its weekly quota and resets in 1 day and 11 hours. Token
totals come from local activity, so charts still work when a quota says
`not reported`.

| Agent | Session data | Quota source |
| --- | --- | --- |
| <kbd>1</kbd> Claude Code | Project logs and interactive sessions | Omarchy |
| <kbd>2</kbd> Codex | Rollout logs and writer locks | Codex rate-limit events or Omarchy, whichever is newer |
| <kbd>3</kbd> Antigravity CLI | Conversation database and presence locks | Omarchy |
| <kbd>4</kbd> OpenCode | SQLite database or legacy JSON | Omarchy reports for the OpenCode Go subscription |

**Find the terminal.** The session list identifies Herdr panes and Rex
terminals when AgentUI can match them. An `open` session has a process or
held lock and may be idle. A `saved` session has a saved entry without a
confirmed live process. The default view also includes sessions active in
the last 15 minutes.

**Find a Herdr team.** The Sessions table groups agents by persistent Herdr
session across tabs and workspaces, followed by **Other sessions**. Groups
and their members follow the existing open, saved and recent activity order.
The arrow keys skip headings. A managed pane without a conversation ID can
appear as saved with no usage. Its conversation may appear separately until
AgentUI can match it to that pane.

<details>
<summary><strong>How to read the charts and counters</strong></summary>

- **Header** — Today's total and the five-minute average in tokens per
  minute cover all agents, even with a filter active.
- **Activity** — Each column represents one interval in the rolling window.
  The `~ timing` label marks approximate timestamps from cumulative Claude
  or OpenCode counters. Each session sparkline uses five-minute intervals
  and scales to that session’s own peak.
- **Week** — The cards and heatmap cover today and the previous six calendar
  dates in local time. Each heatmap cell represents one hour on a logarithmic
  color scale. The chart’s `7d` window covers a rolling 168 hours.
- **Tokens** — Totals include fresh input, output, cache reads and cache
  writes. Cached Codex input and reasoning included in output count once.
  Cache hit rate is cache reads divided by all input.
- **Context** — Session totals include subagents. Context reflects the root
  session’s latest reported context or recent request size. A percentage
  appears when the context limit is known. A model change may take until
  the next logged request to appear.
- **Quota age** — `caps 5m` means the oldest reading is five minutes old.
  `!` flags stale data. After a reset, `reset due` stays visible until a
  fresh report arrives. Omarchy updates its reports independently of
  AgentUI’s refresh interval.

</details>

## Controls

| Key | Action |
| --- | --- |
| <kbd>↑</kbd> <kbd>↓</kbd> or <kbd>k</kbd> <kbd>j</kbd> | Select a session |
| <kbd>Home</kbd> <kbd>End</kbd> or <kbd>g</kbd> <kbd>G</kbd> | Jump to the first or last session |
| <kbd>Enter</kbd> | Toggle session details |
| <kbd>←</kbd> <kbd>→</kbd> or <kbd>h</kbd> <kbd>l</kbd> | Cycle through 1 hour, 6 hours, 24 hours and 7 days |
| <kbd>w</kbd> | Toggle the weekly heatmap |
| <kbd>1</kbd> – <kbd>4</kbd> / <kbd>0</kbd> | Filter by agent / clear the filter |
| <kbd>o</kbd> | Show OpenCode models, providers and Go quotas when detected |
| <kbd>a</kbd> or <kbd>Tab</kbd> | Toggle full history |
| <kbd>p</kbd> or <kbd>Space</kbd> | Pause or resume automatic reads |
| <kbd>r</kbd> | Refresh immediately, even while paused |
| <kbd>?</kbd> | Show the guide and source warnings |
| <kbd>Esc</kbd> | Close a panel or clear the filter |
| <kbd>q</kbd> or <kbd>Ctrl</kbd> + <kbd>C</kbd> | Quit |

To print one frame and exit, run the following command. Review the output
before sharing it, since project paths and pane names can appear in the frame.

```sh
agentui --snapshot --width 120 --height 40
```

## Configuration

Edit `~/.config/agentui/config.json` and restart AgentUI. You only need to
supply the settings you want to change. This example starts with a six-hour
chart, reads every five seconds and gives Codex a mint green accent.

```json
{
  "chart_range": "6h",
  "refresh_seconds": 5,
  "colors": { "codex": "#65DBAD" }
}
```

| Setting | Default | Accepted values |
| --- | --- | --- |
| `refresh_seconds` | `2` | 1–3600 seconds between reads |
| `chart_range` | `"1h"` | `1h`, `6h`, `24h`, `7d` |
| `show_history` | `false` | Set to `true` to start with all sessions |
| `stale_after_minutes` | `20` | 1–10080 minutes before a quota sample gets a warning |
| `colors` | [Default palette](internal/config/config.json) | A `#RRGGBB` color per agent |
| `paths` | Auto-detect | Absolute or `~/` paths for [individual sources](#data-sources) |

Use `agentui --config /path/to/config.json` to load a different file.
AgentUI preserves existing files. If it cannot create a missing file,
it uses the [embedded defaults](internal/config/config.json) and shows a warning.

### OpenCode

The fourth card appears when AgentUI finds OpenCode configuration, a session
or a quota. Launch AgentUI from your project directory to pick up project
overrides. Press <kbd>o</kbd> to compare the session model with the configured
default and scroll through providers and models using <kbd>↑</kbd> and
<kbd>↓</kbd>. A matching `limit.context` enables a context percentage.

Requests made through OpenCode count once under OpenCode, including requests
to third-party models. The Go quota gauges apply only to that subscription.
The models panel also shows the monthly limit when available.

## Data sources

AgentUI can track sessions without Omarchy. Usage history covers the local
records your agents have retained. To override a location, set the matching
key inside `paths`.

| Key | Default location | Override |
| --- | --- | --- |
| `claude` | `~/.claude` | `CLAUDE_CONFIG_DIR` |
| `codex` | `~/.codex` | `CODEX_HOME` |
| `agy` | `~/.gemini/antigravity-cli` | |
| `opencode` | `~/.local/share/opencode` | `XDG_DATA_HOME`, `OPENCODE_DB` |
| `opencode_config` | `~/.config/opencode` | `XDG_CONFIG_HOME` |
| `herdr_session` | `~/.config/herdr/session.json` | `XDG_CONFIG_HOME` |
| `omarchy_usage` | `~/.local/state/omarchy/agents/usage` | `XDG_STATE_HOME` |

Alongside Herdr’s `session.json`, AgentUI reads `sessions/<name>/session.json`
for each named session, even if the default file is missing. To read just one
saved team, set `paths.herdr_session` to that team’s own `session.json`.

<details>
<summary><strong>OpenCode files and environment variables</strong></summary>

AgentUI reads the local SQLite database, including uncheckpointed writes,
and falls back to legacy JSON storage when no database exists. The
`opencode` path accepts a data directory or a database file. Relative
`OPENCODE_DB` names resolve inside the OpenCode data directory.

AgentUI reads JSON and JSONC from [global, project and managed settings](https://opencode.ai/docs/config/).
It also recognizes `OPENCODE_CONFIG`, `OPENCODE_CONFIG_DIR`,
`OPENCODE_CONFIG_CONTENT` and `OPENCODE_DISABLE_PROJECT_CONFIG`. It reads
literal model IDs and skips file and environment substitutions. It does
not load plugins or retrieve provider credentials.

</details>

<details>
<summary><strong>Terminal detection and missing data</strong></summary>

On Linux, AgentUI checks same-user processes for Herdr markers and Rex’s
[`REX_BLOCK`](https://www.superlogical.com/rex/docs/automate/cli#command-targets)
or [legacy `REX_SESSION`](https://www.superlogical.com/rex/changelog?platform=server).
It probes session locks without waiting and immediately closes the file
descriptor. Restricted process visibility can leave a dash in the terminal
column. Ambiguous matches can appear as separate rows with unknown counts.

AgentUI skips JSONL rows larger than 8 MiB. Agent updates can change file
formats. Press <kbd>?</kbd> to check for read errors.

</details>

## Development

AgentUI uses [Bubble Tea](https://github.com/charmbracelet/bubbletea) and
[Lip Gloss](https://github.com/charmbracelet/lipgloss). The standard build
sets `CGO_ENABLED=0`. The race detector requires a C compiler.

```sh
make                # Build the standalone binary
make dist           # Build all five downloads and SHA256SUMS in dist/release/
make test           # Run the Go tests
make check-macos    # Cross-compile for Apple Silicon and Intel
make check-windows  # Cross-compile for Windows x64 and ARM64
make check          # Run tests, cross-builds, go vet and the race detector
```

If you use mise without a default Go version, run `mise exec go@1.25 -- make`
or `mise exec go@1.25 -- make check`.

### Test Rex detection

Run this from the repository on any supported OS. It checks simulated Rex
and Herdr markers without requiring a Rex installation. Linux also runs a
test with simulated process files and overlapping Herdr pane numbers.

```sh
go test -count=1 -v -run Rex ./internal/hosts
```

For a live check, open a **Linux** Rex terminal and run `printenv REX_BLOCK`
to verify the pane has a marker. Start an interactive agent such as `codex`
there. While it stays open, run `./agentui` as the same user on the same
Linux host. Select the agent and press <kbd>Enter</kbd>. Look for `Rex` and
the last eight characters of the block ID, or `Herdr+Rex` and a Herdr pane
ID when both markers are present. Native macOS and Windows builds can run
the marker tests but lack Linux process discovery.

### Project layout

[`main.go`](main.go) handles command-line flags and connects the data
collector to the dashboard. Run `go run .` from the repository root.
Tests live alongside the code they cover.

| Package | What lives here |
| --- | --- |
| [`internal/config`](internal/config) | Embedded defaults, JSON validation and path resolution |
| [`internal/sources`](internal/sources) | Agent logs, SQLite readers, OpenCode settings and account reports |
| [`internal/hosts`](internal/hosts) | Terminal and session detection, including platform-specific file locks |
| [`internal/usage`](internal/usage) | Session data, token totals, quota freshness and chart calculations |
| [`internal/tui`](internal/tui) | Bubble Tea model, keyboard controls, dashboard views and styling |
| [`internal/pack`](internal/pack) | Release archives and checksums |

### Shipping a build

The [Platform checks workflow](.github/workflows/platforms.yml) runs tests,
builds the executable and renders a snapshot on Linux, macOS and Windows.
After those checks pass, it runs `make dist` and verifies the archives.

- **Preview a build** with **Actions → Platform checks → Run workflow**.
  The run’s **Artifacts** section lists each archive and the checksums separately.
- **Publish a release** by pushing a new version tag in the form `v1.2.3`.
  The workflow attaches the same verified files to a GitHub Release.
  Manual runs and ordinary branch pushes leave releases untouched.
