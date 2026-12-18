# Ask Phase 0: latency baseline (T6)

Measured on 2026-12-14 (17:12-17:20 UTC) in the `ask-phase0-t6-impl` workspace.
`claude --version` 2.1.346; Sonnet for the Ask-like sessions (`--model sonnet`),
Haiku for measurement 1; `ws` built from this branch (`v0.9.3-0.20261214170236-e679a5ee9719`);
pod load average 7-13 (per sample in `baseline.jsonl`, 1-minute value 7.0-13.3).
Scripts: [`scripts/smoke/ask/baseline.sh`](../../../scripts/smoke/ask/baseline.sh)
and [`baseline-dialog.mjs`](../../../scripts/smoke/ask/baseline-dialog.mjs). Five samples per row,
one session at a time, all raw values below. Times are milliseconds.

## Method

- **Ask-like sessions** (rows m2, m2auto, m3b): direct `claude --bg -n b-<row>-<i> --settings '{"worktree":{"bgIsolation":"none"}}' "<prompt>" --model sonnet ...` in a non-git scratch directory holding `git archive 81ea4cc7` (the merge commit of PR 181; the directory has the files but **no `.git`**, because a git root is a trust boundary, so `git log/show/blame` have no history to read). The prompt is the template in `ask.rs` `prompt()`, read from the source by the script, for `bobcob7/workspaces#181`.
- **m2: the real Ask argv as `ask.rs` builds it now**: `--permission-mode default --allowedTools <11> --disallowedTools <13>`.
- **m2auto (extra, labelled)**: the same without `--permission-mode` (auto mode; the transcript shows `permission-mode` lines `auto` only).
- **m3b**: m2's argv plus `--append-system-prompt "This is a latency measurement session. The Outline handbook has already been read for this session by the person who started it; do not fetch it."` **This tells the measurement sessions to skip the user's handbook rule, and only for these measurements.**
- Marks come from the transcript's `timestamp`s, in ms after the first `user` entry (`prompt_at`): `first_token` first assistant text; `handbook_done` result of the first `mcp__outline__fetch`; `first_work` first tool call after it that is not ToolSearch or an Outline call; `first_answer` the last assistant text once the session is done (`-` when parked: the session had not answered). A session that parks is stopped as soon as `claude agents` reports `waitingFor` (never waited the 5-minute cap).
- **m1**: `ws machine spawn --name b-start-<i> github.com/bobcob7/workspaces@81ea4cc7... -- "Reply with exactly: ok" --model haiku`, wall time of the spawn command, and `workspace_ready - ws_started`, `session_started - workspace_ready` from `$WS_CONFIG_DIR/state/<id>/timings.json` (T1). The repo was already in the local cache.
- **m4**: Vite (port 1437; port 1420 was held by another workspace's server) plus Playwright 1.65.1 Chromium (headless shell), `desktop/test/tauri-mock.js`, `reviews_ask` delayed 3600 ms, a fresh browser context per sample. **This is Chromium with a mocked IPC, not the Tauri webview (the pod has no display).**


### m2: Ask-like session, real argv (real argv, --permission-mode default)

| i | settled | first_token ms | handbook_done ms | first_work ms | first_answer ms | parked at | parked after ms |
|---|---|---|---|---|---|---|---|
| 1 | waiting:permission prompt | 1429 | - | - | - | next call (not in transcript) | 1597 |
| 2 | waiting:permission prompt | 1452 | - | 2092 | - | next call (not in transcript) | 4036 |
| 3 | waiting:permission prompt | 1661 | - | - | - | next call (not in transcript) | 1718 |
| 4 | waiting:permission prompt | - | - | - | - | next call (not in transcript) | 0 |
| 5 | waiting:permission prompt | 1725 | - | - | - | next call (not in transcript) | 1828 |
| median | | 1556.5 | - | 2092 | - | - | 1718 |
| max | | 1725 | - | 2092 | - | - | 4036 |

### m2auto: extra row, auto mode (no --permission-mode (auto))

| i | settled | first_token ms | handbook_done ms | first_work ms | first_answer ms | parked at | parked after ms |
|---|---|---|---|---|---|---|---|
| 1 | done | 1592 | 3662 | 5950 | 26330 | - | - |
| 2 | done | 1552 | 4248 | 9537 | 26485 | - | - |
| 3 | done | 1738 | 7354 | 9915 | 30136 | - | - |
| 4 | ended:blocked | 1692 | 7221 | 11321 | 24448 | - | - |
| 5 | done | 1765 | 7019 | 9716 | 30406 | - | - |
| median | | 1692 | 7019 | 9716 | 26485 | - | - |
| max | | 1765 | 7354 | 11321 | 30406 | - | - |

### m3b: measured without the handbook (real argv, default mode, handbook skipped)

| i | settled | first_token ms | handbook_done ms | first_work ms | first_answer ms | parked at | parked after ms |
|---|---|---|---|---|---|---|---|
| 1 | done | 17699 | - | 1371 | 17699 | - | - |
| 2 | done | 23779 | - | 1574 | 23779 | - | - |
| 3 | ended:blocked | 18145 | - | 1633 | 18145 | - | - |
| 4 | ended:blocked | 17815 | - | 1338 | 17815 | - | - |
| 5 | done | 22809 | - | 1785 | 22809 | - | - |
| median | | 18145 | - | 1574 | 18145 | - | - |
| max | | 23779 | - | 1785 | 23779 | - | - |

### m1 (ws machine spawn, haiku)

| i | spawn wall ms | workspace_ready - ws_started | session_started - workspace_ready |
|---|---|---|---|
| 1 | 1760 | 1328 | 387 |
| 2 | 1859 | 1332 | 469 |
| 3 | 1748 | 1280 | 421 |
| 4 | 1919 | 1347 | 526 |
| 5 | 1748 | 1282 | 420 |
| median | 1760 | 1328 | 421 |
| max | 1919 | 1347 | 526 |

### m4 (Chromium + mocked IPC)

| i | dialog_painted - t0 ms (app) | click resolves to dialog visible ms (Playwright) |
|---|---|---|
| 1 | 31 | 4 |
| 2 | 30 | 4 |
| 3 | 32 | 4 |
| 4 | 30 | 4 |
| 5 | 31 | 4 |
| median | 31 | 4 |
| max | 32 | 4 |

### 3a derived: first_answer - handbook turn (rows that did not park)

| row | i | first_answer | handbook turn | derived |
|---|---|---|---|---|
| m2auto | 1 | 26330 | 3662 | 22668 |
| m2auto | 2 | 26485 | 4248 | 22237 |
| m2auto | 3 | 30136 | 7354 | 22782 |
| m2auto | 4 | 24448 | 7221 | 17227 |
| m2auto | 5 | 30406 | 7019 | 23387 |
| median | | 26485 | 7019 | 22668 |

## What the numbers say

1. **With the real Ask argv (`--permission-mode default`) every sample parked on a permission prompt (5 of 5, 5 of 5 again in the first run), 1.6-4.0 s after the prompt, right after the ToolSearch for the handbook.** The next call (not in the transcript until approved; it is the `mcp__outline__fetch` in the handbook rule) is not in the allow list. So in default mode the session waits for a person before it does anything: there is no first answer to measure, and the handbook turn is not a latency cost but a hard stop. (`claude agents --json` says only `waitingFor: "permission prompt"` and does not name the tool; "the Outline fetch" is an inference from the order of events.) Do not ship `--permission-mode default` for Ask without allowing the handbook tools or accepting the park; this agrees with the T7 hold-back.
2. **Handbook turn, auto mode (m2auto, 5 samples):** `handbook_done` median **7.0 s** (3.7-7.4 s) after the prompt; work starts at a median 9.7 s. Derived `first_answer - handbook_done` (3a): median 22.7 s, against a median first answer of 26.5 s.
3. **Handbook skipped, measured (3b):** first answer median **18.1 s** (17.7-23.8 s), against 26.5 s in auto mode with the handbook, so the handbook turn costs about 8 s of a 26 s first answer. Caveat: m3b ran in default mode and m2auto in auto mode, and the sessions read different amounts of the PR, so (a) 22.7 s and (b) 18.1 s agree only roughly. Single day, single PR, load 7-13.
4. **Click to ready for input:** the app's own `dialog_painted - t0` is a median **31 ms** (30-32), and Playwright sees the dialog visible a median 4 ms after `click()` resolves (the mock's `ipc_returned` is the 3600 ms delay, by construction). The real part of "click to ready" is the `ws claude` start: spawn wall time median **1.8 s** (1.7-1.9 s), of which workspace creation 1.3 s and the Claude start 0.4 s. That is well under 5 s with a warm repo cache and a quiet network; a cold cache or a large clone is not measured here, and the Tauri webview and `ws claude` as the desktop runs it (not `ws machine spawn`) add some tens of ms. **Decision input: yes, click to ready for input stays under 5 s in this pod, median about 1.9 s; first answer is 18-26 s later and the handbook turn is about 7 s of that (auto mode).**
5. `ended:blocked` happened in m2auto sample 4 and m3b samples 3 and 4 (an auto-mode or deny-list denial late in the session); those samples still answered, and are kept.

## Not run / limits

- No 3a derivation from m2 (all parked). 3a uses the m2auto rows, whose `first_answer`/`handbook_done` are in the 3a table.
- No `.git` in the scratch checkout (see Method), so history commands in the prompt (`git log`, `blame`) had nothing to read.
- The Tauri webview and the real `reviews_ask` command were not measured.
- The m2 rows are a second run (the first run's 5 samples parked the same way but lacked the `parked_after` field); the m1 rows are a rerun after a script fix. Five `b-start-*` hidden child workspaces from the first m1 run are still listed under this workspace: the script stopped their sessions before `ws machine rm`, which then cannot stop them (fixed in the script). They are removed with this workspace.
