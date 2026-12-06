# Environment variables for workspaces: design study and recommendation

- Status: study (investigation only; no code changed)
- Date: 2026-12-06
- Repo: bobcob7/workspaces at `aff689d7` (origin/main; the only change since
  `77f76bf7` is #167, a desktop wiki fix touching no file cited here);
  Claude Code 2.1.337
- Inputs: four investigator reports (inventory, UI, runner, empirical rerun),
  spot-checked against the code, plus experiments of my own (§3.2: E1-E4,
  and E5-E8 added after review)
- Revised after review `envstudy-review-e92be1a1` (CHANGES_REQUESTED); see
  "Changes since review" at the end

Tags: **VERIFIED** means I read the code at the cited line or ran it, or the
cited investigator ran it and I re-checked the claim. **INFERRED** means
reasoned from code or docs without running it. **ASSUMPTION** means a claim
about Claude Code behaviour I neither ran nor read. No secret values appear
here, only variable names. Paths are relative to the repo root.

---

## 1. Summary and recommendation

**What is true today.** A `claude --bg` session gets neither the env of the
`claude` CLI that started it nor that of `claude respawn`; it gets its
daemon's env plus its Claude Code settings `env` (VERIFIED, §3.1). ws's only
hook, `StartOptions.Env` (`internal/claude/start.go:46`), sets the CLI's env,
so for arbitrary names it does nothing. The ws runner already builds a layered
env at every start and resume (`internal/daemon/env.go:16-28`). No
per-workspace env, parent-to-child env or unset semantics exist.

**New finding (§3.2).** `--settings` also takes a *file path*. All of the
following was VERIFIED in **shared mode**. With ws's one `--settings` pointing
to a 0600 file outside the repo:
- the `env` values reached the hooks and the Bash tool, at first start (E1)
  and after a respawn (E2 for the hook, E6 for the Bash tool);
- `state.json` `respawnFlags` stored **only the path** (E1);
- a canary value delivered only through the file appeared nowhere in
  `~/.claude` (job dir, transcripts), `claude logs`, `claude agents --json`
  or the session's cmdline (E7);
- an edit, and a dropped name, took effect **at the next respawn only**. A
  running session did **not** pick up an edit, whether in place or by rename
  (E5).

Settings `env` overrides the daemon's value of a name and passes
`CLAUDE_*`/`ANTHROPIC_*` names, but `null` **cannot unset** a daemon variable
(E3). A SessionStart hook that writes `unset NAME` to `CLAUDE_ENV_FILE`
**does** remove a daemon variable for the Bash tool, though not for hooks
(E8). Overlay mode (a second config dir and daemon) was **not run**, and is
INFERRED to behave the same (N6). This closes the gap the earlier reports left
open: secrets stay out of `state.json` and argv, are picked up again on
restore, restart and desktop attach, and need no daemon restart.

**Recommendation: option D, refined.**
1. **Phase 1 (core, 5.75-19 agent-days, likely 11.5).** One resolver, `internal/vars`, over
   system (`CONFIG_DIR/vars.toml` + `vars.secrets`) and workspace
   (`state/<id>/vars.toml` + `vars.secrets`) stores, all 0600. Precedence
   system < parent chain (root first) < workspace, with explicit tombstones;
   inheritance is *live* (re-resolved at every start and respawn). Delivery:
   Claude runner via a ws-written `state/<id>/claude-settings.json` (0600:
   `worktree.bgIsolation` + resolved `env`) passed as the single
   `--settings <path>`, plus a SessionStart hook that unsets tombstoned
   harness names for the Bash tool (§4.4); ws runner via `RunnerEnv`;
   `ws shell` via `Session.Env`. CLI `ws vars` (people) and `ws machine vars`
   (agents).
2. **Phase 2 (UI, 4.5-15 agent-days, likely about 9).** Desktop and web:
   Settings group, workspace "Environment" tab (effective view with
   provenance), "Advanced" in the New agent drawer; secrets write-only.
3. **Phase 3 (2.25-7 agent-days, likely about 4.5).** Remote environments
   (envproto op; values stay on the owning machine) and transcript redaction
   in ws-owned viewers.

   Total: about 12.5-41 agent-days, likely about 25 (sizes in §6).
4. **Do not make the ws runner (C) the default** for env's sake (XL work,
   contradicts ADR 0071). A ws supervisor around `claude` (B) is only worth
   it for other reasons, such as dropping per-workspace daemons.

**What no option fixes.** An agent can read its own env and print it into its
transcript. "Never printed" is a property of ws's own outputs, not of the
model (ADR 0066; ADR 0085 "Not a sandbox").

---

## 2. Requirements restated

| | Requirement | Acceptance in one line |
|---|---|---|
| (a) | Custom env vars per workspace | `ws vars set --workspace W FOO=1` → W's agent (Claude or ws runner) and `ws shell` see `FOO=1` at the next start, respawn or restore. |
| (b) | System-wide defaults and overrides for all workspaces | `ws vars set --system FOO=0` → every workspace without its own `FOO` sees `FOO=0`. A workspace value overrides the system value. |
| (c) | Editable from the UI | Tauri desktop and the ws-online web UI (same React app) can list, set, unset and remove at both scopes. Secrets are write-only. The effective view shows provenance. |
| (d) | Inheritance parent → child | Precedence is system < root … nearest parent < workspace. Unset (a tombstone) removes a name for that scope and its descendants. Secrets are never printed or logged by ws. |

---

## 3. Findings

### 3.1 How env reaches a `claude --bg` session today

| Channel | Reaches the session's Bash tool? | Survives respawn/restore? | Scope | Where values rest | Source |
|---|---|---|---|---|---|
| Env of the invoking `claude --bg` CLI (`StartOptions.Env`, `client.go` `execWith`) | **No**, for arbitrary names | n/a | n/a | CLI process only | VERIFIED: empirical2 Q1; inventory probe `PROBE_ENVSTUDY` |
| Env of `claude respawn` | **No** | n/a | n/a | — | VERIFIED: empirical2 Q2 |
| Daemon env (the daemon is per `CLAUDE_CONFIG_DIR`, ADR 0085:44-46) | Yes, minus `CLAUDE_CODE_OAUTH_TOKEN` (ADR 0085:49-51, 267) | Yes, while the daemon lives; it is rebuilt from ws's env when ws (re)starts the daemon (`pool.go:71-83`, `app.go:189`) | per daemon: one per overlay, or one shared | `/proc/<daemon>/environ` | VERIFIED (token exception, ADR measurement). INFERRED for arbitrary names in overlay daemons: `WS_CONFIG_DIR` reaching overlay sessions is the basis of the #115 fix |
| `providerEnv` in `jobs/<id>/state.json` | not a user channel: only `CLAUDE_BG_SESSION_CREDENTIAL` is recorded | n/a | per session | `state.json` 0600 | VERIFIED: three reports, and my session `ae6a0c1c` |
| Project `.claude/settings.local.json` `env` in the cwd | **Yes** | Yes; edits apply on respawn | per cwd | a file inside the repo | VERIFIED: empirical2 Q3 |
| Inline `--settings '{"env":…}'` | **Yes** | Yes, via `respawnFlags` | per session | **plaintext in `state.json` `respawnFlags`** and in the CLI's argv | VERIFIED: empirical2 Q2, Q5 |
| **`--settings <file path>`** with `env` | **Yes** (E1; after respawn E6) | **Yes; edits and removals apply on respawn** (E2, E3, E6), **not while running** (E5) | per session | the file only; `respawnFlags` holds just the path (E1); no copy elsewhere in `~/.claude` (E7) | **VERIFIED, this study (shared mode)** |
| SessionStart hook writing to `CLAUDE_ENV_FILE` | **Yes**, Bash tool only (not hooks) | Yes, the hook runs again on respawn (E8) | per session | the env file Claude Code provides | **VERIFIED, E8** |
| Two `--settings` flags | the last one wins; no merge | — | — | — | VERIFIED: empirical2 Q3 |

**Resolving the contradictions between reports.**
- *ADR 0085:121-123 vs the empirical study.* ADR 0085 says "Because the
  overlay's daemon is started by this `claude --bg`, these reach the session."
  The empirical study says the session ignores the CLI's env. Both hold: the
  variables reach the session **through the daemon**, and only when this
  `claude --bg` *starts* it (always true for a fresh overlay); with a running
  daemon (shared mode, or a live overlay) the CLI's env is dropped. So daemon env is not a per-workspace channel in shared mode, and it is
  frozen for the daemon's lifetime. Whether the CLI's env lands depends on
  whether an overlay daemon happens to be alive at that moment, which is racy
  when two `ws` commands touch the same overlay at once (a `restore` and a
  desktop attach, say). The settings file does not depend on that, which is
  one more reason to use it. RESOLVED (INFERRED from the two VERIFIED
  facts).
- *Inventory: "a provider allow-list forwards some names".* The only forwarded
  item seen is `CLAUDE_BG_SESSION_CREDENTIAL`, in `providerEnv` (VERIFIED). No
  user-visible allow-list was found. I treat the CLI env as **not a channel**.
- *Runner report: "put env in the overlay `settings.json`".* That file is
  wiped and re-seeded at start (`internal/claude/overlay.go:28-31`, ADR 0085),
  and it does not exist in shared mode. Rejected in favour of a ws-owned file
  under `state/<id>/` (§4).
- *UI report: `unset` = remove the entry and `mask` = tombstone.* I choose the
  opposite spelling (§4.9) so that `unset` keeps its shell meaning.

### 3.2 New experiment: `--settings <path>` (E1-E4)

**Setup.** Claude Code 2.1.337, shared daemon, haiku; session
`envtest-design-1` (`ae6a0c1c`) in a scratch dir outside the repo. Settings
file `$CLAUDE_JOB_DIR/tmp/s1.json` (0600): `worktree.bgIsolation: none`, an
`env` block, and a SessionStart hook appending the matching names to a log
(for `TZ` and `WS_GIT_NAME`, only whether each equals `ovr`). Session, scratch
dir, transcript dir and file were removed afterwards.

| # | Step | Result | Tag |
|---|---|---|---|
| E1 | `claude --bg -n envtest-design-1 --settings <path> --model haiku "<run env \| grep …>"` | Both the hook and the **Bash tool** (transcript) saw `ENVTEST_F=f1`, `ENVTEST_E=` (set but empty), `CLAUDE_ENVTEST_X=c1` and `ANTHROPIC_ENVTEST_X=a1`. `TZ` and `WS_GIT_NAME`, which the daemon also sets, showed the **settings value**. `respawnFlags` = `['-n','envtest-design-1','--settings','<path>','--model','haiku']`. `providerEnv` keys = `CLAUDE_BG_SESSION_CREDENTIAL`. `state.json` mode is 0600. | VERIFIED |
| E2 | `claude stop`; edit the file (`ENVTEST_F=f2`, drop `ENVTEST_E`); `claude respawn` | The hook saw `ENVTEST_F=f2`, and `ENVTEST_E` was **absent**. The file is re-read on respawn. | VERIFIED |
| E3 | Set `"TZ": null`, then respawn | `TZ` still had the **daemon's** value. `null` does not unset. The other keys still applied, so `null` did not invalidate the file. | VERIFIED |
| E4 | A 0600 file owned by the same user | read without trouble | VERIFIED |

**Experiments added after review (E5-E8).** Same pod and version, shared
daemon, `--model haiku`, run 2026-12-06. Sessions `envtest-hot-1`
(`0a92eac9`, cwd `<ws root>/envtest/t1`) and `envtest-envfile-1` (`61efa461`,
cwd `<ws root>/envtest/t2`); both dirs are under my workspace root, outside the
git repo. Settings files lived in `$CLAUDE_JOB_DIR/tmp`, mode 0600, with
`worktree.bgIsolation: none` and `permissions.allow: ["Bash"]`. Each Bash
step appended `${NAME-unset}`-style probes to a log file, so no output
reached the transcript. Messages after a respawn were typed through
`claude attach` on a PTY, the way `internal/claude/send.go:70-121` does. Both
sessions were stopped and removed with `claude rm`. The scratch dirs, their
`~/.claude/projects/` transcript dirs and the settings files are deleted.

| # | Step | Result | Tag |
|---|---|---|---|
| E5 | `claude --bg -n envtest-hot-1 --settings s1.json --model haiku "<5 separate Bash calls: probe A; sleep 50; probe B; sleep 50; probe C>"`, with `env` `ENVTEST_H=v1`, `ENVTEST_DROP=d1`. After A: **rewrote the file in place** (same inode 2504369: `H=v2`, `NEW=n2`, `DROP` gone). After B: **replaced it by rename** (temp + `os.rename`: `H=v3`, `NEW=n3`). | `A H=v1 DROP=d1 NEW=unset`, `B H=v1 DROP=d1 NEW=unset`, `C H=v1 DROP=d1 NEW=unset`. A running session does **not** re-read the `--settings` file's `env`, whether it is edited in place or replaced, even after about 50 s. | VERIFIED |
| E6 | `claude stop 0a92eac9`; `claude respawn 0a92eac9`; typed "run probe D" | `D H=v3 DROP=unset NEW=n3`. The **Bash tool** sees the edited file after a respawn, removed names included. This closes N5. | VERIFIED |
| E7 | Rewrote the file with `ENVTEST_CANARY=<random 16-hex canary>`, stop, respawn, typed a probe printing only `${ENVTEST_CANARY:+set}` | The probe saw `CANARY=set`. Then `grep -rlF <canary>` over all of `~/.claude` (except my own job dir, which held the settings file) found **no file**. `claude logs 0a92eac9` and `claude agents --json`: 0 matches. `/proc/<claude pid>/cmdline` (the process whose argv names the settings file): 0 matches. Only file names and counts were printed. | VERIFIED (shared mode, one session) |
| E8 | `claude --bg -n envtest-envfile-1 --settings s2.json …` with a SessionStart hook `printf 'unset TZ\nunset WS_GIT_NAME\nexport ENVTEST_ADDED=a1\n' >> "$CLAUDE_ENV_FILE"` and a PreToolUse(Bash) hook logging `${TZ+set}`; `TZ` and `WS_GIT_NAME` come from the daemon env. Then stop, respawn, typed a second probe | SessionStart: `CLAUDE_ENV_FILE` is set; `TZ` and `WS_GIT_NAME` set. PreToolUse hook: `TZ=set WSGN=set ADDED=unset`. Bash tool: `TZ= WSGN= ADDED=a1`, so **both daemon names are unset** and the export applies. After respawn the hook ran again and the second probe gave the same result (`BASH2 TZ= WSGN= ADDED=a1`). | VERIFIED |

**Conclusions.**
- A ws-owned settings file is a per-session, restartable, argv-free and
  `state.json`-free channel. No copy of a value was found anywhere in
  Claude's stores (E7).
- It is read **at session start and at each respawn only** (E5, E6). A UI
  banner "applies after the agent restarts" is accurate, and `vars.applied`
  (§4.8) stays correct: the file changing under a running session does not
  change that session's env.
- An empty value means "set to empty".
- Removing a name works through settings `env` only for names ws itself put
  in the file. `null` cannot remove a name the daemon provides (E3). A
  SessionStart hook writing `unset NAME` to `CLAUDE_ENV_FILE` removes it **for
  the Bash tool only**. Hooks still see it (E8). MCP servers and the
  `claude` process itself are INFERRED to still see it, since they inherit the
  process env, not the env file.
- `CLAUDE_*` and `ANTHROPIC_*` names are not filtered, so ws must refuse the
  dangerous ones itself (§4.6).

### 3.3 restore / continue / restart today

| Operation | Code | What the session gets | With the proposed settings file |
|---|---|---|---|
| `ws restore` (Claude) | `internal/lifetime/restore.go:198` → `Pool.Respawn` | `respawnFlags` + the daemon env (an overlay daemon is rebuilt with `overlayEnv()`; `pool.go:71-83`) | The file is re-read (E2). ws rewrites it before the respawn, so the env is current. VERIFIED mechanism, INFERRED wiring |
| `ws restore` (ws runner) | `restore.go:210-232` → daemon `Resume` → `runnerEnv` (`supervisor.go:606-616`) | env rebuilt from config.toml + secrets.env each time | Add the vars layers to `RunnerEnv`; the result is correct automatically |
| `ws restart` | `restart.go:254` StopDaemon, `:299` RunDaemon (ws's env at that moment), `:356` Respawn | as above; the base daemon gets the restarting ws's env | Unchanged; the file carries the env |
| `ws continue` | `internal/lifetime/continue.go:188` `Send` (types into a PTY `claude attach`) | no env rebuild | An attach that restarts a stopped session re-reads the file (INFERRED from E2 + ADR 0090 "attach restarts a stopped session") |
| Desktop attach on a stopped session | `desktop/src-tauri/src/pty.rs` `claude attach` | Claude respawns from `respawnFlags`, **without ws in the loop** | Works only if the file is *always* current, which is why §4.8 materializes on every edit |

Known gap, not a regression: sessions started before this feature have the
inline JSON in `respawnFlags`. They get no vars until a fresh start. ws must
not edit Claude's `state.json`.

### 3.4 What ADR 0085 (and 0028/0066/0071) constrain

Condensed from the runner report §2. I re-checked the starred items in code.

1. ★ `CLAUDE_CONFIG_DIR`, `WS_CONFIG_DIR` and the runner's `WS_*` are ws's,
   applied last (`daemon/env.go:19-25`, `claude_config.go:89,140`).
2. ★ Env must be reproducible from ws records at **any** call, because any
   Pool call can restart an overlay daemon (`pool.go:68-83`). A settings file
   rewritten from records satisfies this.
3. ★ Re-read on each use so that rotation works (`claude_config.go:134-160`,
   ADR 0085:124-127). This favours **live** inheritance (§4.8).
4. ★ The overlay is wiped and re-seeded at start (`overlay.go`), and the base
   `~/.claude/settings.json` is never written. So the file must not live in
   the overlay or the base.
5. A child is seeded from the user's base, not from the parent's overlay.
   Inheritance must come from ws's tree records (ADR 0044), not from Claude
   config.
6. ★ Today the parent agent's *process* env is the child's start env
   (`app.go:189`, `BaseEnviron(environ)`). In shared mode, or with a live
   overlay daemon, it is dropped (empirical2 Q1). But when the child's
   `claude --bg` *starts* a fresh overlay daemon, the parent's env becomes
   that daemon's env, so it reaches the child session. That env includes the
   parent's own resolved vars, which reach its Bash tool through its settings
   file. A child tombstone could then not remove them (E3). **Mitigation
   (phase 1, task 1.4):** before running `claude`, strip from the start and
   Pool env the **union** of (a) every name in the caller chain's *current*
   vars scopes and (b) every name recorded in the caller's own
   `state/<caller>/vars.applied` (§4.8), that is, what was applied at the
   caller's last start. (b) matters because the caller's process env is
   frozen at its start. A name that was renamed, removed (`rm`) or tombstoned
   in a parent scope *after* the parent started is no longer in (a), yet it
   is still in the parent's process env, and a tombstone could not undo it
   (E3). Strip-only is safe: these names reach the child again through its
   own settings file if its resolution keeps them. When the caller is not a
   workspace (a person's shell), nothing is stripped. The ws runner is
   unaffected: its env comes from the daemon's BaseEnv
   (`internal/cli/daemon.go:87`), not from the caller. **Test** (task 1.10):
   set `OLD_NAME` on a parent, start the parent, `ws vars rm OLD_NAME` (and,
   separately, rename it to `NEW_NAME`), spawn a child from the parent's
   process env with a fresh overlay daemon (fake `claude` that records its
   env); assert `OLD_NAME` is absent from the env handed to `claude`.
   RESOLVED (code VERIFIED; the leak path INFERRED).
7. Shared-mode fallback (`claude_config.go:104-108`): daemon env cannot be
   per-workspace, but the settings file is per session, so the design works in
   both modes.
8. Remote environments use the remote's own `config.toml` and `secrets.env`
   (ADR 0085:166-172). The controller never stores remote secrets.
9. `--claude-config-dir` is refused with `--runner ws` (`claude_config.go:59-69`).
   One resolver must feed both delivery paths.
10. ★ `--settings` is reserved. `CheckArgs` refuses it in user args
    (`start.go:96-117`), and ws passes exactly one, at `start.go:81`. The
    file approach keeps exactly one.
11. ADR 0066: not a sandbox. The ws runner scrubs secret-looking names from
    tools (`internal/agent/tools/env.go:40-59`). Claude sessions have no scrub.
12. ADR 0071: Claude Code stays the default; changing the Claude path needs
    evidence and the owner. The settings file changes only *what* ws passes to
    `--settings` (argv shape: a path instead of JSON).
13. ADR 0028 / #166: trust is per cwd in `.claude.json`. The settings file
    does not touch trust (§5).

### 3.5 Condensed inventory of env-building sites

Full table: inventory report §1 and §8. Line numbers re-checked where starred.

| Site | Today | Change needed | Size |
|---|---|---|---|
| ★ `App.startAgent` → `Client.Start` (`internal/cli/claude.go:632-658`, `internal/claude/start.go:66-94`) | `--settings` inline JSON; `opts.Env` → CLI env only | Write `state/<id>/claude-settings.json`, then pass `--settings <path>` (new `StartOptions.SettingsFile`) | S |
| ★ `Pool.extraEnv(dir)` (`app.go:189`, `pool.go:71-83`) | the same overlay env for every dir | no change for vars (the file carries them) | 0 |
| `restore` / `restart` / `continue` (`lifetime/*.go`) | respawn via the Pool | call `vars.Materialize(id)` before `Respawn` | S |
| ★ ws runner `RunnerEnv` (`daemon/env.go:16-28`, `supervisor.go:606-616`) | base < `[runner.env]` < secrets.env < reserved | insert the vars layers; add vars secret names to `WS_RUNNER_SECRET_NAMES` | S |
| ★ `ws shell` (`internal/cli/shell.go:126`, `internal/shell/shell.go:74-76`) | `WS_ID`, `WS_WORKSPACE` | add resolved vars before ws's own; support deletion for tombstones (`withVars` only replaces) | S |
| Runner tools / MCP (`agent/tools/env.go`, `mcp/client.go`) | scrub by name | scrub vars marked secret too (by name list) | S |
| Remote terminals (`env_agent_terminal.go:84-116`) | allow-list | unchanged; the inner `ws shell` applies the vars on the remote | 0 |
| Remote spawn (`envproto`, `env_agent_ops.go`) | no env field | no values on the wire; the remote resolves its own (§4.10) | M (phase 3 ops) |
| git / gh (`git/runner.go:94`, `gh/gh.go:119`) | ws's env | **do not inject** | 0 |
| Daemon BaseEnv (`cli/daemon.go:87`, `autostart.go:84`, `daemon_host.rs:117`) | whoever started the daemon | unchanged; vars do not depend on it | 0 |
| Desktop (`commands.rs`, `secrets.rs`, `ws_config.rs`, `lib.rs`, `online/dispatch.rs`) | no env UI | new commands (§6, phase 2) | M |

---

## 4. Data model and semantics

### 4.1 Scopes and precedence

```
harness env (Claude daemon env / ws daemon BaseEnv)   ← not managed by ws vars; lowest
  < system      CONFIG_DIR/vars.toml + vars.secrets
  < root ancestor … < nearest parent   state/<anc>/vars.toml + vars.secrets
  < workspace   state/<id>/vars.toml + vars.secrets
  < reserved    names ws sets itself (WS_*, CLAUDE_CONFIG_DIR, …)   ← highest, never user-settable
```

- Resolution is per name: the nearest scope that mentions a name decides it.
  "Mentions" means a value or a tombstone.
- Within one scope a name is a plain value, a secret or a tombstone, never two
  of these (`vars_conflict`).
- `[runner.env]` in config.toml stays for compatibility. It applies to ws
  runners only, as a layer just below system vars. Docs mark it superseded
  (open question Q3).

### 4.2 Storage

| What | Path | Mode | Format |
|---|---|---|---|
| system names, plain values, tombstones | `CONFIG_DIR/vars.toml` | 0600 | `version = 1` plus `[vars.NAME]` tables: `value = "…"` \| `secret = true` \| `unset = true` |
| system secret values | `CONFIG_DIR/vars.secrets` | 0600 | the `secrets.env` line format (`NAME=value`), reusing `config.ReadSecrets` / `SetSecret` generalised to a path (`internal/config/secrets.go:19-58`) |
| workspace | `state/<id>/vars.toml`, `state/<id>/vars.secrets` | 0600 | same. Deleted with `state/<id>/` (ADR 0085:158-164) |
| materialized for Claude | `state/<id>/claude-settings.json` | 0600 | `{"worktree":{"bgIsolation":"none"},"env":{…resolved…},"hooks":{"SessionStart":[…unset hook, §4.4…]}}`; rewritten atomically (temp + rename). The inode change is harmless: Claude reads the file only at start and respawn (E5, E6) |

Notes:
- Why not `workspace.toml`: it is the identity record, read by every
  command, printed in `ws list --json`, and hand-edited by `ws rename` and
  `ws hide`.
- Why not the existing `secrets.env`: it holds ws's own credentials (endpoint
  tokens, `CLAUDE_CODE_OAUTH_TOKEN`, `WIKI_GLOBAL_TOKEN`), which must **not**
  be exported to every Claude session. User vars get their own file.
- A file looser than 0600 is ignored with a warning naming the file, never
  the value. This follows `secrets.go:29`.

### 4.3 Merge rules

```
effective = {}
for scope in [system, root, …, parent, workspace]:
    for name, entry in scope:
        if entry.unset: effective.delete(name); provenance[name] = (scope, "unset")
        else:           effective[name] = entry.value; provenance[name] = (scope, secret?)
then: refuse/strip reserved names (can't be present; validated on write, re-checked here)
```

The walk order guarantees that a nearer scope always wins, whether it holds a
value or a tombstone.

### 4.4 Unset and removal (defined)

- **Tombstone** (`ws vars unset NAME`): an explicit `unset = true` entry. It
  removes `NAME` for this scope **and, through inheritance, its descendants**,
  unless a descendant sets it again. It never reaches upwards.
- **Remove** (`ws vars rm NAME`): deletes this scope's entry; the name is
  inherited again from the next scope up.
- **Empty value**: `FOO=""` is set and empty (VERIFIED, E1), never unset. ws
  does not emulate unset with `""`.
- **Harness names.** A tombstone always removes a name from ws-managed
  layers. On the ws runner it also removes a name the base env provides,
  because ws builds `cmd.Env` exactly (`daemon/process.go:19-30`). On the
  Claude runner, settings `env` cannot remove a name the daemon's env
  provides (`null` is ignored, VERIFIED E3). Three ways to remove it were
  evaluated:

  | Option | Reach | Modes | Verdict |
  |---|---|---|---|
  | U1. `"NAME": null` or `""` in settings `env` | none (`null` is ignored, E3); `""` sets the name to empty | both | **Rejected** |
  | U2. ws adds a SessionStart hook to `claude-settings.json` that runs `printf 'unset A B …\n' >> "$CLAUDE_ENV_FILE"` for the workspace's effective tombstones | **Bash tool**: VERIFIED removed, including after respawn (E8). **Hooks**: VERIFIED *not* removed (E8). MCP servers and the `claude` process: INFERRED not removed | both (per session) | **Adopted, phase 1 (task 1.11, S).** It carries names only, never values. Names are validated by the §4.7 regex before they go into the command, so there is no shell injection. An unset of a name that isn't set is a no-op. ASSUMPTION to check in the 1.11 spike: hooks from `--settings` are merged with the user's and the repo's hooks, not replaced (E8 did not check this) |
  | U3. In overlay mode, drop tombstoned names from the env ws hands to `claude` when it (re)starts the overlay daemon (`overlayEnv`, `Pool.extraEnv`, `pool.go:68-83`) | everything in the session, hooks and MCP included, *if* the daemon is started by ws | overlay only; shared mode can't (one daemon for all) | **Adopted as part of task 1.4**, since it is the same strip as §3.4 item 6 with the workspace's own tombstones added. It is incomplete: a desktop `claude attach` that starts the overlay daemon does so with the desktop's env, without ws (§3.3) |

  `ws vars effective` marks a Claude-runner tombstone of a name present in
  ws's own environ as "unset for the Bash tool; hooks and MCP servers may
  still see it" (shared mode), or "unset" (overlay daemon started by ws).

### 4.5 Secret flag

- **Declaring.** `--secret` on set; names matching the shared predicate (the
  ADR 0066 list: `*_TOKEN`, `*_API_KEY`, `*_SECRET`, `*_PASSWORD`,
  `WS_ENDPOINT_TOKEN_*`, …; `agent/tools/env.go:44-59`) are forced secret. One
  predicate in `internal/vars` replaces three divergent lists (VERIFIED, read
  the code):

  | Rule | `tools/env.go:44-59` | `redact.go:110-124` | `config/runner.go:493-503` (`checkEnvName`) | Unified `vars.IsSecretName` |
  |---|---|---|---|---|
  | suffix `_TOKEN`, `_SECRET`, `_PASSWORD` | ✔ | ✔ | ✔ | ✔ |
  | suffix `_API_KEY` | ✔ | ✔ | (covered by `_KEY`) | ✔ |
  | suffix `_KEY` (any) | ✘ | ✘ | ✔ | ✔ **forces secret**, never refuses |
  | prefix `WS_ENDPOINT_TOKEN_`, `WS_FORGEJO_TOKEN_` | ✔ | ✔ | (by suffix only) | ✔ |
  | `OTEL_EXPORTER_OTLP_HEADERS`, `OTEL_EXPORTER_OTLP_*_HEADERS` | ✔ | ✘ | ✘ | ✔ |
  | `GH_TOKEN`, `GITHUB_TOKEN`, `CLAUDE_CODE_OAUTH_TOKEN` | by suffix | ✔ (explicit) | by suffix | ✔ |

  The union is the safe direction for scrubbing and redaction: it only adds
  names. Behaviour changes for existing users: (1) the ws runner's tools also
  lose `*_KEY` names (such as `SSH_KEY`, `GPG_KEY`), which they see today;
  (2) remote-error redaction (`redact`) also covers `*_KEY` and `OTEL_*`
  headers. `checkEnvName` keeps *refusing* secret-looking names in
  `[runner.env]` (they belong in `secrets.env`), now via the same predicate,
  so `OTEL_EXPORTER_OTLP_HEADERS` in `[runner.env]` becomes an error. This is
  a breaking config change, so note it in the changelog with a one-line fix.
  It is the only one.
- **At rest** only in `*.secrets` (0600) and `claude-settings.json` (0600,
  under `state/<id>/`, outside every repo).
- **Never in** (design goals, each with its evidence):
  - argv: `--settings` carries a path; secret values come on stdin;
  - Claude's `state.json`: path only (VERIFIED E1). The whole `~/.claude`
    tree, `claude logs` and `claude agents --json` hold no copy of a
    settings-file value (VERIFIED E7, shared mode, one session; a gated
    real-claude canary over the same places is a phase 1 exit criterion,
    task 1.12);
  - `workspace.toml`, `spawn.toml`, `ws list` / `ws machine children` JSON,
    and `ws vars` output (`"value": null, "secret": true`): by design, and
    checked by the canary test (§7);
  - ws logs: `-v` logs argv only (`client.go:212-217`);
  - desktop IPC replies: `desktop/src-tauri/src/runner.rs` has no logger at
    all (the crate has no `log`/`tracing` dependency; `tower-http` is built
    with `fs` only, no trace layer). It never writes stdin or argv to a log
    (VERIFIED, read `runner.rs:53-150`). Two paths **echo text into an IPC
    reply**, though: `Runner::claude` puts the whole argv into the error
    message when `claude` fails with empty stderr (`runner.rs:139-147`), and
    `ws_error` returns ws's stderr as the message (`runner.rs:163-184`).
    In ws-online both reach the browser through `/api/invoke`. So "never in
    IPC replies" holds only if (a) `vars_set` passes the value on stdin, not
    argv (task 2.1), and (b) no ws `vars` error message contains a value
    (task 1.8; the canary test greps stderr). Task 2.2 adds a Rust test
    that a failing `vars_set` reply doesn't contain the canary.
- **Known leak paths ws does not close** (listed in R1):
  - **Transcripts and shell history.** `ws machine spawn --setenv
    NAME=VALUE` is typed by an agent in a Bash command, so the command text
    *with the value* is stored in that agent's transcript
    (`~/.claude/projects/**.jsonl`) and `jobs/<id>/timeline.jsonl`. `ws vars
    set NAME=VALUE` typed by a person lands in shell history. The
    name-based refusal (§4.9) misses a secret under a harmless name
    (`FOO=hunter2`). Mitigation: plain values on the command line are
    documented as "not secret, recorded where you type them". Secrets go
    only through `--secret` with the value on **stdin** (`ws vars set
    --secret NAME`, and `ws machine spawn --secret-setenv NAME` reading
    stdin), so the value is not in the command text. An agent piping a
    literal (`echo hunter2 | …`) still records it. That is the model-prints-
    a-secret class (R1).
  - **`/proc/<pid>/environ` of every child.** Each Bash-tool shell, hook
    process, MCP server and ws-runner child holds the resolved secrets in
    its environ, readable by the same uid, as the daemon's is. Not
    fixable; ws is not a sandbox (ADR 0066; ADR 0085 "Not a sandbox").
- **Redaction.** ws runner: vars secret names join `WS_RUNNER_SECRET_NAMES`
  (tools scrubbed, transcripts redacted, ADR 0066 §1, §6), and their values
  feed `redact.SecretValues` (`redact.go:90`) for remote error replies. Claude
  runner: ws cannot scrub the session; phase 3 redacts known values in
  ws-owned viewers (desktop transcript pane, `ws machine logs`).
- **Reaching a child.** An inherited secret is part of the child's resolved
  env: on Claude it is written into the child's own 0600
  `claude-settings.json` and the agent can read it; on the ws runner it is in
  the process env but scrubbed from tools. A tombstone stops it for a subtree.
  **Default (revised, Q5):** *system* secrets reach every workspace, since a
  token is the main reason for a system var. A secret set on a *workspace*
  scope does **not** pass to that workspace's descendants unless the entry
  says `inherit = true` (`ws vars set --secret --inherit NAME`). Plain values
  always inherit. Reason: children are usually started by agents, and anyone
  signed in to ws-online can set vars (R9). An opt-in keeps a person's
  per-workspace token from reaching a tree of agent-spawned children by
  default.

### 4.6 Reserved names (refused on set and unset, error `vars_reserved`)

| Names | Why | Source |
|---|---|---|
| `WS_*` | ws control. Names ws reads or sets in non-test code (VERIFIED, `grep -rhoE '"WS_[A-Z_]+' --include=*.go --exclude=*_test.go internal cmd`): `WS_CONFIG_DIR`, `WS_CLAUDE_CONFIG_DIR`, `WS_DAEMON_AUTOSTART`, `WS_ENDPOINT_TOKEN_*`, `WS_FORGEJO_TOKEN_*`, `WS_ENVIRONMENT`, `WS_ID`, `WS_WORKSPACE`, `WS_LOOP_HISTORY`, `WS_LOOP_MEMORY`, `WS_LOOP_NAME`, `WS_LOOP_VAR_*`, `WS_RUNNER`, `WS_RUNNER_SECRET_NAMES`. Reserving the family also covers future names | `daemon/env.go:21-25`; `shell.go:126` |
| `CLAUDE_CONFIG_DIR`, `CLAUDECODE`, `CLAUDE_CODE_OAUTH_TOKEN`, `CLAUDE_JOB_DIR`, `CLAUDE_PID`, `CLAUDE_ENV_FILE`, `CLAUDE_BG_*` | overlay routing (ADR 0085), sign-in, session internals and the unset hook (§4.4); settings env would override them (E1 shows `CLAUDE_*` passes). `CLAUDE_CODE_OAUTH_TOKEN` is the only `CLAUDE_CODE_*` name ws reads or sets (VERIFIED: grep of `internal/` finds only it, at `claude_config.go:150` and `redact.go:112`) | `client.go:69`; E1 |
| `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN` | sign-in is ws's (`claude_config.go:146-155`) | ADR 0085 |
| `PATH`, `HOME`, `PWD`, `SHELL`, `USER`, `LOGNAME`, `LD_*`, `DYLD_*` | `HOME`/`PATH` repoint ws's own reads of Claude dirs (`claude/home_unix.go:7`); loader hijack | inventory §3 |

Allowed with a warning: other `CLAUDE_CODE_*` (such as
`CLAUDE_CODE_USE_BEDROCK` or `CLAUDE_CODE_MAX_OUTPUT_TOKENS`, which choose a
provider or set limits per workspace, a main use case for goal (a)), other
`CLAUDE_*`, other `ANTHROPIC_*` (such as `ANTHROPIC_BASE_URL`), `GIT_*`,
`GH_*`. The warning says the name changes Claude Code's own behaviour.
Reserved names are an exact list, plus the `WS_*`, `CLAUDE_BG_*`, `LD_*` and
`DYLD_*` families. A new Claude Code internal name is caught only when the
list is updated. That is accepted in exchange for letting people set provider
names.
- They are useful per workspace. For example, `GH_TOKEN` gives a per-workspace
  gh identity and is forced secret.
- ws's own git and gh calls never receive vars (§3.5), so they cannot break
  ws.

### 4.7 Validation and limits

- Name: `^[A-Za-z_][A-Za-z0-9_]*$`, 1-128 bytes, case-sensitive. The existing
  `[runner.env]` rule is uppercase only; vars relax it (Q6). The same regex
  goes in Go and Rust, as `validate_env_scope` already does (`commands.rs:221-230`).
- Value:
  - valid UTF-8;
  - no NUL and no newline, because the `*.secrets` line format and env
    portability need that;
  - at most 16 KiB.
- Per scope: at most 256 names and 256 KiB in total.
- Effective env: at most 512 KiB, well under Linux `ARG_MAX`. Exceeding it
  fails the start with `vars_too_large`.
- No expansion: `$FOO` is literal, matching `secrets.env` (`secrets.go`).
  `PATH`-prepend is out of scope (Q7).

### 4.8 Inheritance: live, materialized eagerly. Recommended

**Decision.** A child's env is **re-resolved from the current chain** at every
start, restore and respawn. Edits to system or parent are **pushed** into the
materialized `claude-settings.json` of every affected live workspace right
away, so Claude's own respawns (desktop attach) also see them. A running
session does not re-read the file (VERIFIED, E5), so the push never changes
a live session mid-turn. It only decides what the next respawn sees,
whoever drives it.

**Why live and not a snapshot at spawn:**
1. Rotation. Constraint 3 (§3.4) and ADR 0085 require that a rotated token
   reaches the next start. A snapshot copies stale secrets into every
   descendant, and they would have to be found and fixed by hand.
2. It matches the code. `RunnerEnv` already recomputes on every resume
   (`supervisor.go:606-616`). `projects.Effective` already walks ancestors
   (`wiki_project.go:304-326`).
3. The user expects a system default to be a default, not a copy.
4. No extra storage per child, and nothing to leak into `spawn.toml`.

**Cost and mitigations.**
- A parent edit changes a child's env at its next respawn. The effective view
  lists "changed since this session started": ws stores, per start, the
  effective **names** plus a SHA-256 of the canonical resolved env in
  `state/<id>/vars.applied` (0600), never values. (An earlier draft used an
  HMAC with a key stored beside it. That adds nothing against a same-uid
  reader, who can read `vars.secrets` directly, so it is dropped.) The names
  also feed the stale-name strip (§3.4 item 6). `vars.applied` is written
  when ws starts or respawns a session. A respawn that ws doesn't drive
  (desktop attach) doesn't update it, so the marker is best effort.
- The parent chain must exist. Children are removed before parents
  (ADR 0044).
- `ws rm --keep-children` clears `Parent`. At that moment ws **freezes** the
  departing ancestors' contributions into the child's own `vars.toml`
  (provenance `detached-from:<id>`), so its env does not change silently.

**Materialize triggers.**
- `startAgent`, before `claude --bg`.
- `restore` and `restart`, before `Respawn`.
- Every `ws vars` write: system edits rewrite all local live workspaces;
  workspace edits rewrite that subtree.
- All under `state/.vars.lock`.

### 4.9 CLI verbs (no clash with `ws env`)

`ws env` means remote environments (`internal/cli/env*.go`), and `--env` on
`ws claude` and `ws machine spawn` names an environment. `--var` on spawn
means role prompt variables (`machine.go:248`). So:

```
# people / desktop (all support --json)
ws vars list      [--system | --workspace <ws>]            # one scope's entries; secrets: value null
ws vars effective <ws>                                     # merged view with provenance and overridden entries
ws vars set       [--system | --workspace <ws>] NAME=VALUE          # plain
ws vars set       [--system | --workspace <ws>] --secret [--inherit] NAME   # value read from stdin only
ws vars unset     [--system | --workspace <ws>] NAME       # tombstone
ws vars rm        [--system | --workspace <ws>] NAME       # delete this scope's entry (inherit again)

# agents (only for their own workspace and descendants, like other machine commands)
ws machine vars [effective]                                # own effective names/provenance; secret values null
ws machine spawn … --setenv NAME=VALUE --unsetenv NAME     # child's workspace layer at creation; plain only
ws machine spawn … --secret-setenv NAME                    # secret for the child; value on stdin (one per spawn)
```

- `--setenv` with a secret-looking name is refused (`usage`). Its value is
  visible in `ps` and, more importantly, recorded in the calling agent's
  transcript as part of the Bash command (§4.5 "Known leak paths"). The
  guide (`ws llm machine spawn`) says that `--setenv` values are not secret.
  To hand a secret down, an agent uses `--secret-setenv NAME` with the value
  on stdin, or relies on a system secret or an `inherit = true` secret
  (§4.5).
- `ws machine vars set` on the agent's own workspace is not offered: an agent
  should not raise its own privileges. Q8.
- Error codes: `vars_invalid` (2), `vars_reserved` (2), `vars_too_large` (2),
  `vars_conflict` (4). Add them to the `ws llm` exit-code table.

### 4.10 Remote environments

- Each environment resolves vars from **its own** `CONFIG_DIR`: the system
  scope is per machine, a workspace scope lives where the workspace lives
  (ADR 0072; 0085:166-172). The controller never stores or forwards values on
  spawn.
- Cross-environment parent chains (`ws machine spawn --env X` from a local
  parent) do **not** inherit the local parent's vars; spawn adds a `warnings`
  entry naming the dropped names only (Q9).
- Editing a remote's vars (phase 3): new envproto ops `vars.list`,
  `vars.effective` (names and provenance only), `vars.set`, `vars.unset`,
  `vars.rm`, with a protocol version bump (`envproto/ops.go:19-29` has only
  `workspace.*`, `agent.*`, `terminal.*`). A `vars.set` value crosses the mTLS
  channel once, is never logged, and `redactError` covers replies.
- Drift: system vars differ per machine by design; the UI names the
  environment whose Settings it edits.

---

## 5. Options

Criteria: S = secrets never in Claude `state.json`, argv or ws outputs;
R = restore correctness; T = interplay with trust (#166); E = effort.

### A) Keep `claude --bg`; deliver env through a ws-generated settings file

**How it works.** `state/<id>/claude-settings.json` (0600) holds bgIsolation
and the resolved env; ws passes `--settings <path>` as its only `--settings`;
the ws runner and `ws shell` get the same resolved env natively.

| | Assessment |
|---|---|
| S | **Met in Claude's stores** (shared mode). `respawnFlags` holds only the path (VERIFIED, E1), and no copy of a value exists elsewhere in `~/.claude`, `claude logs` or `claude agents --json` (VERIFIED, E7). Values never go in argv. The file is 0600, outside repos, and deleted with `state/<id>/`. The secret is visible to the agent (as in every option except C's tool scrub), and command-line plain values are recorded in transcripts (§4.5). |
| R | **Met.** The file is re-read on respawn and edits apply, for hooks (VERIFIED, E2) and the Bash tool (VERIFIED, E6). It is not re-read while running (VERIFIED, E5). ws rewrites it before restore and restart, and on every edit, so restarts that ws doesn't drive (desktop attach) also get the current env. Overlay mode: INFERRED the same (N6). |
| T | Neutral. The file is outside the cwd and does not touch `.claude.json` trust. Untrusted dirs still fail before env matters. Not writing `.claude/settings.local.json` into the repo keeps "ws writes nothing inside a workspace" (`ws llm`) and avoids committing secrets. |
| E | **L** by §6's scale: phase 1 is 6-19 agent-days (likely about 11), including tests. |

**Rejected variants.** Inline `--settings` JSON: values land in `state.json`
and argv (VERIFIED, empirical2). Project `settings.local.json`: written into
the repo (could be committed), breaks "ws writes nothing", competes with the
repo's own settings.

**Risks.** (1) Undocumented Claude behaviour (`--settings` path re-reading,
settings env beating daemon env) could change: gated real-claude e2e (§7) and
a `minVersion` bump (`internal/claude/version.go:12-14`). (2) Precedence
against repo settings is an ASSUMPTION (Claude's documented order puts
command-line `--settings` above project and user settings, so ws vars would
win): verify (§9, N1). (3) Tombstones of daemon-provided names reach only
the Bash tool, through the `CLAUDE_ENV_FILE` hook (VERIFIED, E8); hooks and
MCP servers keep the name in shared mode (§4.4). (4) Overlay mode not
measured (N6).

### B) Thin ws supervisor around `claude`

**How it works.** The ws daemon starts interactive `claude` in a PTY (B1), or
`claude -p` stream-json (B2), with `cmd.Env` set exactly.

| | Assessment |
|---|---|
| S | Met, and nothing goes to Claude's job store at all. |
| R | Met through the supervisor's resume (`supervisor.go:142-196, 381-420`), once ws records the conversation UUID. |
| T | **Worse.** Interactive `claude` in an unwatched PTY could block on the trust dialog. ws must pre-trust exactly as today, or detect the dialog (ASSUMPTION). Trust failures (#166) would show up as hung sessions rather than a clean `claude_untrusted` error. |
| E | **L to XL** (not costed task by task like A; well above A's phase 1): 3-5k Go LOC plus the desktop. The big items are the attach multiplexer and the blocked/needs-input signal (runner report §1). It needs an owner ADR under ADR 0071 §4. |

**Gap table (from the runner report, condensed):**

| Capability | B effort |
|---|---|
| Attach TUI multiplexer, detach without kill, resize/replay | M |
| Logs | S |
| Agents list / status (busy, idle, needs input) without `claude agents` / `jobs/` | M |
| Stop / respawn / restart waiting on turns | S-M |
| Restore after reboot (`claude --resume <uuid>`) | S |
| Usage limits / `ws continue` | S |
| Sign-in / overlay seeding | S |
| Trust dialog | S (pre-trust) |
| Permission prompts / waitingFor | M-L |
| Transcripts / `--resume` | S |
| Hooks, MCP, skills | 0 |
| Model selection, upgrade tracking | S, S-M |
| Send | S |
| Remote environments | S |
| Memory (removes about 170 MiB per overlay daemon) | gain |

**Verdict.** It is not needed for env, because A meets every env requirement.
Keep it as a separate future decision about cost and control.

### C) Full ws runner (`--runner ws`) as the agent

| | Assessment |
|---|---|
| S | **Best.** Tools are scrubbed and transcripts redacted already (ADR 0066). |
| R | Met already (`restore.go:210-232`). |
| T | No trust concept. |
| E | **The env part is S.** Replacing Claude Code is **XL**: there is no Anthropic provider (`internal/config/runner.go:81-84`), and the Parity table lists attach, permission prompts and plan mode as "never", hooks and skills as "later". It contradicts ADR 0071 §1. Subscription OAuth outside Claude Code is a policy question. |

**Verdict.** Ship env for the ws runner as part of phase 1, because it is
nearly free. Do not move the default.

### D) Hybrid: phase 1 settings env for Claude plus `RunnerEnv` for ws; phase 2 ws runner as default

- I adopt D's phase 1 (identical to A plus the runner layers).
- I **reject** its phase 2 "ws runner as default" for the reasons in C. Env
  gives no reason for it.

### Scorecard

| | S | R | T | Shared mode | Unset of harness names | Effort | Recommended |
|---|---|---|---|---|---|---|---|
| A | ✔ | ✔ | neutral | ✔ | partial: Bash tool only (E8); full in overlay mode when ws starts the daemon | L (phase 1: 5.75-19 agent-days) | **yes** |
| B | ✔ | ✔ | worse | ✔ | ✔ | L-XL (not costed per task) | later, for other reasons |
| C | ✔✔ | ✔ | n/a | ✔ | ✔ | XL | no (as default) |
| D | = A + runner layers | | | | | = A (runner layers are in phase 1) | **yes (phase 1 only)** |

---

## 6. Recommended design and phases

Estimates are in agent-days (one Opus or Sonnet implementer day, including
tests). Task sizes and the ranges used to sum them: **S = 0.25-1** (likely
0.5), **S-M = 0.5-2** (likely 1), **M = 1-3** (likely 2), L > 3. Owner
tasks count 0. Haiku fits mechanical tasks marked (H); Sonnet fits review;
Opus fits design-sensitive work marked (O).

| Phase | M | S-M | S | Range (agent-days) | Likely |
|---|---|---|---|---|---|
| 1 | 4 (1.2, 1.4, 1.8, 1.10) | 0 | 7 (1.3, 1.5, 1.6, 1.7, 1.9, 1.11, 1.12) | 4-12 + 1.75-7 = **5.75-19** | 8 + 3.5 = **11.5** |
| 2 | 3 (2.4, 2.5, 2.7) | 2 (2.1, 2.6) | 2 (2.2, 2.3) | 3-9 + 1-4 + 0.5-2 = **4.5-15** | 6 + 2 + 1 = **9** |
| 3 | 2 (3.1, 3.2) | 0 | 1 (3.3) | 2-6 + 0.25-1 = **2.25-7** | 4 + 0.5 = **4.5** |
| All | | | | **12.5-41** | **25** |

The earlier draft said "about 6", "4-6" and "3-4". Those were under the
lower bound of its own task tables, which this table replaces.

### Phase 1: core (CLI, both runners, shell). 5.75-19 agent-days, likely 11.5

| # | Task | Size | Model |
|---|---|---|---|
| 1.1 | ADR 0091 accepted (appendix §10) | S | owner |
| 1.2 | `internal/vars`: types, TOML store, secrets store (generalise `config.ReadSecrets`/`SetSecret` to a path), validation, reserved list, shared secret predicate, resolver with provenance, lock | M | O |
| 1.3 | Replace the three secret-name lists with `vars.IsSecretName` (`tools/env.go`, `redact.go`, `config/runner.go`) | S | H |
| 1.4 | `vars.Materialize(id)` → `claude-settings.json` (atomic, 0600). Strip from the `claude` start/Pool env the caller chain's current vars names **and** the names in the caller's `vars.applied`, plus the workspace's own tombstones (§3.4 item 6; §4.4 U3). `StartOptions.SettingsFile`; `Start` passes `--settings <path>` (keep `noWorktreeSettings` as the fallback when the file can't be written: fail closed with an error, never fall back to inline JSON with values) | M | O |
| 1.5 | Call Materialize in `startAgent`, `restore` and `restart` before Respawn, and after every `ws vars` write (fan-out over affected live workspaces) | S | H |
| 1.6 | `RunnerEnv(base, runnerEnv, vars, secrets, …)`: insert the layers, apply tombstones as deletions, add vars secret names to `WS_RUNNER_SECRET_NAMES` and to `redact` | S | H |
| 1.7 | `ws shell`: add the resolved env to `Session.Env`; `withVars` gains deletion | S | H |
| 1.8 | `ws vars` CLI (`list`, `effective`, `set`, `unset`, `rm`), `--json`, secret via stdin, `--inherit`; `ws machine vars`; `spawn --setenv/--unsetenv/--secret-setenv`; error messages carry names only; `ws llm` guides (incl. "`--setenv` values are recorded in your transcript"); `docs/config.md`; `docs/state.md` | M | O |
| 1.9 | `--keep-children` freezes the ancestors' contributions | S | H |
| 1.10 | Tests (§7, phase 1 rows), including the canary test across all outputs and the stale-name strip test (§3.4 item 6) | M | O |
| 1.11 | Unset hook (§4.4 U2): `Materialize` adds a SessionStart hook writing `unset <names>` to `CLAUDE_ENV_FILE` for effective tombstones; names regex-checked; spike first that `--settings` hooks merge with user and repo hooks | S | O |
| 1.12 | Gated real-claude canary e2e: a secret var with a random canary; start, edit, `ws restore`; `grep -rlF` the whole Claude config dir (jobs, projects), `claude logs`, `claude agents --json` and the CLI's `/proc/<pid>/cmdline`; expect no hit outside `claude-settings.json`. **Phase 1 exit criterion** (E7 is the manual version) | S | O |

**Acceptance.** With a fake `claude` recording argv: exactly one
`--settings <state/<id>/claude-settings.json>` and no var values; the file is
0600 with the resolved env; `restore` rewrites it first. Gated real-claude
e2e: a workspace var reaches the Bash tool; edit then restore gives the new
value; a tombstone makes it absent from the Bash tool (including a
daemon-provided name, through the unset hook). The ws runner and `ws shell`
see the same effective set. A canary secret appears in no stdout, stderr,
log, `workspace.toml`, `spawn.toml`, `vars.applied` or `state.json`, nor
anywhere in Claude's stores (task 1.12). A child spawned after a parent's
var was renamed does not get the old name (task 1.10).

### Phase 2: UI (desktop and web share the code). 4.5-15 agent-days, likely 9

From the UI report §1-§5; templates exist for each piece.

| # | Task | Size |
|---|---|---|
| 2.1 | Tauri commands `vars_list`, `vars_effective`, `vars_set` (value via the Runner's stdin, as `roles_add` passes its prompt, `roles.rs:75-173`), `vars_unset`, `vars_rm`. Register each in **three places**: `lib.rs` `generate_handler!`, `online/dispatch.rs` `COMMANDS`, and the `dispatch` match | S-M |
| 2.2 | `runner.rs` logs nothing (traced, §4.5), but `ws_error` (`runner.rs:163-184`) and `Runner::claude` (`:139-147`) echo stderr or argv into IPC replies. Add a Rust test that a failing `vars_set` (fake `ws` exiting 2 with a JSON error) returns a reply without the stdin canary. **Blocker for 2.1** merging | S |
| 2.3 | `api.ts` plus mocks (`desktop/test/tauri-mock.js`, `web-mock.js`); thunks following the `setEndpointToken` pattern (`settingsSlice.ts:353`) | S |
| 2.4 | Settings → "Environment variables" group: `SettingsGroup` union, `SettingsList`, `SettingsPane` branch. `DataTable` Name / Value / Kind / actions. Secret field copies `ModelsGroup.tsx:405-415` (write-only, "never shown again", empty keeps the value). Banner "Applies to agents started or resumed after the change" | M |
| 2.5 | Workspace detail → "Environment" tab (`EntryPane.tsx:523-527`). Effective view: Name, Value (`••••` for secrets), From (`Tag`: system / parent `<id>` / workspace; colours from tokens per `noLiterals`), State. Overridden rows struck through with `aria-label`; tombstones shown as "unset here". Row actions Edit, Reset to inherited (rm), Unset. A "changed since start" marker comes from `vars.applied` | M |
| 2.6 | New agent drawer → `Disclosure id="new-agent-advanced"`: rows Name / Value / Secret. `create_agent` passes them as stdin JSON, and ws writes them to the child's scope **before** start. Disabled when an environment is selected ("Set it on <env>") until phase 3 | S-M |
| 2.7 | Vitest (render, secret never shown after save, provenance, a11y), Rust arg and dispatch tests, screenshots in light, dark and phone | M |

**Acceptance**
- Every command works identically through Tauri and `/api/invoke`.
- No IPC response contains a secret value; a test checks with a canary.
- The UI matches `docs/ui` rules (tokens, Disclosure, a11y).

### Phase 3: remote and redaction. 2.25-7 agent-days, likely 4.5

| # | Task | Size |
|---|---|---|
| 3.1 | envproto ops `vars.*` with a version bump; values only on `set`; `redactError` on replies | M |
| 3.2 | The desktop transcript pane and `ws machine logs` redact the values of vars secrets for the workspace (ws-owned viewers only) | M |
| 3.3 | Cross-environment spawn warning (names only) | S |

### Not planned

- B and C for env. Reopen B in its own ADR if per-workspace daemons become a
  cost problem.

---

## 7. Test plan

| Level | Test | Proves |
|---|---|---|
| Unit (`internal/vars`) | table-driven merge: system / parent chain / workspace; tombstone at each level; set-again below a tombstone; empty value ≠ unset; secret vs plain conflict; reserved names (each family); name regex; size limits; mode > 0600 ignored with a warning naming only the file | §4.1-4.7 |
| Unit | `IsSecretName` agrees in tools, redact and config (one predicate) | §4.5 |
| Unit (`daemon/env_test.go`) | `RunnerEnv` layer order, tombstone deletes a base name, reserved still last, `WS_RUNNER_SECRET_NAMES` includes vars secrets | §3.5 |
| Unit (`claude/start_test.go`) | argv contains exactly one `--settings`, with a path; `CheckArgs` still refuses user `--settings` | §3.4.10 |
| CLI (fake claude, `pool_test.go` pattern) | start → file written, 0600, correct env; restore and restart → file rewritten before respawn; `ws vars set --system` rewrites every live workspace's file; `--keep-children` freezes | §4.8 |
| **Canary** | set a secret var `CANARY_TOKEN` to a random value at system, parent and workspace scope; run `ws vars list/effective --json`, `ws list --json`, `ws machine children`, `ws machine logs`, `ws -v claude` (stderr), spawn, restore; grep every stdout, stderr, `state/**` (except `*.secrets` and `claude-settings.json`), and the fake claude's recorded argv | §4.5 |
| Rust | `vars_set` passes the value on stdin, not in args; dispatch allowlist contains the new commands; `Runner` log redaction | §6 phase 2 |
| React | secret input cleared after save, never rendered; effective table provenance, strikethrough, tombstone; banner | §6 phase 2 |
| e2e (gated, real claude; nightly or manual, as ADR 0085 asks for sign-in checks) | settings-file var reaches the Bash tool; edit + `ws restore` → new value; tombstone → absent, including a daemon-provided name (unset hook); repo `.claude/settings.json` `env` with the same name → the ws value wins (N1); user and repo SessionStart hooks still run beside ws's (1.11) | E1-E2, E6, E8, §9 |
| **Canary, real claude** (gated; phase 1 exit criterion, task 1.12) | a secret var with a random canary through start, edit and restore; `grep -rlF` over the Claude config dir (jobs, projects), `claude logs`, `claude agents --json`, `/proc/<claude pid>/cmdline` → no hit outside `claude-settings.json` | E7 |
| Unit (`internal/cli`, fake claude recording env) | **stale-name strip**: parent started with `OLD_NAME`; `ws vars rm` (and a rename) on the parent scope; spawn a child from the parent's process env with a fresh overlay daemon → `OLD_NAME` absent from the env given to `claude` | §3.4 item 6 |
| e2e runner (`make e2e-runner`) | the fake runner prints env **names**; tombstoned name absent | §3.5 |
| Manual in the ws-online pod | shared-mode session gets workspace vars; overlay-mode session as well | §3.4.7 |

---

## 8. Risks and mitigations

| # | Risk | Likelihood / impact | Mitigation |
|---|---|---|---|
| R1 | **The model prints a secret** (runs `env`, echoes a token) into its transcript (`~/.claude/projects/**.jsonl`, `jobs/<id>/timeline.jsonl`) and `claude logs` (VERIFIED, empirical2 Q5) | Medium / high | Not preventable for Claude sessions. ws-runner tools are scrubbed (ADR 0066). Phase 3 redacts in ws-owned viewers. Docs: "a secret var is visible to the agent; scope it to the workspaces that need it", plus tombstones for subtrees. Prefer credential helpers (gh auth, git credential) over env tokens where possible. |
| R1a | **Command-line values are recorded**: `ws machine spawn --setenv NAME=VALUE` lands with its value in the agent's transcript and `timeline.jsonl`; `ws vars set NAME=VALUE` in shell history. A secret under a harmless name escapes the name check | Medium / high | Secrets only via stdin (`--secret`, `--secret-setenv`); guides say command-line values are not secret (§4.5, §4.9). Residual: an agent piping a literal into stdin still records it (R1 class). |
| R1b | **`/proc/<pid>/environ`** of every Bash-tool shell, hook, MCP server and ws-runner child holds the resolved secrets, readable by the same uid (as the daemon's already is) | Certain / medium | Not fixable without a sandbox; stated in the docs and the ADR, beside ADR 0066's "not a sandbox". |
| R2 | **Daemon env cannot change without a daemon restart**, and it leaks to every session. VERIFIED: names in this session's env include `WS_ONLINE_PASSWORD` (the ws-online login), via the pod's shared daemon | High / medium | The vars design does not rely on daemon env. Separately recommend that the ws-online entrypoint start the Claude daemon with an allow-listed env (new issue, §11). `ws restart` remains the only way to change daemon env. |
| R3 | **Two `--settings`**: a second flag silently replaces ws's (last wins, VERIFIED) | Low / high | Keep `CheckArgs` (`start.go:96-117`); a test asserts exactly one; roles and loops pass args through the same check. |
| R4 | **File permissions**: `claude-settings.json` or `*.secrets` readable by others; `.claude.json` trust file is 0600 too (ADR 0085 overlay table) | Low / high | Write with temp + rename at 0600; refuse to read looser modes (as `secrets.go:29`); test the mode. Writing does not touch `.claude.json`, so trust (#166) is unaffected. |
| R5 | **Drift on remote environments**: system vars differ per machine; a child spawned on a remote silently lacks the local parent's vars | Medium / medium | Spawn warning naming the dropped names; the UI labels which machine's Settings it edits; phase 3 ops. |
| R6 | Claude Code changes `--settings` path handling or settings-env precedence | Low / high | Gated e2e (§7); `minVersion` bump; fail closed (start error) if the file can't be written. |
| R7 | Live inheritance surprises: a parent edit changes a child at its next respawn | Medium / low | "Changed since start" marker; the banner in the UI; `--keep-children` freezes. |
| R8 | Old sessions keep inline JSON in `respawnFlags` and never get vars | Certain / low | `ws vars effective` warns "session predates vars; start a new agent". |
| R9 | ws-online has one user/password; anyone logged in can set env, which equals code execution on the host | Existing class (create_agent already allows it) | Document; no new auth model. |
| R10 | Overriding harness-provided names: settings env beats daemon values (VERIFIED, E1), so a user var could shadow pod config such as `TZ` | Medium / low | Effective view shows "overrides harness env" when the name exists in ws's own environ (best effort); reserved list covers the dangerous ones. |

---

## 9. Open questions for the owner (with my default) and items not verified

### Open questions

1. **Q1. Live vs snapshot inheritance?** Default: **live**, with eager
   materialization (§4.8).
2. **Q2. Separate `vars.toml`, or a `[vars]` table in config.toml for the
   system scope?** Default: **separate files** at both scopes, so one code
   path serves both and tombstones and secret markers stay out of the
   comment-preserving config editor.
3. **Q3. `[runner.env]`'s future?** Default: keep it as a runner-only layer
   below system vars and mark it superseded in docs. No automatic migration.
4. **Q4. Verb names.** Default: `ws vars list|effective|set|unset|rm`,
   `ws machine vars`, `spawn --setenv/--unsetenv`.
5. **Q5. Do secrets inherit to children by default?** Default (revised):
   **system** secrets reach every workspace; a **workspace** secret reaches
   descendants only if set with `--inherit` (§4.5). Alternative: all secrets
   inherit and a tombstone blocks them for a subtree.
6. **Q6. Lowercase names?** Default: allow `[A-Za-z_][A-Za-z0-9_]*`.
7. **Q7. PATH prepend support?** Default: no in v1, and `PATH` is reserved.
8. **Q8. Can agents set vars?** Default: only for children at spawn
   (`--setenv` for plain values, `--secret-setenv` with the value on stdin).
   Not on themselves.
13. **Q13. Reserved list: exact names or the whole `CLAUDE_CODE_*` family?**
    Default: exact names (§4.6), with a warning on other `CLAUDE_CODE_*`, so
    provider and limit settings stay possible.
14. **Q14. Breaking `[runner.env]` change from the unified secret predicate**
    (`OTEL_EXPORTER_OTLP_*HEADERS` becomes refused there, §4.5)? Default:
    accept it, with a changelog note.
9. **Q9. Cross-environment inheritance?** Default: no. Spawn warns, naming
   the dropped names.
10. **Q10. Should system vars also apply to `ws review` and loop agents?**
    Default: yes. They go through `startAgent`, and a loop run's parent chain
    is its loop root.
11. **Q11. File a separate issue for R2** (pod daemon env leaking
    `WS_ONLINE_*` secrets to agents)? Default: yes, after the owner confirms.
12. **Q12. Should ws vars beat a repo's `.claude/settings.json` `env`?**
    Default: yes, which is what `--settings` gives if N1 holds.

### Not verified (carry into the phase 1 spike or e2e)

| # | Item | Status |
|---|---|---|
| N1 | Precedence of `--settings` env vs project `.claude/settings.json` / `.local.json` vs user `~/.claude/settings.json` `env` for the same name | ASSUMPTION (Claude docs order) |
| N2 | Filtering of the real `CLAUDE_CONFIG_DIR`, `PATH` or `ANTHROPIC_API_KEY` set through settings env. Only custom `CLAUDE_*` / `ANTHROPIC_*` names were tested (pass, E1) | not tested; moot, because they are reserved |
| N3 | Unset via settings env: `null` does not unset (E3). `""` sets empty (E1). A SessionStart hook writing `unset NAME` to `CLAUDE_ENV_FILE` unsets for the Bash tool, not for hooks (E8) | VERIFIED (E3, E8). MCP servers: INFERRED not unset |
| N4 | `ps` showing inline `--settings` JSON while the CLI runs | INFERRED; moot with a path |
| N5 | Bash tool env after respawn | **VERIFIED** (E6), closed |
| N6 | Behaviour in a second config dir and daemon (overlay mode). All runs here were shared mode | **not run, still INFERRED** (settings are per session). I could not run it: a fresh `CLAUDE_CONFIG_DIR` needs the sign-in token from `secrets.env` in the `claude` env (`claude_config.go:134-160`), which I may not read or copy. `ws machine spawn` can do the sign-in for me, but it can't pass a `--settings` path until task 1.4. The pod e2e (§7) covers it |
| N7 | User-level settings `env` as a carrier for system vars | not needed by this design |
| N8 | `runner.rs` logging of stdin and argv | **VERIFIED** (read the code): no logging; two echo-into-reply paths (§4.5); task 2.2 tests them |
| N10 | Hot reload of the `--settings` file in a running session | **VERIFIED: none** (E5, in place and by rename, about 50 s each). Other settings sources (user, project) may be watched; not tested, and not used by this design |
| N11 | `--settings` hooks merging with user and repo hooks | ASSUMPTION; spike in task 1.11 |
| N9 | Whether desktop `claude attach` reaches overlay sessions (runner report §4) | INFERRED issue, out of scope |

---

## 10. Appendix: proposed ADR

> File: `docs/adrs/0091-workspace-environment-variables.md` (0090 is the
> latest on `aff689d7`; no open PR adds an ADR: the only open PR, #168, is a
> desktop wiki fix, and #167, also a desktop wiki fix, is merged).

```markdown
# 0091. Workspaces get environment variables at system and workspace scope, inherited live down the workspace tree, delivered to Claude Code through a ws-written settings file and to the ws runner through its daemon env

- Status: Proposed
- Date: 2026-12-06

## Context

### Problem

People want per-workspace environment variables (API endpoints, feature
flags, tokens), defaults for every workspace, and children that inherit their
parent's variables, all editable from the desktop and web UI, with secrets
never printed or logged by `ws`. Today a `claude --bg` session ignores the
environment of the `claude` command that starts it, so `ws` has no way to give
one workspace's agent a variable. How should `ws` store, resolve and deliver
workspace variables for both runners, through restore and restart?

### What a solution needs

1. A variable reaches the agent's tools (Claude Code Bash tool, ws runner
   tools) and `ws shell`, for both runners, in overlay and shared mode.
2. It survives `ws restore`, `ws restart` and a respawn `ws` didn't drive.
3. Secret values never appear in argv, Claude Code's job `state.json`,
   `ws` logs, `ws` JSON output or desktop IPC replies.
4. Precedence system < parent chain < workspace, with a defined unset.
5. No new daemon, and no change to how sessions are started beyond what `ws`
   passes to `--settings`.

### Relevant facts

- A new `claude --bg` session and a `claude respawn` get neither the CLI's
  environment nor any custom variable from it; settings `env` reaches the
  Bash tool[^empirical].
- `--settings` with a file path: the job's `respawnFlags` keep only the path;
  the file is read again on respawn, so edits and removed names apply; an
  `env` value overrides the daemon's value of the same name; `null` doesn't
  unset it; `""` sets it empty; `CLAUDE_*`/`ANTHROPIC_*` names pass[^path].
  A running session does not re-read the file; a respawn does, for hooks
  and the Bash tool. A canary value set only in the file was found nowhere
  in Claude Code's config dir, `claude logs` or `claude agents --json`[^path].
  All of this was measured in shared mode only.
- A SessionStart hook that writes `unset NAME` to `CLAUDE_ENV_FILE` removes a
  daemon-provided variable from the Bash tool (not from hooks), also after a
  respawn[^path].
- Two `--settings` flags don't merge; the last wins[^empirical]. `ws` already
  passes one (`internal/claude/start.go:81`) and refuses another in user
  arguments (ADR 0024).
- The ws daemon rebuilds a runner's environment at every start and resume
  (`internal/daemon/env.go`, ADR 0068).
- An overlay is wiped at start and the base is never written (ADR 0085).

## Decision

We will add variables at two scopes, system (`CONFIG_DIR/vars.toml` and
`CONFIG_DIR/vars.secrets`) and workspace (`state/<id>/vars.toml` and
`state/<id>/vars.secrets`), all mode 0600. An entry is a plain value, a
secret (value only in `*.secrets`), or a tombstone.

The effective set is resolved per name, nearest scope first: workspace, then
parent, …, root, then system. A tombstone removes the name for its scope and
descendants; an empty value is a value. Names reserved by `ws` (`WS_*`,
`CLAUDE_CONFIG_DIR`, `CLAUDECODE`, `CLAUDE_CODE_OAUTH_TOKEN`,
`CLAUDE_JOB_DIR`, `CLAUDE_PID`, `CLAUDE_ENV_FILE`, `CLAUDE_BG_*`,
`ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, `PATH`, `HOME`, `PWD`, `SHELL`,
`USER`, `LOGNAME`, `LD_*`, `DYLD_*`) are refused; other `CLAUDE_*` and
`ANTHROPIC_*` names are allowed with a warning. Names matching the shared
secret predicate are forced secret. System secrets reach every workspace; a
workspace's secret reaches its descendants only when set with `--inherit`.

Inheritance is live: the set is resolved again at every start, restore and
respawn. Every edit rewrites the materialized output of the workspaces it
affects. `ws rm --keep-children` freezes the removed ancestors' contribution
into the child.

Delivery:
- Claude Code: `state/<id>/claude-settings.json` (0600) holds
  `worktree.bgIsolation`, the resolved `env`, and a SessionStart hook that
  writes `unset <names>` to `CLAUDE_ENV_FILE` for tombstoned names; `ws`
  passes `--settings <path>` as its only `--settings`, and rewrites the file
  before `claude --bg` and before every respawn it drives. Before running
  `claude`, `ws` strips from its environment the caller chain's current
  variable names, the names recorded as applied at the caller's last start,
  and the workspace's tombstones, so a parent's stale variables cannot reach
  a child through a freshly started overlay daemon.
- ws runner: the daemon's `RunnerEnv` inserts the layers above `[runner.env]`
  and below its reserved names, deletes tombstoned names, and adds secret
  names to `WS_RUNNER_SECRET_NAMES`.
- `ws shell`: the resolved set is added to the session environment.

People use `ws vars list|effective|set|unset|rm` (secret values on stdin
only); agents use `ws machine vars`, `ws machine spawn --setenv/--unsetenv`
(plain values, which are recorded in the agent's transcript) and
`--secret-setenv NAME` (value on stdin). Remote environments resolve from
their own stores; values never ride on spawn.

### Why this option

1. Reaches the tools for both runners: for Claude Code's Bash tool and hooks
   this was verified in shared mode, at first start and after a
   respawn[^path]. Overlay mode (a second config directory and daemon) is
   inferred to behave the same, since settings are per session, but was not
   measured. The runner path is `ws`'s own `cmd.Env`.
2. Survives restore and restart: the file is re-read on respawn, not while
   the session runs[^path]; the runner env is rebuilt on resume.
3. Secrets: only a path reaches argv and `state.json`, and no copy of a value
   was found in Claude Code's stores[^path]. Weak points: the agent itself can
   read and print its environment; plain values typed on a command line are
   recorded in transcripts or shell history; every child process's
   `/proc/<pid>/environ` holds the values for the same user. `ws` can redact
   only the outputs it owns (ADR 0066), and is not a sandbox.
4. Precedence and unset are defined in `ws`. Weak point: on Claude Code in
   shared mode a tombstone removes a variable the daemon's own environment
   provides only for the Bash tool (through `CLAUDE_ENV_FILE`), not for hooks
   or MCP servers[^path]; the effective view says so.
5. No new process; the session start differs only in `--settings` taking a path.

## Alternatives

### Inline `--settings` JSON

**Pros**: no file to manage. **Cons**: values are stored in `state.json`
`respawnFlags` and visible in argv[^empirical].

### Project `.claude/settings.local.json` in the workspace

**Pros**: verified to work and to re-read on respawn[^empirical]. **Cons**:
writes inside the repo, where it could be committed; breaks "ws writes nothing
inside a workspace".

### Per-workspace Claude daemon environment

**Pros**: no settings change. **Cons**: doesn't exist in shared mode; frozen
until the daemon restarts; costs a daemon per workspace (ADR 0085).

### ws supervises `claude` directly

**Pros**: `ws` owns `cmd.Env`; no Claude job store. **Cons**: large (attach,
status and permission-prompt parity); trust dialog risk; needs its own ADR
under ADR 0071.

### ws runner as the default agent

**Pros**: tool scrub and redaction exist. **Cons**: no Anthropic provider;
parity gaps; contradicts ADR 0071.

## Consequences

Easier: per-workspace tokens and endpoints; one resolver for every runner; a
single secret-name predicate replaces three lists. Harder: every vars edit
fans out file writes over live workspaces; old sessions (inline JSON in
`respawnFlags`) don't get variables until started again. Checked by a
canary-secret test over every output path (a gated real-Claude canary over
Claude Code's stores is a phase 1 exit criterion), a test that argv holds
exactly one `--settings` (a path), a test that a parent's renamed variable
doesn't reach a new child, and a gated real-Claude e2e of the
reach-and-respawn behaviour. Unverified: precedence of `--settings` env over
a repo's or the user's settings `env`; whether `--settings` hooks merge with
the user's and the repo's hooks; overlay-mode behaviour (only shared mode was
measured).

## References

[^empirical]: Measured 2026-12-06 in the ws-online pod (linux), Claude Code 2.1.337, shared daemon, model haiku: sessions started with custom variables on the `claude --bg` CLI, with `.claude/settings.local.json` `env`, with inline `--settings` `env`, and with two `--settings` flags; respawned after edits; env read from the Bash tool output in `claude logs`, a SessionStart hook, and `/proc/<pid>/environ`; `state.json` keys inspected by name. Report `envstudy-empirical2` in the env-vars study.
[^path]: Measured 2026-12-06, same pod and version: `claude --bg -n envtest-design-1 --settings <0600 file> --model haiku` with an `env` block and a SessionStart hook logging variable names; `respawnFlags` printed; file edited (value changed, name removed, `null` set) between `claude stop` and `claude respawn`, three respawns. Then sessions `envtest-hot-1` and `envtest-envfile-1`: the file edited in place and replaced by rename while a session ran (no effect until respawn), a Bash-tool probe after a respawn typed through `claude attach`, a random canary grepped for (file names only) across Claude Code's config dir, `claude logs`, `claude agents --json` and the CLI's cmdline, and a SessionStart hook writing `unset` lines to `CLAUDE_ENV_FILE`. See `docs/design/env-vars/report.md` §3.2, E1-E8.
```

---

## 11. Related issues

| Issue | State | Relation |
|---|---|---|
| [#166](https://github.com/bobcob7/workspaces/issues/166) Agents sometimes start untrusted on create, spawn or after reboot | OPEN | Background only. The settings file does not touch trust (§5 A/T). An untrusted cwd fails before env matters. Option B would make trust failures harder to see. The empirical runs hit the same refusal in a scratch dir (VERIFIED, empirical2 Setup). |
| [#115](https://github.com/bobcob7/workspaces/issues/115) Overlay agents lose the secrets.env sign-in token and `WS_CONFIG_DIR` after restart / restore / continue | CLOSED | The precedent for "env must be rebuilt on every Pool call" (`pool.go:68-83`). The vars design avoids the same class of bug by keeping env in a file that Claude re-reads. |
| [#118](https://github.com/bobcob7/workspaces/issues/118) Overlay agents get the wrong stale flag | CLOSED | Adjacent: overlay daemon lifecycle, which the vars design does not depend on. |
| [#123](https://github.com/bobcob7/workspaces/issues/123) Supervisor can start a second runner after a daemon restart | CLOSED | Adjacent: `RunnerEnv` is built in the same `spawn`. |
| (new, proposed; not filed) The ws-online pod's Claude daemon env exposes `WS_ONLINE_*` login secrets to every agent | — | R2 / Q11. I did not file it, because filing is an outward action for the owner to confirm. I found no duplicate after searching "environment variable", "secrets.env", "providerEnv", "settings.json", "WS_ONLINE_PASSWORD" and "runner.env". |

No existing issue asks for workspace environment variables (same searches).

---

## Changes since review

Review: `envstudy-review-e92be1a1` (CHANGES_REQUESTED). How each item was
handled:

| Item | Handling |
|---|---|
| 1. Stale-name strip | §3.4 item 6: the strip now covers the union of the chain's current names and the caller's `vars.applied` names, and the reason is spelled out. Test added (§7 row, task 1.10). Task 1.4 and the ADR Decision are updated. `vars.applied` keeps names (§4.8). |
| 2. Missing leak paths | §4.5 has a new "Known leak paths" list: transcripts and shell history for command-line values (new `--secret-setenv` with stdin; guides say `--setenv` values are not secret); `/proc/<pid>/environ` of every child. R1a and R1b added. Claude job and transcript dirs: **ran a canary (E7, VERIFIED)** over all of `~/.claude`, `claude logs`, `claude agents --json` and cmdline, with no hit. The gated real-claude canary is now task 1.12 and a phase 1 exit criterion. Desktop: **traced `runner.rs`** (N8 VERIFIED): no logging, but `ws_error` and `Runner::claude` echo stderr and argv into IPC replies. Task 2.2 now tests this and blocks 2.1. |
| 3. Overlay mode / Bash after respawn | Bash tool after respawn **run** (E6, VERIFIED; N5 closed). Overlay mode **not run**: it needs the sign-in token from `secrets.env` in `claude`'s env, which I may not read, and `ws machine spawn` can't pass a `--settings` path yet. It stays INFERRED (N6). §1, §5 A and ADR "Why this option" 1 now say "verified in shared mode; overlay inferred". |
| 4. Reserved list | §4.6: `CLAUDE_CODE_*` is replaced by `CLAUDE_CODE_OAUTH_TOKEN` (the only one ws uses, VERIFIED by grep), plus `CLAUDE_ENV_FILE`. Other `CLAUDE_CODE_*` names are allowed with a warning. The `WS_*` list is regenerated from non-test code (adds `WS_FORGEJO_TOKEN_*`, `WS_LOOP_*` and others). Q13 added; the ADR is updated. |
| 5. Real unset | §4.4 evaluates U1 (`null`/`""`, rejected), U2 (`CLAUDE_ENV_FILE` hook, **tested E8**: unsets for the Bash tool, also after respawn, not for hooks; adopted as task 1.11) and U3 (drop from the overlay daemon env; adopted in 1.4, overlay only). Scorecard and ADR updated. |
| 6. Size estimates | §6 now has explicit ranges per size and a table summed from the task tables: phase 1 5.75-19 (likely 11.5), phase 2 4.5-15 (9), phase 3 2.25-7 (4.5), total 12.5-41 (25). §1, §5 A and the scorecard (A is now L) match. |
| 7. Header and stale facts | Header at `aff689d7`, with the diff since `77f76bf7` checked (desktop wiki files only). The §10 note now says #167 is merged and #168 is open. |
| 8. Hot reload | **Tested (E5, VERIFIED):** a running session did not pick up an edit, whether in place (same inode) or by rename, within about 50 s each. It picked up the edit only after respawn (E6). Recorded in §3.1, §3.2, §4.2, §4.8 and N10. The banner "applies after restart" and the `vars.applied` logic stand. |
| Optional: overlay race (§3.1) | Added to the ADR 0085 contradiction note. |
| Optional: temp + rename | Kept; E5 shows no watching (§4.2). |
| Optional: HMAC in `vars.applied` | Dropped. Names plus a plain SHA-256 instead (§4.8). |
| Optional: secrets inherit by default | Changed: system secrets reach every workspace; workspace secrets inherit only with `--inherit` (§4.5, Q5, ADR). |
| Optional: unified predicate | §4.5 table of the three rules and the union; behaviour changes listed (`*_KEY` now scrubbed in tools; `OTEL_*HEADERS` refused in `[runner.env]`, Q14). |
| Optional: R2 names | Already in R2; unchanged. |

Experiment hygiene: sessions `0a92eac9` and `61efa461` (`envtest-*`) are
stopped and removed with `claude rm`. Their scratch dirs, transcript dirs and
settings files are deleted. Only names, counts and `set`/`unset` markers were
printed; the canary value was never printed.
