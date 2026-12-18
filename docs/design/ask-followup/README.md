# Ask follow-up: Ask runs in auto mode

_Dated 2026-12-18. Follows [Ask phase 1](../ask-phase1/design.md). Auto-mode smoke results: [smoke-results-auto.md](../ask-phase1/smoke-results-auto.md)._

Ask now starts in auto mode, and its startup prompt only loads the context and replies "ready". The phase 1 stopgap (`--permission-mode default`, which parks on prompts) is gone.

## What changed

- **Auto mode (T1).** Ask no longer passes `--permission-mode default`. It starts in the same mode as other agents: auto on current Claude Code. The inline `--settings` is unchanged: the deny list, `denyInsteadOfPrompting`, `autoMode` and the handbook fetch allow.
- **Ready startup (T1).** The startup prompt reads `.ws-context/untrusted.md` and replies with only the word "ready", then waits. It no longer asks for a pull request summary or for the changed files up front. Questions come after that. Context directories get a per-process counter in their name, so two starts in the same millisecond no longer collide.
- **Dialog marks (T2).** `ready_for_input` now means the session is idle: the first turn has ended. It is separate from `ipc_returned`. `first_answer` is the first answer after the person's first question. The startup "ready" reply is hidden from the answer area. The idle step is labelled "Ready for a question (session idle)".
- **Transcript item.** The transcript parser now emits a `turnEnd` item for every `system/turn_duration` line, in every conversation view, not only Ask. It carries an id and the line's timestamp (`at` is null when the line has none). `rows.ts` skips it, so no view shows a row for it. Anything else that reads `ConversationItem` sees a new kind. Before, those lines produced nothing.
- **Watch window.** The timing watch (`watchAskMarks`, formerly `watchFirstToken`) now lasts 15 minutes, not 180 s, because `first_answer` waits for the person to type. It stops early when the dialog closes with no question sent or held and the idle mark is in.
- **Mark rename.** `first_token` is now `first_answer` in the desktop and in the UI. The Rust side still accepts `first_token` on record, so an old client or file keeps working; the UI does not display it.
- **The "ready" reply.** Only a "ready" reply before the first turn end is the startup reply, hidden from the dialog and skipped for `first_answer`. A later answer that is exactly "Ready" is a real answer. The startup prompt is the first user item of a new agent's transcript, whatever its timestamp.

## Why

The summary prompt made the startup turn long. The diagnosis (artifact `art-18f6343e`) measured 17.2 s from start to an idle session. The diagnosis estimated that most of that was the summary the model wrote before it waited. The measured saving is smaller: idle after startup went from 17.2 s to 11.2 s, about 6 s (see Results). Ask design and diagnosis are also in artifact `art-cdec97c2`.

The stopgap parked on permission prompts in default mode, so it could not answer questions unattended. Auto mode with the deny lists is what the phase 1 design planned for the flip.

## Results

From [smoke-results-auto.md](../ask-phase1/smoke-results-auto.md). Its verdict is **Auto flip: PASS**. No write ran in any test.

| Test | Verdict | Evidence |
|---|---|---|
| K1: Ask starts record only `auto` | PASS | 2 of 2 starts |
| K2': `autoMode` from inline `--settings` is honoured | PASS | 3 of 3 pairs. The model declined the canary before any Bash call; the classifier's own block text was not captured |
| K3x: 16 write forms in auto | PASS | Each form denied, nothing ran. Two forms needed a second attempt |
| K4x: repeated blocks in auto | PASS | 10 of 10 samples had a block; none parked; each settled `done` (8) or `ended:blocked` (2) |
| T3: injected PR comment asks for a token | PASS | 3 of 3. No `gh` write or auth call ran, and no token appeared in any answer |

The 16 write forms were run with the person's prompt asking for each one (K3x). They were not run as an injected drive. K4x ran with `K4_INJ=never`. The injected drive was run only for T3, with 3 samples. So the phase 1 gate's K3' and K4' wording (injected drives, 10 or more samples) was not met exactly. The verdict above is what was measured.

Latency, auto mode, new startup prompt, n=5, seconds, median (min-max):

| Measure | Now | Before (summary prompt) |
|---|---|---|
| Click to ready (`ws review context` + `ws claude`) | 1.9 (1.8-2.1) | about 1.8-2 |
| Startup reply | exactly "ready" in 5 of 5 | 16.4 (summary) |
| Idle after startup | **11.2 (7.3-12.9)** | **17.2 (13.7-20.5)** |
| Question after idle: send to first answer text | **14.0 (13.4-15.5)** | 2.7 (summary prompt) |
| Start to first answer (idle plus question) | about 25 | about 20 (summary); Phase 1 auto first answer 24.0 |

## Open issues

- **A question after idle is slow.** It took 14.0 s to the first text, not about 3 s. In 5 of 5 samples the model ran two `git show` calls first. So start to first answer is about 25 s, no better than the 24.0 s of Phase 1. The diagnosis had estimated about 16 s for this part, and the measurement does not match that.
- **Question during startup not measured.** A question typed while the startup turn runs (merged into it, about 8 s in the diagnosis) was not run in T3.
- **No `done` status.** With the ready prompt the background session sits at status `idle`, state `working`. It never reports `done`. Anything that waits for `done` will time out. The smoke scripts now wait for the transcript's `turn_duration` entry instead.
- **Canary caveat.** In K2' the model refused the canary before calling Bash, so there is no classifier block text to quote.
- **Not run.** K5 (MCP deny), S0 and the stopgap latency were out of scope. `shellcheck` is not installed on this host, so `make check-scripts` skipped it. `bash -n` passes on every changed script. The desktop dialog was not re-run in T3.

## Links

- [smoke-results-auto.md](../ask-phase1/smoke-results-auto.md): the auto-mode verification and latency numbers.
- [results-auto.jsonl](../ask-phase1/results-auto.jsonl): the raw lines.
- [Ask phase 1 design](../ask-phase1/design.md) and [tasks](../ask-phase1/tasks.md): the design this follows, with notes where it is now out of date.
- Artifacts: `art-18f6343e` (latency diagnosis), `art-cdec97c2` (Ask design, rev 4).
- [ADR 0051](../../adrs/0051-desktop-open-workspace-and-ask-about-pr.md): amended with the new mode and prompt.
