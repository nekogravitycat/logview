# logview

View Docker container logs on this machine and on any SSH host, and line up several containers on one timeline.

- **Zero deployment.** Remote hosts only need `sshd` and `docker`. logview runs your system `ssh`, so `~/.ssh/config`, `ProxyJump`, keys and `ssh-agent` just work.
- **One timeline.** Open any number of views (one container each), from different hosts, merged by the Docker engine's timestamps.
- **Clock correction.** Each host's Docker daemon clock is measured and corrected automatically, and you can add a manual offset per host or per view.
- **Per-view filters.** Minimum level, include/exclude strings or regexes, and noise presets. Plain-string filters run on the remote host to cut transfer.
- **Read-only and local.** Only `docker ps / logs / info / inspect` are ever run. The UI binds to `127.0.0.1` and loads nothing from the internet.

## Quick start

```sh
pnpm -C web install
pnpm -C web build        # builds web/dist, embedded into the binary
go build -o logview ./cmd/logview
./logview                # opens http://127.0.0.1:8765/
```

Prerequisites: an OpenSSH client (`ssh`) locally; `docker`, `grep` and `tail` on remote hosts. Authentication is non-interactive (`BatchMode=yes`): load your key into `ssh-agent` first.

Flags:

| Flag | Meaning |
| --- | --- |
| `--config <file>` | Extra config file (highest priority) |
| `--port <n>` | Port (default 8765; `0` picks a free one) |
| `--listen <addr>` | Listen address (default `127.0.0.1`; anything else prints a warning) |
| `--no-open` | Don't open a browser |
| `--dev-origin <url>` | Allow the Vite dev server's origin (development only) |
| `-v` | Debug logging (never includes log content) |

## Using it

1. Pick a **host** (from `~/.ssh/config`, plus `local`), then a **container**. Hosts are only contacted when you pick them.
2. **Add view** to place another container next to it. Columns share one time axis; drag the grip to reorder, drag the right edge to resize, or collapse a column from its `…` menu.
3. **Filters** (per view): level, include (AND/OR), exclude, field conditions (`field = / ≠ / contains / regex / exists`), view offset. A cloud icon means the condition runs on the remote host, and a laptop icon means it runs in the browser; hover the icon for the reason. Under **Parsing** you can change the level/message/time field names for one view, or turn off multi-line merging.
4. Each view uses the global time range unless you set its own (the "global range" chip). **earlier** loads older lines: the cut-off part of a truncated result, or one more range length back.
5. Stack traces (indented lines, `Caused by:`, `... N more`) are merged into the line before them and shown as `+N lines`. Double-click a line to expand it.
6. Click any **field value** (or type in the highlight box) to highlight matching lines in every view; `n` / `Shift+N` jumps between them. The funnel button next to the box turns the highlight into a condition on every view.
7. **Live** follows new lines in all views (or toggle per view). It reconnects automatically and backfills any gap.
8. **Export** (`e`) writes the visible timeline, or a shift-click selection, as text or JSON Lines.
9. The whole screen state is in the URL; copy it to share. **Workspaces** (`Ctrl+S`) save named setups as TOML files in `<user config dir>/logview/workspaces/`, which you can import, export and keep in version control. They hold hosts, containers and filters, never log content.

Press `?` in the app for keyboard shortcuts.

## Configuration

Everything is optional. Files are merged key by key; later sources win:

1. `<user config dir>/logview/config.toml` (`%APPDATA%` on Windows, `~/.config` elsewhere)
2. `./logview.toml`
3. `$LOGVIEW_CONFIG`
4. `--config <file>`

```toml
[server]
port = 8765
open_browser = true

[limits]
max_lines_per_view = 20000   # newest lines kept per query
max_line_bytes = 65536       # longer lines are truncated
query_timeout = "60s"
live_buffer_lines = 50000    # per view while Live is on

[timeline]
gap_threshold = "1s"         # show a gap marker above this
timezone = "local"           # local | utc

[hosts."build-01"]           # override hosts from ~/.ssh/config
alias = "build"
group = "internal"
order = 1
docker_cmd = "sudo docker"   # needs passwordless sudo

[hosts."old-box"]
hidden = true

[hosts."adhoc"]              # a host not in ~/.ssh/config
ssh = ["-p", "2222", "user@203.0.113.10"]

[parse]
level_keys   = ["level", "severity", "severityText", "lvl"]
message_keys = ["msg", "message", "body"]
time_keys    = ["time", "ts", "timestamp", "@timestamp", "t"]
strip_prefixes = ["attributes."]
multiline = true             # merge stack-trace lines into the line before
multiline_window = "100ms"   # max engine-time gap to the previous line
# multiline_continuation = '^\s+at '   # Go regexp; default: indented, "Caused by: ", "... N more"

[correlation]                # shown first and emphasised; click to highlight
keys = ["request_id", "trace_id"]

[[noise]]                    # one-click exclude presets
label = "health check"
exclude = ["GET /healthz", "GET /ping"]
```

## How it works

```
browser (Vue) ──REST/SSE──► logview (Go, 127.0.0.1) ──► ssh <host> -- sh -c '<quoted docker logs … | grep -v -F … | tail -n N>'
                                                     └─► docker … (local, no shell)
```

- Lines are ordered by the engine timestamp (`docker logs --timestamps`), shifted by the host's measured clock offset. The time a service prints itself is shown in the details pane but is never used for ordering.
- The clock offset is measured with `docker info` three times, keeping the sample with the lowest round-trip time. Its precision is about ±RTT/2.
- Filters other than plain strings (level, regex) are evaluated in the browser, so toggling them is instant and does not query again.
- Every argument sent to a remote shell is single-quoted, and the remote script stops when the SSH connection closes, so it leaves no `docker logs -f` behind. On Linux and macOS, SSH connections are multiplexed with `ControlMaster`.

## Development

```sh
go run ./cmd/logview --no-open --dev-origin http://localhost:5173   # API on :8765
pnpm -C web dev                                                     # UI on :5173, proxies /api
```

Tests:

```sh
go test ./...          # needs web/dist; otherwise add -tags noui
pnpm -C web test
pnpm -C web typecheck
```

`go build -tags noui` builds without the embedded frontend.

Notes:

- `pnpm dlx shadcn-vue add <component>` re-inserts a Google Fonts `@import` into `web/src/style.css`. Delete it: the build fails on purpose if any external resource is referenced.
- Layout: `cmd/logview` (entry), `internal/{runner,hosts,config,docker,parse,clock,store,api,apperr}`, `web/` (Vue 3 + shadcn-vue + Pinia + TanStack Virtual).

## License

MIT
