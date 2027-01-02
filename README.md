# tuidledo

[![build](https://github.com/sgruendel/tuidledo/actions/workflows/build.yaml/badge.svg)](https://github.com/sgruendel/tuidledo/actions/workflows/build.yaml)
[![Coverage](https://img.shields.io/badge/Coverage-94.3%25-brightgreen)](https://github.com/sgruendel/tuidledo/actions/workflows/build.yaml)

Go TUI client for [Toodledo](https://www.toodledo.com/), focused on a
[Master Your Now](https://www.michaellinenberger.com/AboutMYN.html) style task list.

## Status

Version 0.1 is focused on core MYN task management rather than full Toodledo
feature coverage. It supports:

- Toodledo API v3 OAuth login with a localhost callback
- MYN-style task filtering
- Toodledo contexts for separate work/private task lists
- Vim/lazygit-style navigation
- Task creation with MYN defaults
- Task completion
- Task deletion with confirmation
- Task details and editing for title, note, urgency, start date, due date,
  and context

Not currently supported: folders, goals, tags, subtasks, saved searches, full
repeat editing, file attachment management, or non-MYN list modes.

## Setup

Prebuilt release binaries can embed the shared Toodledo OAuth client credentials.
Locally, `state.json` stores only access tokens, refresh tokens, token expiry, and
the last selected context.

Optional UI settings live in `config.toml`. By default, MYN warnings use a maximum
of 5 Critical Now tasks and 20 Opportunity Now tasks per context.

Register an app with Toodledo and configure this redirect URI:

```text
http://127.0.0.1:8765/callback
```

Set your app credentials with either real environment variables or a local
`.env.local` file:

```sh
export TOODLEDO_CLIENT_ID="your-client-id"
export TOODLEDO_CLIENT_SECRET="your-client-secret"
```

```dotenv
TOODLEDO_CLIENT_ID=your-client-id
TOODLEDO_CLIENT_SECRET=your-client-secret
```

When present, `.env.local` is loaded on startup for local development only.
Existing environment variables still take precedence.

Run the TUI:

```sh
go run .
```

Or install it to `~/.local/bin`:

```sh
make install
```

The installed binary runs outside the repository, where `.env.local` is not
loaded, so `make build` and `make install` embed the credentials from your
environment or `.env.local`. Use `make install PREFIX=/usr/local` for another
location. `make uninstall` removes the binary and keeps `config.toml` and
`state.json`.

If you are running an official release binary, you do not need to set
`TOODLEDO_CLIENT_ID` or `TOODLEDO_CLIENT_SECRET` because those values are embedded
at build time by GitHub Actions.

Print the version:

```sh
tuidledo --version
```

Release builds can stamp the version with:

```sh
go build -ldflags "-X main.version=0.1.0" .
```

To build a distributable binary with embedded Toodledo credentials yourself:

```sh
go build -ldflags "-X main.version=0.1.0 -X main.clientID=$TOODLEDO_CLIENT_ID -X main.clientSecret=$TOODLEDO_CLIENT_SECRET" .
```

## Releases

The GitHub Actions workflow:

- checks formatting and that `go.mod` is tidy, runs race-enabled tests,
  `go vet`, and staticcheck, and builds on pushes and pull requests
- runs govulncheck with the latest Go release on pushes, pull requests, and
  weekly, so newly published vulnerabilities surface without a push
- uploads a coverage profile and function summary after successful test jobs
- updates the README coverage badge after successful pushes and manual runs on
  `main`, skipping results if `main` has advanced since testing
- builds downloadable archives for Linux x86_64, Windows x86_64, macOS x86_64,
  and macOS arm64 on tags like `v0.1.0`, using the latest Go release so the
  binaries include its standard library security fixes
- publishes a matching `.sha256` checksum file for each release archive

The badge job needs permission to push to `main`, including any branch rules.

To enable release builds, add these repository secrets:

- `TOODLEDO_CLIENT_ID`
- `TOODLEDO_CLIENT_SECRET`

Then create and push a version tag:

```sh
git tag v0.1.0
git push origin v0.1.0
```

That tag run uploads workflow artifacts and, once every platform has built,
publishes the packaged binaries plus their checksum files as GitHub release
assets.

On first launch, open the authorization URL shown in the TUI and approve access. Tokens
and the last selected context are stored in:

- Linux: `$XDG_STATE_HOME/tuidledo/state.json`, or `~/.local/state/tuidledo/state.json`
- macOS: `~/Library/Application Support/tuidledo/state.json`
- Windows: `%LOCALAPPDATA%\tuidledo\state.json`

If your session expires or Toodledo rejects the refresh token, press `r` on the
error screen to sign in again. Open the displayed URL and approve access; tuidledo
saves the new tokens and refreshes your task list. Your last selected context is
preserved. You can also press `a` on any error screen to sign in again manually.
For other errors, `r` retries the connection.
On the error screen, `esc` returns to the form or task view without resyncing,
and `?` opens help. Failed sign-in attempts show their cause, with setup guidance
for unavailable callback ports or rejected app credentials.

## MYN Filtering

The task list hides:

- completed tasks
- negative-priority tasks
- tasks with a future start date

Visible tasks are sorted by Toodledo priority first, then start date descending
within each urgency zone.

New tasks use the current context, medium urgency, and today's start date.

When you are viewing a single context, tuidledo shows a warning next to the
urgency label if the context exceeds the configured MYN limit for that mapped
Toodledo priority:

- Toodledo High priority (Critical Now): default max 5 tasks
- Toodledo Med priority (Opportunity Now): default max 20 tasks

Configure those limits in `config.toml`:

```toml
[myn]
critical_now_max_tasks = 5
opportunity_now_max_tasks = 20
top_label = "Top"
high_label = "Critical Now"
med_label = "Opportunity Now"
low_label = "Over the Horizon"
```

The urgency labels are optional. If omitted, tuidledo uses `Top`, `High`, `Med`,
and `Low` for the mapped Toodledo priorities.

Date pickers start the week on Sunday. To start on Monday (or any other day), add:

```toml
[ui]
week_start = "monday"
```

`config.toml` lives in your user config directory:

- Linux: `$XDG_CONFIG_HOME/tuidledo/config.toml`, or `~/.config/tuidledo/config.toml`
- macOS: `~/Library/Application Support/tuidledo/config.toml`
- Windows: `%AppData%\tuidledo\config.toml`

## Keybindings

- `j` / `k` or arrows: move selection
- `g` / `G`: jump to top/bottom
- `.` / `,`: jump to next/previous urgency zone
- `tab` / `shift+tab`: same as `.` / `,`
- `h` / `l`: collapse/expand active urgency zone
- `enter`: expand/collapse urgency header or open selected task details
- `[` / `]`: switch context
- `/`: search visible task titles
- `n`: create new task in the current context
- `d`: mark selected task done
- `D`: ask to delete selected task
- `e`: edit task from task details
- `enter`: show task details
- `r`: refresh from Toodledo
- `esc`: back or clear search
- `?`: help
- `q`: back, or quit from the task list
- `ctrl+c`: quit

In the edit form, `tab` / `shift+tab` switches between fields, `ctrl+s` saves,
and `esc` cancels. Urgency and context fields cycle with `[` / `]` or `enter`.
Date fields use `h` / `j` / `k` / `l`, `H` / `L` for months, `enter` to
select, and `x` to clear.

## Development

```sh
make test   # Tests and Go race detector; requires a C compiler
make check  # go vet, gofmt, go mod tidy, and staticcheck
make vuln   # govulncheck; needs network access
make build  # Static binary in bin/ with CGO disabled
```

## tmux Hyperlinks

Task notes use terminal hyperlinks for URLs. If links work directly in your
terminal but not inside tmux, enable passthrough in `~/.tmux.conf`:

```tmux
set -g allow-passthrough on
set -as terminal-features ',*:hyperlinks'
```

Restart tmux or reload the config after changing it.
