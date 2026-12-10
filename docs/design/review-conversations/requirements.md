# Review conversations: requirements

This file says what the redesigned "Ask Claude" and the new conversation
tracking must do. It lists the people involved and their jobs, numbered
functional requirements (FR-n) and non-functional requirements (NFR-n), the
non-goals, and the questions the owner must answer. The evidence behind each
item is in [research.md](research.md). The options that meet these
requirements, and the recommendation, are in [proposals.md](proposals.md).

Status: Draft for review, 2026-12-10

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
  when it exists, instead of starting a new workspace.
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

### Latency (NFR-1 to NFR-5)

Measured from the click, on the reference machine (the ws-online pod, warm
cache). p50 and p95 over 20 runs each.

| Id | Measure | p50 | p95 |
|---|---|---|---|
| **NFR-1** | Ask dialog visible with PR title and a progress line | ≤ 150 ms | ≤ 300 ms |
| **NFR-2** | First streamed answer token, **new** session (no workspace yet) | ≤ 8 s | ≤ 15 s |
| **NFR-3** | First streamed answer token, **resumed or warm** session | ≤ 3 s | ≤ 6 s |
| **NFR-4** | Thread list for a PR visible from the local store | ≤ 200 ms | ≤ 500 ms |
| **NFR-5** | Forge sync of one PR's threads (≤ 100 threads) | ≤ 3 s | ≤ 8 s |

- **NFR-6** Every step from click to first token has a timeout and a visible
  error. A network stall never leaves a spinner with no end.
- **NFR-7** `ws` records the timing of each start phase (workspace, session,
  first token) so the numbers above can be measured. Today none are.

### Permissions and safety (NFR-8 to NFR-16)

- **NFR-8** Ask runs with `--permission-mode auto` and
  `--permission-prompts none`. It never shows "Needs input".
- **NFR-9** Ask, Explain and Draft reply are read-only. Deny rules (not prompt
  text) remove `Edit`, `Write`, `NotebookEdit`, `git commit`, `git push`,
  `git -C`, every `gh` write (`gh pr comment|review|merge|close|edit|ready`,
  `gh issue`, `gh api`), `curl`, `wget`, and the forge MCP tools.
- **NFR-10** Apply fix runs as a separate fix agent in its own disposable
  workspace with edit rights, under auto mode, with `git push` denied. The
  user pushes with a click in the app.
- **NFR-11** Nothing is posted to a forge, and nothing is pushed, without an
  explicit user confirm in the UI that shows the exact text or diff.
- **NFR-12** No user-level MCP servers, hooks, plugins or skills load into Ask.
  Only `ws`-chosen tools are offered.
- **NFR-13** Text from other people (PR body, comments, commit messages) is
  passed as data, clearly fenced and labelled with its author. It is never
  placed where the user's instructions go.
- **NFR-14** Auto mode's classifier gets `autoMode.environment` from `ws` per
  launch (the workspace, its remotes, the forge host), never from the repo.
- **NFR-15** The model must support auto mode (Opus 4.6+, Sonnet 4.6+,
  Haiku 5.5, Fable). `ws` refuses an unsupported model with a clear error
  rather than falling back to another mode.
- **NFR-16** Agent replies never resolve a person's thread by themselves.

### Data and sync (NFR-17 to NFR-22)

- **NFR-17** Threads are stored under `$CONFIG_DIR/reviews/`, outside any
  workspace, with the store's lock and atomic-write rules. They outlive Ask
  sessions, review agents and workspaces.
- **NFR-18** The thread file is versioned (`version: 1`) and has a JSON schema
  in `internal/review/schema/`.
- **NFR-19** GitHub reads use GraphQL `reviewThreads` (one query per page of
  100) plus REST issue comments. A sync of one PR costs ≤ 10 GraphQL points and
  ≤ 5 REST calls for ≤ 100 threads.
- **NFR-20** Posting stays well under GitHub's content limits (80/min, 500/h):
  at most 1 post per user click, and no batch post of more than 30 replies.
- **NFR-21** Sync is incremental (since the last seen comment id or time) and
  idempotent (a repeat sync makes no duplicate comments). Posting uses an
  idempotency key so a retry does not post twice.
- **NFR-22** Forgejo: feature-detect resolve support from the instance's
  swagger. Without it, resolve is local and shown as "not synced".

### Privacy (NFR-23 to NFR-25)

- **NFR-23** What leaves the machine:
  - to the forge: only what the user posts, with a click;
  - to Anthropic: the Ask prompt and context (PR text, diff, findings,
    threads) and tool results, as for any Claude Code session, plus the
    classifier's share of the transcript in auto mode;
  - nothing else. No third-party service is called.
- **NFR-24** Tokens are never written to the thread store or to prompts. Thread
  bodies may contain other people's text, so the store is mode 0600 like the
  rest of `$CONFIG_DIR`.
- **NFR-25** A thread body from the forge is stored as the forge returned it.
  `ws` escapes `@mentions` in anything it posts (as `comment.rs:237` does
  today).

### Offline (NFR-26 to NFR-27)

- **NFR-26** With no network, the thread list, local drafts, explanations and
  decisions still work from the store. Sync and post show "offline" and queue
  nothing silently: a draft stays a draft until the user posts it online.
- **NFR-27** Ask needs the Claude API. Offline, the dialog opens, says it cannot
  reach Claude, and offers the stored threads.

### Attribution and multiple users (NFR-28 to NFR-30)

- **NFR-28** Every comment and every state change records who did it: a person
  (forge login), a `ws` agent (workspace id and role), or a bot. Posted text
  drafted by Claude says so in the UI before posting; the owner decides whether
  the posted body carries a marker (open question Q3).
- **NFR-29** Two people can use `ws` on the same PR. The forge is the shared
  truth for posted comments; each machine's local store holds its own drafts
  and notes.
- **NFR-30** Two desktop windows, or the CLI and the desktop, on one machine
  do not corrupt the store (lock per directory, as today).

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

| # | Question | Default if not answered |
|---|---|---|
| Q1 | Which model for Ask? Default to Sonnet 5.5 at `medium` effort for speed, with Opus for "propose fix"? Or always the Reviews model setting? | Sonnet 5.5 for Ask, Explain and Draft; the Reviews model for fix agents |
| Q2 | Is the user's global CLAUDE.md (the Outline handbook rule) wanted in Ask? Loading it costs a model turn and an MCP round trip on every Ask | Not loaded; Ask gets `ws`'s own instructions only |
| Q3 | Should posted replies carry a visible marker such as "drafted with Claude"? | No marker in the body; the UI labels drafts |
| Q4 | Should Forgejo posting (findings and replies) be in scope now? Today the desktop cannot post to Forgejo at all | Read-back for Forgejo now; posting in a later phase |
| Q5 | Should a thread follow the PR across heads (FR-15), or stay per head like the review store? | Follow the PR; store keyed by PR, with the head recorded per comment |
| Q6 | Should Ask's workspace be kept after the dialog closes, and for how long? | Kept until the PR head changes or 24 h idle |
| Q7 | Is it acceptable that Ask uses the classifier (more tokens per action) rather than `dontAsk` with a fixed allow list? | Yes, as the brief asks; `dontAsk` stays a setting |
| Q8 | May the sandbox (bubblewrap) be required on Linux for Ask? | Optional; used when present |
