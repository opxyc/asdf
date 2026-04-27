# asdf

Linux desktop activity tracker and time logger. Monitors active windows, idle time, and application usage via DBus signals from a GNOME Shell extension. Stores sessions in SQLite. Exposes a WebSocket API for CLI and UI clients.

Go module name: `brush`

---

## What's Included

| Component | Path | Description |
|-----------|------|-------------|
| Daemon | `deamon/` | Core service: DBus listener, WebSocket server, SQLite storage |
| CLI client | `cmd/cli/` | Send start/stop/status commands to daemon |
| Systemd unit | `deploy/asdf-daemon.service` | User-level service definition |
| udev rule | `deploy/99-asdf-input.rules` | Grants daemon read access to `/dev/input/event*` |
| Install script | `tools/install.sh` | Installs daemon, CLI, service, and udev rule |

---

## Installation

```sh
chmod +x tools/install.sh && ./tools/install.sh
```

This builds and installs:
- `asdfd` → `~/.local/bin/asdfd` (daemon)
- `tracker-cli` → `~/.local/bin/tracker-cli` (CLI client)
- systemd user service (`asdf-daemon.service`)
- udev input ACL rule (`/etc/udev/rules.d/99-asdf-input.rules`)

**Prerequisites:**
- Go 1.25+
- GNOME Shell with `com.opxyc.asdf` extension loaded (provides `ActivityChanged` DBus signals)
- `setfacl` (for udev rule, part of `acl` package)

---

## Running the Daemon

### Manually

```sh
asdfd                        # Default port 8080
asdfd -port 9090             # Custom port
asdfd -debug                 # Verbose logging (prints evdev scores every second)
```

### Via systemd

```sh
systemctl --user enable --now asdf-daemon
systemctl --user status asdf-daemon
journalctl --user -u asdf-daemon -f
```

The daemon auto-starts tracking against the default project on launch. If an interrupted session is found in the database with a recent heartbeat (< 5 min old), it resumes. Stale sessions (heartbeat > 5 min) are closed.

---

## CLI Usage

### Start tracking

```sh
tracker-cli start --task "Task name"
tracker-cli start --task "Implement login" --project myproject
```

### Stop tracking

```sh
tracker-cli stop
```

### Check status

```sh
tracker-cli status
```

Output example:
```
[STATUS] Tracking: Implement login
[STATUS] Daemon Idle
```

All CLI commands connect to `ws://localhost:8080/ws`, send a JSON message, print the response, and exit.

---

## Generate a Report

The daemon binary includes a `report` subcommand. It reads `tracker.db` directly (no daemon needed).

```sh
asdfd report <dd-mm-yyyy> -o <output.csv>
```

**Example:**

```sh
asdfd report 27-04-2026 -o ~/reports/2026-04-27.csv
```

This:
1. Queries all sessions overlapping the given day (midnight to midnight, local timezone)
2. Queries all activity buckets starting within the day
3. Writes a CSV to the output path (creates directories as needed)
4. Prints a summary table to stdout with per-app active/idle/fake-active durations

**CSV columns:**
```
session_id, session_label, project_id, task_id, app, title, status, start, end, duration_seconds
```

**Timestamp format:** `2006-01-02 15:04:05` (24-hour local time)

---

## How It Works

### Architecture

```
GNOME Shell Extension
    ↓  DBus signal: com.opxyc.asdf.ActivityChanged(app, title, idleMs)
Daemon (asdfd)
    ├─ Coordinator          → session & bucket state machine
    ├─ evdev monitor        → fake-input detection
    ├─ Screen lock monitor  → DBus org.gnome.ScreenSaver.ActiveChanged
    └─ Heartbeat ticker     → every 30s, updates session.last_heartbeat
    ↓
SQLite: ~/.local/share/asdf/tracker.db
    ↑↓
WebSocket API: ws://localhost:8080/ws
    ↑
tracker-cli / Electron UI
```

### DBus Integration

The daemon listens on the **session bus** for two signals:

| Signal | Interface | Payload | Effect |
|--------|-----------|---------|--------|
| `ActivityChanged` | `com.opxyc.asdf` | `(app: string, title: string, idleMs: uint32)` | Evaluates state, opens/closes activity buckets |
| `ActiveChanged` | `org.gnome.ScreenSaver` | `(isLocked: bool)` | Closes current bucket on screen lock |

`ActivityChanged` is emitted by the companion GNOME Shell extension whenever the focused window changes or idle status changes.

### Session & Bucket Lifecycle

**Sessions** represent tracking periods (start → stop). A session is created when tracking starts and closed when stopped. A 30-second heartbeat updates `last_heartbeat` so interrupted sessions can be detected on restart.

**Activity buckets** are segments within a session, each representing continuous use of one app/title combination with one status. A new bucket is opened when any of these change: application, window title, or activity status. Buckets shorter than 1 second are discarded.

```
START
 └─ Session created (end_time = NULL)
     └─ Bucket opened (app=firefox, title="GitHub", status=ACTIVE)
         └─ User switches to VS Code
             └─ Bucket closed (duration saved)
             └─ New bucket opened (app=code, title="main.go", status=ACTIVE)
                 └─ User goes idle (10s)
                     └─ Bucket closed
                     └─ New bucket (status=IDLE)
STOP
 └─ Current bucket closed
 └─ Session closed (end_time = now)
```

### Activity Status

Each bucket has one of three statuses:

| Status | Condition |
|--------|-----------|
| `ACTIVE` | User is actively interacting, no fake input detected |
| `IDLE` | `idleMs >= 10000` (10+ seconds without input) |
| `FAKE_ACTIVE` | Synthetic input detected by evdev analysis |

### Title Deduplication

Window titles are cleaned (strip special characters, collapse whitespace) before comparison. Consecutive signals for the same app are deduplicated using:

1. Exact string match on cleaned titles
2. Strip trailing `●` marker and compare
3. Fuzzy match via `lithammer/fuzzysearch` (case-insensitive, allows skipped chars)

This prevents spurious bucket splits when a title has minor transient changes (e.g., editor dirty indicator toggling).

### Fake-Input Detection

The daemon reads raw kernel input events from all `/dev/input/event*` devices using a 30-second sliding window. Every second it scores keyboard and mouse patterns:

**Keyboard score (0–1):**
- **Timing regularity (60%):** Coefficient of variation of inter-key intervals. Low variation (robotic, uniform cadence) scores high.
- **Keycode diversity (40%):** Shannon entropy of pressed keys. Low entropy (same key repeated) scores high.

**Mouse score (0–1):**
- **Spatial confinement (40%):** Bounding-box area of cursor positions. Staying in a < 50×50 px area scores high.
- **Velocity uniformity (40%):** CV of per-sample speeds. Constant speed scores high.
- **Repeating pattern (20%):** Spatial drift between first and second half of window. Circular paths (low drift) score high.

**Final score:** `max(keyboardScore, mouseScore)`. If > 0.75, `isFake = true` and buckets are recorded as `FAKE_ACTIVE` instead of `ACTIVE`.

**Device access:** The udev rule grants ACL read permissions to the daemon user on each input device as it appears, so the daemon never runs as root.

---

## WebSocket API

**Endpoint:** `ws://localhost:8080/ws`

### Request format

```json
{
  "action": "START" | "STOP" | "STATUS",
  "payload": { ... }
}
```

### START

```json
{
  "action": "START",
  "payload": {
    "type": "TASK",
    "project_id": "default",
    "task_id": "optional-task-ref",
    "label": "My Task"
  }
}
```

`type` values: `GLOBAL`, `PROJECT`, `TASK`

### STOP

```json
{ "action": "STOP", "payload": null }
```

### STATUS

```json
{ "action": "STATUS", "payload": null }
```

### Response format

```json
{
  "type": "SUCCESS" | "ERROR" | "STATUS",
  "message": "..."
}
```

---

## Database Schema

**File:** `~/.local/share/asdf/tracker.db` (SQLite, auto-created)

**projects**
```sql
id TEXT PRIMARY KEY,
label TEXT
```

**sessions**
```sql
id TEXT PRIMARY KEY,              -- sess_<unix_timestamp>
type TEXT,                        -- GLOBAL | PROJECT | TASK
project_id TEXT,
task_id TEXT,
label TEXT,
start_time DATETIME,
end_time DATETIME,                -- NULL while active
last_heartbeat DATETIME
```

**activity_buckets**
```sql
id INTEGER PRIMARY KEY AUTOINCREMENT,
session_id TEXT,
app TEXT,
title TEXT,
status TEXT,                      -- ACTIVE | IDLE | FAKE_ACTIVE
start DATETIME,
end DATETIME,
duration REAL                     -- seconds
```

A default project (`id="default"`, `label="Default project"`) is created automatically on first run.

---

## Building from Source

```sh
go build ./deamon      # builds asdfd
go build ./cmd/cli     # builds tracker-cli
```

---

## Configuration

| Flag | Default | Description |
|------|---------|-------------|
| `-port` | `8080` | WebSocket server port |
| `-debug` | off | Print evdev scores and event counts every second |

| Env var | Default | Description |
|---------|---------|-------------|
| `XDG_DATA_HOME` | `~/.local/share` | Override data directory |

Hard-coded constants (in source):

| Constant | Value | Meaning |
|----------|-------|---------|
| `evdevWindowMs` | 30,000 ms | Sliding window for input analysis |
| `fakeThreshold` | 0.75 | Fake-input score cutoff |
| Idle threshold | 10,000 ms | idleMs >= this → IDLE status |
| Heartbeat interval | 30 s | Session keepalive frequency |
| evdev scan interval | 5 s | Re-scan for new input devices |
| Session recovery timeout | 5 min | Max heartbeat age before session is considered stale |
