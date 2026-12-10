# Review conversations: requirements

This file says what the redesigned "Ask Claude" and the new conversation
tracking must do. It lists the people involved and their jobs, numbered
functional requirements (FR-n) and non-functional requirements (NFR-n), the
non-goals, and the questions the owner must answer. The evidence behind each
item is in [research.md](research.md). The options that meet these
requirements, and the recommendation, are in [proposals.md](proposals.md).
The one-page entry point is [summary.md](summary.md).

Status: Draft for review, revised after critique, 2026-12-10

## 1. Goals

1. **Fast, non-stalling Ask.** Ask Claude opens a dialog at once, streams the
   first answer quickly, and runs in Claude Code auto mode
   (`--permission-mode auto`) so it never waits on a permission prompt.
2. **Tracked conversations.** The review system tracks threads on findings and
   on the PR, from people and agents, so a workspace user can ask Claude to
   explain a comment, propose or apply a fix, draft a reply, and see each
   thread's state.

## 2. Personas and jobs

| Persona | Who | Jobs to be done |
|---|---|---|
| **P1 Author** | The person who owns the PR and runs the desktop app | "When a reviewer comments, help me understand what they mean, fix it, and answer them, without leaving the app." "Show me which threads still wait on me." |
| **P2 Reviewer** | A person who reviews someone else's PR in the app | "Ask quick questions about the change before I comment." "See what the author said back to my findings." |
| **P3 Review agent** | A `ws review` profile subagent | Posts findings. Later, sees replies to its findings when the PR is re-reviewed, so it does not repeat a point that was answered. |
| **P4 Fix agent** | An agent started by "fix" on a finding | Gets the thread as context. Its result (commit sha) is linked back to the thread. |
| **P5 Other commenters** | Humans, bots (Copilot, CodeRabbit) and other people's agents on the forge | Not users of `ws`. Their text is untrusted input. |
| **P6 Orchestrating agent** | An agent that runs `ws review` for its child's PR (ADR 0039) | Reads thread state as JSON; never posts to the forge itself. |

## 3. Functional requirements

### Ask Claude

- **FR-1** Clicking Ask Claude opens a dialog for that PR at once. The dialog
  shows progress (workspace, session, reading) until the first token arrives.
- **FR-2** The dialog streams the answer as it arrives, and has a message box
  for follow-up questions in the same session.
- **FR-3** The first message carries the PR context the app already has or can
  fetch cheaply: title, body, the diff (or its file list and stats when it is
  large), review findings and decisions for this head, and the thread or
  threads in scope. The agent does not need tool turns to see them.
- **FR-4** Ask can be opened on three scopes: the PR, one finding, or one
  thread. The scope sets the context and the starting question.
- **FR-5** Ask runs in Claude Code auto mode with prompts turned into denials
  (`--permission-prompts none` or `denyInsteadOfPrompting`). It never waits on
  a permission prompt.
- **FR-6** A denied action shows in the dialog as one line: what was denied and
  why. The user can rephrase or start a fix agent instead.
- **FR-7** Reopening Ask on the same PR head resumes the same conversation
  when it exists, instead of starting a new workspace. Within the 15-minute
  idle window (`internal/cli/headless_start.go:26`) the session is still
  running and gets the message directly; after it, `ws` restarts it with
  `--resume` in the same workspace (kept per Q6), with a cold prompt cache.
  NFR-3 applies only within the idle window.
- **FR-8** The user can stop the session and remove its workspace from the
  dialog.
- **FR-9** A one-click "Open in Agents" keeps today's path to the full
  Conversation tab.

### Conversations

- **FR-10** Each finding that was posted, and each forge review thread or PR
  comment, is a **thread** with a stable local id.
- **FR-11** A thread records: scope (finding, file line, file, or PR), the
  original anchor (sha, path, lines, quoted hunk), the current anchor and its
  state (`current`, `outdated`, `lost`), status (`open`, `resolved`), who
  resolved it and how, whose turn it is, and an ordered list of comments.
- **FR-12** Each comment records its author (person, agent, or bot; forge
  login; `ws` workspace if any), body, time, forge id if synced, and origin
  (`local`, `forge`).
- **FR-13** `ws` reads forge threads back for a PR: GitHub review threads with
  `isResolved` and `isOutdated`, GitHub issue comments on the PR, and Forgejo
  review comments. New comments since the last sync are marked unread.
- **FR-14** Threads link to findings. A posted finding's forge comment id maps
  to its finding id, so replies on the forge appear under the finding.
- **FR-15** Threads carry across PR heads. When a new head is pushed, open
  threads are kept and their anchors re-checked (FR-11 anchor state).
- **FR-16** **Explain**: Claude explains a thread in place (what the commenter
  asks, which code it is about, whether it still applies at this head). The
  explanation is stored on the thread as a local note, not posted.
- **FR-17** **Draft reply**: Claude drafts a reply. The draft is shown, editable
  and labelled as AI-drafted. It is posted only when the user clicks Post.
- **FR-18** **Propose fix**: Claude proposes a change as a diff. **Apply fix**
  commits it in a fix workspace (ADR 0041 fix agent). The commit sha is linked
  to the thread. Nothing is pushed without a user click.
- **FR-19** **Resolve**: the user resolves a thread with a reason (`addressed`,
  `won't fix`, `not valid`, `answered`). Resolving needs a reply or a reason.
  Where the forge supports it, the resolve is synced; otherwise it is local and
  marked "not synced".
- **FR-20** Reopen: a resolved thread reopens on a new comment from someone
  other than the resolver, or by hand.
- **FR-21** Lists and counts per PR: *waiting on me*, *unread*, *open*,
  *resolved*, *outdated*. The Reviews pane shows them per PR.
- **FR-22** CLI: `ws review threads …` verbs give the same data as JSON for
  agents (P3, P6), and let a person reply, resolve and sync from a terminal.
- **FR-23** Re-reviews get the open threads as context, so a profile does not
  repeat a finding that was answered or won't-fixed.
- **FR-24** A fix agent started from a thread gets the thread as context, and
  its result is recorded on the thread.

## 4. Non-functional requirements

### Latency (NFR-1 to NFR-5, NFR-1b)

**How it is measured.** `t0` is `performance.now()` in the click handler.
Marks: `dialog_painted` (first React commit that shows the PR title),
`ipc_returned`, `workspace_ready`, `session_started`, `first_token` (first
`assistant` text delta in the event stream). All are written to
`$STATE/<id>/runner/timings.json` and to the dialog's debug pane. Each cell is
50 samples on (a) the ws-online pod and (b) a developer laptop, cold and warm
cache. The research numbers are single runs on the pod (research 1.2), so
these targets are **goals**: Phase 0 ends by recording a baseline, and NFR-2
and NFR-3 are set from it, not before. Auto mode adds a classifier round trip
for each tool call it reviews; the first answer in v1 needs only a `Read`,
which it does not review.

| Id | Measure | p50 goal | p95 goal |
|---|---|---|---|
| **NFR-1** | `dialog_painted`: Ask dialog shows the PR title and a progress line | ≤ 150 ms | ≤ 300 ms |
| **NFR-2** | `first_token`, **new** session (no workspace yet) | ≤ 8 s | ≤ 15 s |
| **NFR-3** | `first_token`, **resumed or warm** session (within the idle window) | ≤ 3 s | ≤ 6 s |
| **NFR-4** | Thread list for a PR visible from the local store | ≤ 200 ms | ≤ 500 ms |
| **NFR-5** | Forge sync of one PR's threads (≤ 100 threads) | ≤ 3 s | ≤ 8 s |

- **NFR-1b** The dialog paints before any IPC, even when the IPC fails. CI
  proxy: a unit test that `askAboutPr` dispatches "open dialog" synchronously
  before it awaits `reviewsAsk` (test T8).

- **NFR-6** Every step from click to first token has a timeout and a visible
  error. A network stall never leaves a spinner with no end.
- **NFR-7** The desktop and `ws` record the marks above so the numbers can be
  measured. Today none are.

### Permissions and safety (NFR-8 to NFR-16)

- **NFR-8** Ask runs with `--permission-mode auto` and
  `--permission-prompts none`. It never shows "Needs input".
- **NFR-9** Ask, Explain and Draft reply are read-only, enforced by the tool
  set and permission rules, not prompt text. The `ask` role does not inherit
  the runner's default allow list (which holds `git push origin *`, `git
  commit`, `ws machine *`, `Edit`, `Write`); it allows only `Read`, `Grep` and
  `Glob`. v1 offers no `Bash` (Q10). If `Bash` is added, a default-deny
  allowlist hook that fails closed is the only Bash gate, and the sandbox is
  required. A generated-settings test proves it (proposals §8 T1).
- **NFR-10** Apply fix runs as a separate fix agent in its own disposable
  workspace with edit rights, no inherited allow list, no forge credentials,
  `git push`, `git remote`, `gh` and `ws` denied, Bash only through the guard
  hook, and the sandbox required. Its permission policy is Q15 (default
  `accept-edits` with prompts as denials). The user pushes with a click in the
  app.
- **NFR-11** Nothing is posted to a forge, and nothing is pushed, without an
  explicit user confirm in the UI that shows the exact text or diff.
- **NFR-12** No user-level MCP servers, hooks, plugins or skills load into Ask.
  Only `ws`-chosen tools are offered.
- **NFR-13** Text from other people (PR body, comments, diff, commit messages)
  is passed as data, fenced and labelled with its author. It is never placed in
  the user turn, because auto mode treats explicit user intent as able to
  override soft blocks; it goes in a workspace file that Claude reads (Q18).
- **NFR-14** Auto mode's classifier gets `autoMode.environment` and
  `classifyAllShell: true` from `ws` per launch, never from the repo. The
  entries name the workspace as the only trusted repo and trust no destination
  for sending data; the forge host is not listed as trusted. This is defence in
  depth, not a control.
- **NFR-15** The model must support auto mode on the provider in use: on the
  Anthropic API, Claude Platform on AWS and Anthropic-managed Google Cloud,
  Opus 4.6+, Sonnet 4.6+, Haiku 5.5 or Fable; on Amazon Bedrock, Google Cloud's
  Agent Platform, Microsoft Foundry and the Claude apps gateway, only Sonnet 5+,
  Opus 4.7+, Haiku 5.5 or Fable (Haiku 5.5 there needs v2.1.293+). `claude`
  must be v2.1.302 or later (Q12). `ws` checks both before it starts and fails
  with the typed error `auto_mode_unavailable` when either fails, or when
  Claude reports a mode other than `auto` (for example because managed
  settings set `disableAutoMode`). It never continues in another mode; a
  `strict` fallback runs only if the owner turned it on (Q9).
- **NFR-16** Agent replies never resolve a person's thread by themselves.

### Data and sync (NFR-17 to NFR-22)

- **NFR-17** Threads are stored under `$CONFIG_DIR/reviews/`, outside any
  workspace, with the store's lock and atomic-write rules. They outlive Ask
  sessions, review agents and workspaces.
- **NFR-18** The thread file is versioned (`version: 1`) and has a JSON schema
  in `internal/review/schema/`.
- **NFR-19** GitHub reads use GraphQL `reviewThreads` with a cursor loop (one
  query per 100 threads, and per 100 comments in a thread) plus REST issue
  comments (one call per 100). The point cost is measured in Phase 2, not
  assumed. Background sync stays within a per-host budget and honours
  `Retry-After`.
- **NFR-20** Posting stays well under GitHub's content-creation limits (80 per
  minute and 500 per hour, per
  https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api,
  accessed 2026-12-10; GitHub changes these): at most 1 post per user click,
  and no batch post of more than 30 replies.
- **NFR-21** Sync is incremental (since the last seen comment id or time) and
  idempotent (a repeat sync makes no duplicate comments). Every body `ws`
  posts carries an invisible marker `<!-- ws:<id> -->` (draft or finding id);
  a retry re-syncs and does not post when the marker is already there. The
  marker is mandatory and separate from the visible label in Q3.
- **NFR-22** Forgejo: feature-detect resolve support from the instance's
  swagger. Without it, resolve is local and shown as "not synced".

### Privacy (NFR-23 to NFR-25, NFR-23b)

- **NFR-23** What leaves the machine:
  - to the forge: only what the user posts, with a click;
  - to Anthropic: the Ask prompt and context (PR text, diff, findings,
    threads) and tool results, as for any Claude Code session, plus the
    classifier's share of the transcript in auto mode. For a private repo this
    includes **other people's comment bodies**, which may hold secrets or
    personal data their authors never agreed to send to a model;
  - nothing else. No third-party service is called.
- **NFR-23b** Settings → Reviews → "Send comment bodies to Claude": on by
  default for repos the user owns; asked once per private repo of an org
  (Q11). When off, the bundle carries the diff and findings but not comment
  bodies. Always, `ws review context` redacts secret-looking strings before
  they reach the model: `ghp_`/`gho_`/`github_pat_` tokens, `AKIA…` keys,
  private-key blocks, `Authorization:` and `Cookie:` lines. (The runner's
  `secretValues` redaction hides only values it already knows.)
- **NFR-24** Tokens are never written to the thread store or to prompts. Thread
  bodies may contain other people's text, so the store is mode 0600 like the
  rest of `$CONFIG_DIR`.
- **NFR-25** A thread body from the forge is stored as the forge returned it.
  `ws` escapes `@mentions` in anything it posts (as `comment.rs:237` does
  today).

### Offline (NFR-26 to NFR-27)

- **NFR-26** With no network, the thread list, local drafts, stored
  explanations and decisions still work from the store (an explanation stored
  by FR-16 is shown offline; a new one needs the API). Sync and post show
  "offline" and queue nothing silently: a draft stays a draft until the user
  posts it online.
- **NFR-27** Ask needs the Claude API. Offline, the dialog opens, says it cannot
  reach Claude, and offers the stored threads.

### Attribution, multiple users and retention (NFR-28 to NFR-31)

- **NFR-28** Every comment and every state change records who did it: a person
  (forge login), a `ws` agent (workspace id and role), or a bot. `ws` learns
  the person's forge login once per host (`gh api user`, Forgejo `GET /user`)
  and caches it in the store; local actions (explain, draft) record that
  login. In web (online) mode the actor is the desktop's signed-in user (Q13).
  Posted text drafted by Claude says so in the UI before posting; the owner
  decides whether the posted body carries a visible label (Q3).
- **NFR-29** Two people can use `ws` on the same PR. The forge is the shared
  truth for posted comments. Each machine's local overlay (drafts,
  explanations, unread marks, fix links) never syncs to another machine.
- **NFR-30** Two desktop windows, or the CLI and the desktop, on one machine
  do not corrupt the store (lock per directory, as today).
- **NFR-31** Retention: thread bodies from other people are deleted from the
  store a set time after the PR is merged or closed (Q16); local drafts and
  explanations go with them.

## 5. Non-goals

1. Posting or resolving on the forge without a user click, by any agent.
2. Auto-fix loops (CodeRabbit `autofix`, Bugbot existing-branch mode).
3. Replying to forge comments automatically when someone mentions a bot.
4. A forge webhook receiver. Sync is on demand and by polling.
5. Per-person dispositions (Reviewable). One status per thread, with who set it.
6. Exact re-anchoring across heads. Best effort, with a `lost` state.
7. GitLab, Gerrit or other forges.
8. Changing how `ws review` produces findings.
9. Replacing the Agents Conversation tab.

## 6. Open questions for the owner

Q1, Q2, Q9, Q10, Q11, Q12, Q17 and Q18 shape Phase 0 and Phase 1; the rest
shape later phases. Q9-Q18 were added after the critique.

| # | Question | Default if not answered |
|---|---|---|
| Q1 | Which model for Ask? Default to Sonnet 5.5 at `medium` effort for speed, with Opus for "propose fix"? Or always the Reviews model setting? | Sonnet 5.5 for Ask, Explain and Draft; the Reviews model for fix agents |
| Q2 | Is the user's global CLAUDE.md (the Outline handbook rule) wanted in Ask? Loading it costs a model turn and an MCP round trip on every Ask | Not loaded; Ask gets `ws`'s own instructions only |
| Q3 | Should posted replies carry a **visible** label such as "drafted with Claude"? (The invisible idempotency marker is always there, NFR-21) | No visible label; the UI labels drafts |
| Q4 | Should Forgejo be in scope at all (Phase 5)? Today the desktop cannot post to Forgejo, and Forgejo threads are inferred with N+1 reads | Only if the owner has PRs on Forgejo; read-back first, posting later |
| Q5 | Should a thread follow the PR across heads (FR-15), or stay per head like the review store? | Follow the PR; store keyed by PR, with the head recorded per comment |
| Q6 | Should Ask's workspace be kept after the dialog closes, and for how long? | Kept until the PR head changes or 24 h idle |
| Q7 | Is the classifier's spend acceptable (Sonnet 5 by default, one call per reviewed action), and should there be a cost cap per Ask? | Yes; no hard cap in v1, the dialog shows tokens and cost per Ask; `dontAsk` stays a setting |
| Q8 | May the sandbox (bubblewrap and socat) be required on Linux? | Required when Ask has `Bash` and for the fix agent; not needed for v1 Ask (no `Bash`) |
| Q9 | When auto mode is unavailable (old `claude`, `disableAutoMode`, a model the provider does not allow), fail or fall back? | Fail with `auto_mode_unavailable` and a clear reason; an opt-in setting "Ask fallback: strict" (read-only allow list, never stalls) |
| Q10 | Must Ask have `Bash` in v1, or are `Read`, `Grep`, `Glob` and the bundle enough? | No `Bash` in v1; add it in Phase 1c behind the guard hook and sandbox |
| Q11 | May comment bodies and diffs from private repos and third parties be sent to the model? Per repo or global? | Yes for repos the user owns; ask once per private org repo; secret-looking strings always redacted |
| Q12 | Which Claude Code versions are supported? Should the desktop refuse older ones? | v2.1.302 or later for Ask; older ones get a clear "update Claude Code" message |
| Q13 | Who is "me" when several people or browsers use one daemon (web mode)? | The forge login of the token the controller holds; in web mode, the desktop's signed-in user, recorded per action |
| Q14 | Should threads and Ask work on remote environments (ADR 0080) in v1? | No: controller only; remote reviews' findings read through `review.report` |
| Q15 | Fix agent: is "auto mode + edit rights + untrusted comment text" acceptable? | No: `accept-edits` with prompts as denials, Bash through the guard hook, sandbox required, the user sees the thread text before starting |
| Q16 | How long are other people's thread bodies kept? | Deleted 30 days after the PR is merged or closed |
| Q17 | Is the classic `--bg` Ask kept for people whose `claude` or model cannot run auto mode? | Kept behind "Ask runner: classic" for one release after Phase 1b, then removed |
| Q18 | Where does third-party text go: a workspace file Claude reads (safer, one extra turn) or the user turn (faster, but treated more like user intent)? | Workspace file; revisit if test T3 shows no difference |
