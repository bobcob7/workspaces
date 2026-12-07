# 0094. `ws` state may move from files to one embedded database, SQLite in WAL mode through a CGO-free driver, reached by every process directly; not in this build

- Status: Proposed
- Date: 2026-12-06
- Related: [0093](0093-agent-sessions.md) (D11: the session record goes
  behind a store interface first), [0023](0023-shell-session-keeps-creation-lock.md)
  and [0027](0027-respawn-lock-and-record-versions.md) (the session
  record), [0068](0068-ws-daemon.md) (the `ws` daemon),
  [0039](0039-ws-review-command.md) and [0088](0088-wiki.md) (where
  SQLite was turned down before)

## Context

### Problem

`ws` keeps its state in many small files under `CONFIG_DIR`: per
workspace a `workspace.toml`, a `session` record, a `lock`, a `trust`
file, runner files (`run.toml`, `status.json`, `transcript.jsonl`, …),
`machine/` records, loop records, artifacts, wiki links and more
([state](../state.md)). ADR 0093 adds more (`inflight.json`, the v3
session record's fields). The owner asked in the review of PR #171
whether an embedded database such as bbolt would be a better home.

Should `ws` move its state into an embedded database, which one, and how
would it get there?

### What a solution needs

1. **Every `ws` process can read and write state.** `ws` is many
   short-lived CLI processes (`ws list`, `ws machine wait`,
   `ws machine result`, the desktop's calls) beside one long-lived daemon,
   and today none of them needs the daemon to read state.
2. **Crash-safe writes**, at least as safe as today's temp file and
   rename.
3. **Pure Go, no CGO**: `ws` cross-builds for Linux, macOS and Windows.
4. **Migration without loss**, and a way back for one release.
5. **Small change to callers**: the store interfaces of ADR 0093 D11 are
   the seam.

### Relevant facts

- A live `CONFIG_DIR` on the ws-online pod held 548 files under `state/`
  for 10 workspaces, each with `workspace.toml`, `session` and `lock`, 8
  with `trust`[^measured].
- 26 non-test Go files in `internal/` call `internal/lockfile` (advisory
  `flock`) to serialize writers across processes[^measured].
- The desktop (Rust) reads runner files under `state/` directly
  (`ws_state_dir` in `desktop/src-tauri/src/commands.rs`) besides calling
  the `ws` CLI[^measured].
- bbolt: "Bolt obtains a file lock on the data file so multiple processes
  cannot open the same database at the same time. Opening an already
  open Bolt database will cause it to hang until the other process closes
  it."[^bbolt] Read-only opens share a lock, but "it will block any
  processes from opening the database in read-write mode."[^bbolt]
- SQLite WAL: "readers do not block writers and a writer does not block
  readers", but "there can only be one writer at a time", and "All
  processes using a database must be on the same host computer; WAL does
  not work over a network filesystem."[^wal]
- `modernc.org/sqlite` is "a sql/database driver using a CGo-free port of
  the C SQLite3 library", built for linux, darwin and windows on amd64
  and arm64 among others[^modernc].
- `go.mod` has neither bbolt nor a SQLite driver; ADRs 0039 and 0088
  turned SQLite down for reviews and the wiki because nothing needed
  cross-record queries and files are what people and git edit.

## Decision

We recommend, for a later build and not this one:

1. **Keep files now.** ADR 0093 puts the session record behind a store
   interface with a file-backed implementation (D11). Other records get
   the same treatment as they are touched, so a database can replace the
   implementations one record kind at a time.
2. **If and when state moves, use SQLite in WAL mode through
   `modernc.org/sqlite`**, one file `CONFIG_DIR/state.db`, opened by every
   `ws` process directly: `journal_mode=WAL`, `synchronous=NORMAL`,
   `busy_timeout` of a few seconds, short write transactions. Concurrent
   CLI processes and the daemon then share it the way they share files
   today, without routing through the daemon.
3. **Not bbolt.** Its single-process file lock means only one process can
   have the database open for writing, and a read-only open still blocks
   a writer. With many short-lived CLI processes beside a long-lived
   daemon, the daemon would have to own the file and every read and write
   would go through the daemon's socket. That makes the daemon mandatory
   for `ws list`, `ws machine result` and the rest, which today work
   without it.
4. **What stays files:** append-only logs and blobs (`transcript.jsonl`,
   `stream.jsonl`, `runner.log`, reports, artifact revisions, wiki
   pages), and anything another program reads directly (Claude Code's
   config overlay, the desktop's runner files until it reads them
   through `ws`). The database holds records: workspace, session, run
   and status, `machine/` records, loops and their history, links.
5. **Migration:** a schema `version` table; `ws` imports the files of a
   record kind into the database the first time it opens `state.db`
   under the respawn lock, leaves the files in place renamed with a
   `.migrated` suffix for one release, and writes both for that release
   so a downgrade still reads its files. A later release stops writing
   files and removes the `.migrated` copies. `ws` refuses a `state.db`
   whose schema version is newer than it knows, as it does for record
   versions today (ADR 0027).

### Why this option

1. Every process keeps direct access (SQLite's locking is per
   transaction, not per open); bbolt fails this criterion.
2. Transactions are at least as safe as temp file and rename, and
   several records change atomically together.
3. Pure Go. Weak: a large transpiled dependency and a bigger binary
   (not measured here).
4. Import plus dual writes for one release gives a way back.
5. The store interfaces mean callers don't change. Weak: the desktop
   reads some files directly and would need to move to the CLI or the
   daemon first for any record that leaves the file system.

## Alternatives

### bbolt, owned by the daemon

**Pros**

- Small, pure Go, simple key-value API; fast reads.

**Cons**

- One process at a time can open the file read-write[^bbolt]; every CLI
  process would talk to the daemon for every read and write, and
  `ws` would stop working without its daemon.

### bbolt, opened per command

**Pros**

- No daemon dependency.

**Cons**

- Commands would queue on the file lock (an open "will cause it to hang
  until the other process closes it"[^bbolt]), and the daemon could
  never keep it open.

### Stay on files for good

**Pros**

- Nothing to migrate; people and tools can read state with `cat`.

**Cons**

- Cross-record changes stay non-atomic, every writer keeps its own
  `flock`, and the number of files grows with every feature.

### SQLite through a CGO driver (`mattn/go-sqlite3`)

**Cons**

- Needs CGO and a C toolchain for each target; ruled out by need 3.

## Consequences

- Nothing changes in this build beyond ADR 0093's store interface.
- A later ADR accepts or replaces this one before any record moves, with
  measured binary size and build time for `modernc.org/sqlite` and a
  benchmark of `ws list` on files against the database.
- `CONFIG_DIR` on a network file system would no longer be supported
  for the database (WAL[^wal]); today's `flock` has similar limits.
- **Unverified:** binary size and build time with the driver; behaviour
  of WAL under the desktop's and the CLI's access pattern on macOS and
  Windows.

## References

[^measured]: Measured 2026-12-06 in the ws-online pod (Linux 6.18.63-talos, Go 1.27.3): `find state -type f | wc -l` in the live `CONFIG_DIR` (548), `find state -maxdepth 2 -type f -printf '%f\n' | sort | uniq -c`; `grep -rln 'lockfile\.' internal --include=*.go | grep -v _test | wc -l` (26) at `design/claude-headless`; `ws_state_dir` read in `desktop/src-tauri/src/commands.rs`.
[^bbolt]: etcd-io, "bbolt README." <https://github.com/etcd-io/bbolt/blob/main/README.md> (accessed 2026-12-06). "Bolt obtains a file lock on the data file so multiple processes cannot open the same database at the same time." "Read-only mode uses a shared lock to allow multiple processes to read from the database but it will block any processes from opening the database in read-write mode."
[^wal]: SQLite, "Write-Ahead Logging." <https://www.sqlite.org/wal.html> (accessed 2026-12-06). "WAL provides more concurrency as readers do not block writers and a writer does not block readers." "However, since there is only one WAL file, there can only be one writer at a time." "All processes using a database must be on the same host computer; WAL does not work over a network filesystem."
[^modernc]: "modernc.org/sqlite." <https://pkg.go.dev/modernc.org/sqlite> (accessed 2026-12-06). "Package sqlite is a sql/database driver using a CGo-free port of the C SQLite3 library."
