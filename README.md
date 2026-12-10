# portdx

Find and free TCP/UDP ports — across Linux and macOS — without the
`lsof | grep | awk | kill` dance.

## Install

macOS:

```sh
brew install devinatencio/tap/portdx
```

Optional GeoIP data:

```sh
portdx-download-geoip
# or skip the large city database:
portdx-download-geoip --no-city
```

Linux: use the `.deb`, `.rpm`, or tarball from
[Linux packages](#linux-packages), or build from source below.

## Quick start

```console
$ portdx 3000
PORT  PROTO  ADDRESS       STATE   PID    USER  PROCESS                AGE
3000  tcp    0.0.0.0:3000  LISTEN  48213  dev   node .../vite --port  2h14m

$ portdx 3000 --kill --timeout 5
Found 1 listener(s) on :3000
  PID 48213  dev  node .../vite --port 3000
Send SIGTERM? [y/N] y
Port released.

$ portdx --connections --report
$ portdx -tc          # TUI: connections pane visible, listeners focused
$ portdx -to          # TUI: outbound-only connections
$ portdx -g           # TUI: process → listener → peer topology
$ portdx --connections --watch
$ portdx 3000 --json | jq -r '.bindings[0].pid'
48213
```

### Lig autocomplete

portdx ships a [Lig](https://github.com/KevenGoncalves/lig)/Fig spec with all
options and value suggestions. Homebrew installs it at:

```text
$(brew --prefix)/share/portdx/lig/portdx.toml
```

Link it into Lig’s user specs and reload:

```sh
specs="$(lig specs path | awk -F': ' '/^user specs: /{print $2}')"
ln -sf "$(brew --prefix)/share/portdx/lig/portdx.toml" "$specs/portdx.toml"
lig specs clear-cache
```

Linux packages install the same file at
`/usr/share/portdx/lig/portdx.toml`. From a source checkout, use
`completions/portdx.toml`.

Without a spec, Lig falls back to parsing `portdx --help`, which can miss
options or use a cached help page. `lig complete "portdx --"` shows what Lig
currently knows. The spec also teaches Lig the `-tc` and `-to` shortcuts, so
typing `portdx -t` suggests both. Lig considers a complete flag finished;
add a space (`portdx -tc `) to see the options that follow it.

## Status

- **Linux:** native backend. Enumerates sockets with netlink `SOCK_DIAG`
  (the same mechanism `ss` uses), falling back to `/proc/net/...` if netlink is
  unavailable. Owners are resolved by walking `/proc/*/fd`. Pure Go, no
  shelling out.
- **macOS:** `lsof` backend for now. It produces the same normalized model so
  it can be replaced by a sysctl/libproc implementation later.
- **Kill, wait, and bind checks** work on both.

## Build

```sh
go build -o portdx ./cmd/portdx
go test ./...
```

Requires Go 1.26+ (Bubble Tea v2).

The core socket backends are pure Go. GeoIP is optional and uses a pure-Go
MMDB reader; the interactive TUI uses Bubble Tea v2 for input decoding,
alternate screen, and terminal restore. Layout and rendering are local (no Lip
Gloss or Bubbles).

## Homebrew

The tap builds from the GitHub tag archive and installs `portdx`, the man page,
and `portdx-download-geoip`. Use
`brew install --HEAD devinatencio/tap/portdx` for the latest `main`.

## Linux packages

Build static `.deb`, `.rpm`, and `.tar.gz` artifacts for amd64 and arm64:

```sh
./scripts/package-linux.sh
```

Outputs in `dist/`:

- `portdx_0.9.30_amd64.deb`, `portdx_0.9.30_arm64.deb`
- `portdx-0.9.30-1.x86_64.rpm`, `portdx-0.9.30-1.aarch64.rpm`
- `portdx_0.9.30_linux_amd64.tar.gz`, `portdx_0.9.30_linux_arm64.tar.gz`
- `portdx.1.gz` (man page, also installed by the packages)
- `checksums.txt`

The packages also install `portdx-download-geoip` for optional GeoIP data.

Install the RPM on AlmaLinux/RHEL/Fedora:

```sh
sudo dnf install ./portdx-0.9.30-1.x86_64.rpm
portdx --version
man portdx
```

Local RPMs are unsigned; if `dnf` enforces GPG checks, use
`sudo dnf install --nogpgcheck ./portdx-0.9.30-1.x86_64.rpm`.

Install the Debian package:

```sh
sudo apt install ./portdx_0.9.30_amd64.deb
portdx --version
man portdx
```

Or use the tarball (works on any Linux distro):

```sh
tar xzf portdx_0.9.30_linux_amd64.tar.gz
sudo install -m 0755 portdx_0.9.30_linux_amd64/portdx /usr/local/bin/portdx
sudo install -m 0755 portdx_0.9.30_linux_amd64/portdx-download-geoip /usr/local/bin/portdx-download-geoip
sudo install -Dm644 portdx_0.9.30_linux_amd64/portdx.1 /usr/local/share/man/man1/portdx.1
man portdx
```

The packages install `/usr/bin/portdx`, `/usr/bin/portdx-download-geoip`,
`/usr/share/man/man1/portdx.1.gz`, the README under
`/usr/share/doc/portdx/`, and the MIT license. RPMs are built
with `nfpm`; Debian packages require `dpkg-deb`. Override `VERSION`, `RELEASE`,
`MAINTAINER`, `HOMEPAGE`, or `ARCHES` in the environment to change the build.

## Usage

```
portdx [PORT...] [flags]
portdx                 # all listening sockets
portdx --all [flags]
```

With no ports, `portdx` and read-only modes such as `portdx --connections` and
`portdx --report` default to all ports. Action flags (`--kill`, `--dry-run`,
`--wait-free`, `--wait-open`, `--check`) still require an explicit port.

Ports accept `3000`, `:3000`, ranges (`8080-8090`), and lists
(`3000,8080,5432`).

| Flag | Meaning |
|---|---|
| `-a, --all` | all listening sockets (default with no ports) |
| `-u, --udp` | include UDP |
| `-l, --long` | detailed output (command, cwd, start time, parent) |
| `-c, --connections` | show remote peers for established/close_wait/time_wait sockets |
| `--report` | grouped human report: listeners, connections, and external peers |
| `--watch` | refresh a compact, height-aware report continuously (implies `--report`) |
| `--full` | with `--watch`, print the full report instead of the compact view |
| `--rdns` | reverse-DNS lookup for remote peers (cached, opt-in) |
| `--json` | machine-readable output, schema version 1 |
| `--porcelain` | owner PIDs only, one per line |
| `--quiet` | no output; exit code only |
| `-k, --kill` | terminate the listener(s) |
| `--force` | skip confirmation and system-process refusal |
| `--dry-run` | show what would be killed, send nothing |
| `--tree` | signal the whole process group |
| `--signal=NAME` | first signal (default `TERM`) |
| `--timeout=5s` | grace before `SIGKILL`, or wait timeout |
| `--wait-free` | block until the port has no listener |
| `--wait-open` | block until a listener appears |
| `--check` | attempt to bind the port |
| `-t, --tui` | interactive full-screen view (Linux/macOS) |
| `-g, --graph` | start the TUI in topology view (implies `--tui`) |
| `-o, --outbound` | start the TUI in outbound-only view (implies `--tui`) |
| `--refresh=1s` | TUI/watch refresh interval (0 disables TUI; `--watch` requires >0) |
| `--color=WHEN` | `auto` (TTY only), `always`, or `never` |
| `--no-color` | disable color (same as `--color=never`) |
| `--backend=NAME` | `netlink` or `proc` (Linux), `lsof` (macOS) |
| `--geo` | enable GeoIP when databases are found (default: auto) |
| `--no-geo` | disable GeoIP |
| `--geoip-dir=DIR` | GeoIP MMDB directory (or `PORTDX_GEOIP_DIR`) |
| `--config=PATH` | JSON configuration file |
| `--debug` | backend and GeoIP diagnostics |

The table is colorized only when stdout is a terminal. `--color=always` forces
color for screenshots or CI logs, and `--color=never` (or `--no-color`) turns
it off. `NO_COLOR` and `TERM=dumb` are respected. JSON, porcelain, and quiet
output never contain escape sequences. Color is semantic: green `LISTEN`,
neutral `ESTABLISHED`, cyan external remote peers, yellow attention
(`CLOSE_WAIT`, LAN, hidden owners, forwarders), dim local ports,
draining/loopback/secondary fields, and red `CLOSE`/errors.

With `--connections`, listener rows are listed first, then non-listening
sockets grouped by local port, state, and remote peer. That keeps the CLI view
oriented the same way as the TUI: what is listening first, what it is talking
to second. Connection rows deliberately omit `AGE`: the kernel does not expose
when a socket was accepted, and the owning process's age would describe the
daemon, not the connection. In the TUI, connection panes show `SEEN` — how long
the current portdx session has observed that endpoint.

`--report` is the grouped human view: a `LISTENERS` section with connection
counts and remote-scope breakdowns, a `CONNECTIONS` section, and an
`EXTERNAL PEERS` summary with service names and apps. It implies connection
data even without `-c`, obeys `--color`/`--no-color`, and cannot be combined
with `--json`, `--porcelain`, `--long`, or action flags. The default table and
machine-readable formats are unchanged.

```console
$ portdx --all --report
portdx  all ports  report
6 listeners · 34 connections · 4 external peers

LISTENERS  (6)
  ●  :22      tcp    sshd                  root       0 conns
  ●  :443     tcp    haproxy               root      27 conns   external 18 · LAN 6 · loopback 3
  ●  :3000    tcp    node                  dev        4 conns   loopback 4

CONNECTIONS  (34)
  ●  :22      tcp    ESTABLISHED   172.56.87.170:35002   sshd

EXTERNAL PEERS  (4)
  ↗  104.154.127.247:443   https   4 conns   Spotify, Studio by Spotify Labs
```

Use `--watch` for a refreshing, height-aware dashboard. It implies `--report`,
requires a terminal, and uses `--refresh` for the interval. The watch view keeps
the header and counts visible, shows every row that fits, and only folds
`TIME_WAIT` into a summary when the screen is actually full. On terminals 150+
columns wide, listeners stay full-width and connections and external peers are
shown side by side; narrower terminals use one column. Each section is capped to
the remaining height so a busy host cannot push the top off the screen. Press
`Ctrl+C` to stop. Use `--full` for the complete report, or `--tui` to explore
every row interactively. Reverse-DNS results are cached across refreshes.

### Scripting

```sh
# exit code only
portdx 3000 --quiet && echo "in use" || echo "free"

# first owner PID
portdx 3000 --porcelain | head -1

# wait for a server to come up
portdx 3000 --wait-open --timeout 60 && curl -sf localhost:3000/health

# reclaim a dev port
portdx 3000 --kill --force --timeout 3 || true
```

Exit codes: `0` found/success, `1` not found/still busy, `2` usage error,
`3` permission denied, `4` refused to kill.

## Interactive TUI

`portdx -t` / `portdx --tui` opens a full-screen view on Linux and macOS. It
refreshes every second; use `--refresh 2s` to change that or `--refresh 0` to
refresh manually. `portdx -g` starts in the process/peer topology view; `T`
toggles it at any time. Short flags combine: `portdx -tc` opens the TUI with
the connections pane visible, and `portdx -to` opens the outbound-only view.

```text
portdx  all ports                      12 listener(s)  updated 0s
  PORT   PROTO ADDRESS                STATE      PID     PROCESS
> 2432   tcp   127.0.0.1:2432         LISTEN     22913   /Users/dev/...
  5000   tcp   [::]:5000              LISTEN     927     /System/...
  7000   tcp   [::]:7000              LISTEN     927     /System/...
...
j/k move  r refresh  / filter  x kill  enter details  ? help  q quit
```

After two refresh samples, the header also shows machine-wide throughput:

```text
14 listener(s) · host ↓ 1.3 Mb/s ▁▂▃▅▇▆  ↑ 128 Kb/s ▁▂▁▂▃▂
```

Download is cyan, upload is magenta. After three samples, each direction gets
a 10-sample sparkline scaled to the current window. The numeric values remain
authoritative. Loopback is excluded. On a host with bridges, VPNs, or containers,
the total can include overlapping interfaces, so this is an approximate
host-wide rate, not a per-connection or per-app rate.

On macOS, press `B` for the **process bandwidth** page. It samples `nettop`
cumulative per-process byte counters and shows current RX/TX rates plus totals.
The default list is stable, sorted by lifetime bytes. A cyan `●` marks live
traffic; a dim `○` marks historical-only traffic. `s` cycles sorting between
total, live, name, and age. `a` toggles between processes with traffic and all
processes. `AGE` shows process age when known. This is per process, not per
connection: app helpers appear as separate rows. On Linux the page and key are
unavailable.

Press `T`, or start with `-g`, for the **topology view**: apps with listeners
come first, followed by client-only apps. Each app expands into its listeners
and remote peers:

```text
● Firefox                        pid 92766      36 conns
  ├─ :443     tcp   LISTEN   27 conns   external 18 · LAN 6
  ├─ → 151.101.1.91:443              ×3     US · Fastly, Inc.
  └─ → 140.82.112.26:443             ×1     US · GitHub, Inc.
```

`j/k` scrolls, `T` or `Esc` returns to the table, and `r` refreshes. GeoIP
country and network owner appear on peer rows when available.

| Key | Action |
|---|---|
| `j`/`k`, arrows | move selection |
| `tab` | switch panes (wide terminals) |
| `g`/`G` | jump to top/bottom |
| `/` | filter the active pane by port, command, user, address, peer, or note |
| `Enter` | open the details popup for the selected row |
| `x`, then `y` | kill the selected listener (confirms first) |
| `r` | refresh now |
| `c` | toggle the connections pane |
| `A` | toggle app/port scope (app is the default for connections) |
| `O` | outbound-only view (client-side sockets) |
| `D` | toggle reverse-DNS names for remote peers |
| `u` | toggle UDP sockets (or start with `--udp`) |
| `B` | per-process bandwidth page (macOS only) |
| `T` | topology view: apps → listeners → peers |
| `E` | external endpoint summary (unique IP:port + service) |
| `z` | zoom the focused pane to full width / split again |
| `C` | all connections across every listener (toggle) |
| `p` | pause or resume live refresh |
| `?` | help |
| `q` / ctrl-c | quit |

The table is responsive: user, age (or connection `SEEN`), and notes columns
appear as the terminal widens. Only listening sockets can be killed from the TUI, and a forwarder is
labeled as such in the confirmation. The TUI uses Bubble Tea v2 for input and
terminal lifecycle, with a small local renderer and theme (no Lip Gloss or
Bubbles).

The **connections view** (`c`, or start with `--connections`) shows one row per
non-listening socket with `LOCAL` and `REMOTE` columns, including
`ESTABLISHED`, `CLOSE_WAIT`, and `TIME_WAIT`. Connection rows show `SEEN` after
`STATE`: the time since this portdx session first observed that endpoint. `SEEN`
is session-relative and resets when portdx restarts; it is not the kernel
connection age. Listener rows show a `CONNS` count and `close_wait`/`time_wait`
notes; their `AGE` column is the owning process's uptime. Press `p` to freeze
live refresh while you read; `r` still refreshes once while paused.

On terminals **100+ columns wide**, `--connections` / `c` opens the two-pane
inspector: listeners with their `CONNS` count on the left, and the selected
app's sockets on the right. It starts in **app scope**, so helper and outbound
connections are included by default; the right header shows both counts, e.g.
`(3 local · 25 app)`. `A` switches to **port scope** (only connections to the
selected listener). `tab` switches panes, `z` zooms the focused pane to full
width, and `C` toggles the **all connections** view across every listener.
Narrower terminals fall back to the single-pane listeners/connections views;
`C` and `z` still work where they make sense. Wide terminals expand `LOCAL` and
`REMOTE` to fit full IPv6 `addr:port` values; the address columns truncate
evenly only when the terminal cannot fit both.

`C` already includes **every non-listening socket from every process**, helper
processes included, and groups rows by app (external → LAN → loopback inside
each app). `A` is only needed in the two-pane inspector; `C` is already
app-wide.

The inspector starts app-scoped because internet traffic usually leaves from
ephemeral local ports owned by the app's helper processes, so it is not a
connection *to* the listener. Press `A` for the strict “who is connected to
this port” view.

In app scope the left pane adds an `APP` column next to `CONNS`: `CONNS` is
connections to that port, `APP` is the app-wide total including helper
processes. Connections are ordered external → LAN → loopback, with external
peers cyan, LAN peers yellow, and loopback peers dim. When GeoIP databases are
loaded, the app-scoped inspector adds a `GEO` column between `REMOTE` and
`STATE`, showing country and network owner (or `-` for private peers).

Press `O` for the **outbound-only view**: client-side sockets with a remote peer
whose local port has no listener. Accepted/inbound sockets and draining
`TIME_WAIT`/`CLOSE` sockets are excluded. Rows are ordered
external → LAN → loopback globally, with apps grouped inside each scope, so
Spotify/Studio internet peers are at the top. This is the fastest answer to
“what is this machine talking to?” `O` again returns to all connections; `c`
goes back to listeners.

The status line reports how many client-only processes are hidden from the
selected-listener inspector and points at `O` outbound / `C` all. `u` toggles
UDP sockets at runtime; the header shows `(udp)` while they are included.

Press `E` for the **external endpoint summary**: unique `IP:port` rows with a
service name (`443 https`, `53 domain`), connection count, and the apps using
them. It is sorted by connection count, filtered with `/`, and `Enter` drills
into the outbound connections for that endpoint. `E` or `Esc` returns to the
summary at the same filter, selected endpoint, and scroll position.

Reverse DNS is opt-in: `--rdns` at startup, or press `D` in the TUI. It runs in
the background with a short timeout, so it never blocks refresh. Results are
cached per IP for the TUI session, including negative results, so a peer is
looked up once. `LOCAL`/`REMOTE` stay primary: when a PTR exists the remote
column shows `hostname:port`, while `Enter` details show both the name and the
address. PTR records are controlled by the remote network and are shown as
informational, never as trusted identity. Loopback peers are not queried.
`--rdns` adds a `HOST` column to the CLI table and `remote_host` to JSON.

### GeoIP

GeoIP is optional. If no databases are found, portdx starts normally and
silently skips enrichment. If DB-IP Lite or GeoLite2 `.mmdb` files are present,
remote IPs get country, city, and ASN data in `--long`, `--json`, table notes,
and the TUI details view.

Download the free DB-IP Lite files from a Homebrew or package install:

```sh
portdx-download-geoip
# or skip the large city database:
portdx-download-geoip --no-city
```

From a source checkout:

```sh
./scripts/download-geoip.sh
./scripts/download-geoip.sh --no-city
```

The default directory is:

```text
Linux:  ~/.local/share/portdx/geoip
macOS:  ~/Library/Application Support/portdx/geoip
```

Or point portdx at an existing directory:

```sh
portdx --connections --geoip-dir /var/lib/GeoIP
PORTDX_GEOIP_DIR=/var/lib/GeoIP portdx --connections
```

Configuration file:

```text
Linux:  ~/.config/portdx/config.json
macOS:  ~/Library/Application Support/portdx/config.json
```

```json
{
  "geoip": {
    "enabled": true,
    "dir": "~/.local/share/portdx/geoip"
  }
}
```

Use `"geoip": false` to disable it, or `"geoip": true` for auto-detection.
`--no-geo` overrides the config for one run; `--geo` forces it on. If explicit
paths are needed:

```json
{
  "geoip": {
    "country": "/var/lib/GeoIP/dbip-country-lite-2026-12.mmdb",
    "city": "/var/lib/GeoIP/dbip-city-lite-2026-12.mmdb",
    "asn": "/var/lib/GeoIP/dbip-asn-lite-2026-12.mmdb"
  }
}
```

Search paths without a configured directory:

```text
PORTDX_GEOIP_DIR
~/.local/share/portdx/geoip
~/.config/portdx/geoip
~/Library/Application Support/portdx/geoip
/opt/homebrew/var/portdx/geoip
/usr/local/var/portdx/geoip
/usr/share/portdx/geoip
/var/lib/portdx/geoip
/usr/share/GeoIP
/var/lib/GeoIP
```

DB-IP Lite is licensed under CC BY 4.0; attribution: https://db-ip.com.
portdx does not bundle the databases.

Tables show a short `PROCESS` name (`Studio by Spotify Labs`, `rapportd`) instead
of a full path. In the two-pane inspector, the selected service's complete
command line is shown on the line under its short name (wrapped to two lines).
The full, fully wrapped command is also available via `--long`, the TUI details
panel (`Enter`), and JSON (`cmd`, with the short form in `name`).

The inspector also shows a `peers` summary (connections grouped by remote IP)
and churn as `+new/-closed` since the last refresh. Churn is per selected
listener in the inspector and global in the all-connections view; peers follow
the current filter.

## How it works

```
cmd/portdx         CLI: parse, dispatch, TUI entry, kill/wait/check
internal/model     platform-neutral Socket/Process/Binding
internal/resolve   OS dispatcher
internal/linux     netlink + /proc socket tables, fd scan, process metadata
internal/darwin    lsof parser, ps metadata
internal/group     dual-stack, SO_REUSEPORT, shared-socket grouping
internal/hint      docker-proxy/container forwarder hints
internal/netrate    host interface byte counters and transfer rates
internal/nettop     macOS per-process network counters for the bandwidth page
internal/rdns      timeout-bounded PTR lookups with a per-session cache
internal/terminate shared kill pipeline (CLI + TUI)
internal/tui       Bubble Tea v2 model + local renderer
internal/output    table, long, JSON, porcelain
```

The Linux path is the interesting one:

1. Enumerate sockets with netlink `SOCK_DIAG` (`SOCK_DIAG_BY_FAMILY` →
   `inet_diag_msg`). This is one kernel dump per family/protocol and is what
   `ss` uses. `--backend=proc` (or an automatic fallback) instead parses
   `/proc/net/{tcp,tcp6,udp,udp6}`, where addresses are little-endian hex and
   the inode field is the join key.
2. Walk `/proc/<pid>/fd/*` and resolve `socket:[<inode>]` symlinks to find the
   owning PIDs. The kernel has no direct socket→PID map; this is what `ss` and
   `lsof` do too.
3. Read `/proc/<pid>/{cmdline,status,stat}` for command, user, and start time.
   `/proc` times are in `USER_HZ`, fixed at 100.

TIME_WAIT sockets have inode `0` and therefore no owner. That is why a port can
be "in use" while nothing is listening.

### Hidden owners on Linux

The socket→PID join reads `/proc/<pid>/fd`. Non-root users cannot read other
users' fd tables, so root-owned listeners such as `sshd` on `:22` or `nginx` on
`:80` appear as `<hidden>` even though the socket is visible. portdx still
reports the socket's owning user (for example `root`) and adds a `run as root`
note. Run with `sudo` to resolve the PID, or use `--json` and check
`hidden_user` / `hidden_denied`. This is a kernel permission boundary, not a
backend failure.

## Reading the output

The `NOTES` column collapses patterns that raw socket tables expose as noise:

| Note | Meaning |
|---|---|
| `reuseport xN` | N sockets share one endpoint via `SO_REUSEPORT` (often prefork workers). `--kill` signals every owner. |
| `dual-stack` | An IPv4 `0.0.0.0` and an IPv6 `::` wildcard listener on the same port were collapsed into one row (shown as `[::]`). |
| `shared socket (fork)` | One socket inode is held by several PIDs (fork/prefork). Killing one PID will not free the port; `--tree` or killing all owners will. |
| `forwarded by ...` | The owner is a host-side forwarder (`docker-proxy`, `rootlessport`, `rootlesskit`, `kubectl port-forward`, Docker Desktop, SSH). The real listener runs inside a container, VM, cluster, or remote host; killing the forwarder does not stop the workload. |
| `close_wait N` / `time_wait N` | Listener connection counts. CLOSE_WAIT usually means the application is not closing accepted sockets; TIME_WAIT is normal draining. |
| `owner hidden (user)` | The socket is visible but `/proc` would not reveal its PID; usually another user's process. The user is the socket UID owner. Run as root to resolve it. |

Non-listen sockets are never grouped: two established connections on the same
local port are distinct connections, not a reusable listener. The same fields
are exposed in JSON as `reuse_port`, `dual_stack`, `group_size`, and `notes`,
plus `active_connections`, `close_wait`, and `time_wait` on listeners, and
`remote_host` when `--rdns` resolved a PTR. The process is exported as both
`name` (short) and `cmd` (full). `started_at` and `age_seconds` describe the
owning process, not the connection.

On macOS the `lsof` backend has no socket inode, so it cannot distinguish two
fds for one socket from two `SO_REUSEPORT` sockets in the same process. Grouping
still works across processes (the common prefork case). Linux uses netlink
inodes and reports both cases precisely.

Forwarder hints come from the owner's command line. For example, a Docker
userland proxy is rendered as `forwarded by docker-proxy to 172.17.0.2:80`
(with the container target parsed from `-container-ip`/`-container-port`).
`--kill` lists the hint and warns that stopping the proxy will not stop the
workload inside the container.

## Roadmap

- [x] Normalized model, CLI, table/JSON/porcelain output
- [x] Linux netlink `SOCK_DIAG` backend + `/proc` fallback
- [x] Linux `/proc` backend (parser + fd scan)
- [x] macOS `lsof` backend
- [x] Kill with grace period, PID-reuse guard, process groups
- [x] `--wait-free`, `--wait-open`, `--check`
- [x] SO_REUSEPORT grouping and shared-socket warnings
- [x] Dual-stack wildcard collapse
- [x] Docker/proxy and container forwarder hints
- [ ] Native macOS sysctl/libproc backend
- [ ] Windows `iphlpapi` backend
- [x] Interactive TUI (Linux/macOS)
- [x] Two-pane service inspector (live connections per listener)
- [x] App scope for outbound/internet peers
- [x] Outbound-only view
- [x] External endpoint summary (IP:port + service)
- [x] Connection churn/aggregation (new/closed rates, top remote peers)
- [x] Optional reverse DNS with per-session caching
- [x] Host network throughput in the TUI header
- [x] macOS per-process bandwidth page (nettop)
- [x] Linux `.deb` / `.rpm` packaging
- [ ] Cross-platform release packaging (GoReleaser, Homebrew, Scoop)

## License

MIT. See `LICENSE`.
