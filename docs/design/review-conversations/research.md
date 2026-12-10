# Review conversations: research

This file is the evidence for the review-conversations design. It does two
things. First, it describes how "Ask Claude" and the review store work today:
the exact commands, where the time goes, why sessions stall on permission
prompts, and why the review system cannot see any PR discussion. Second, it
summarises how comparable systems model review threads and AI replies, and what
`ws` should copy or avoid. The requirements are in
[requirements.md](requirements.md). The options and the recommendation are in
[proposals.md](proposals.md).

Status: Draft for review, revised after critique, 2026-12-10

- Repo base: `main` at `81ea4cc7` (#181).
- Web sources were accessed on 2026-12-10. Most documentation pages carry no
  publication date. Where a page gave its own date, it is shown.
- Measured means timed on the ws-online pod, once, with a warm 324 MB repo.
  Estimated means not run. No Ask session was started for this research.

## Contents

- [1. Current state](#1-current-state)
  - [1.1 Ask Claude end to end](#11-ask-claude-end-to-end)
  - [1.2 Latency](#12-latency)
  - [1.3 Permissions, and why Ask stalls](#13-permissions-and-why-ask-stalls)
  - [1.4 Review, finding and decision storage](#14-review-finding-and-decision-storage)
  - [1.5 No conversation read-back](#15-no-conversation-read-back)
  - [1.6 Building blocks to reuse](#16-building-blocks-to-reuse)
  - [1.7 Corrections to earlier docs and reports](#17-corrections-to-earlier-docs-and-reports)
- [2. Comparable systems](#2-comparable-systems)
  - [2.1 Forge review threads](#21-forge-review-threads)
  - [2.2 Other thread models](#22-other-thread-models)
  - [2.3 Claude Code permission modes and auto mode](#23-claude-code-permission-modes-and-auto-mode)
  - [2.4 Startup-latency levers](#24-startup-latency-levers)
  - [2.5 AI review-reply products](#25-ai-review-reply-products)
  - [2.6 Adopt and avoid](#26-adopt-and-avoid)
- [3. Not checked](#3-not-checked)

## 1. Current state

### 1.1 Ask Claude end to end

There is one entry point: the **Ask Claude** action in the PR header of the
Reviews pane (`desktop/src/features/reviews/ReviewsPane.tsx:134-140`). There is
no dialog. The button reads "Starting…" until the whole start has returned.

| Step | What happens | Code |
|---|---|---|
| 1 | `askAboutPr` awaits `api.reviewsAsk(repo, n)`, then awaits `fetchEntries()`, then switches to Agents and selects the new id | `desktop/src/features/reviews/reviewsSlice.ts:241-260` |
| 2 | `reviews_ask` looks the PR up in the checker's cache and reads `settings.reviews.model` | `desktop/src-tauri/src/reviews/mod.rs:207-231` |
| 3 | `ask::start` returns an existing `ask-<repo>-<n>-<sha7>-*` agent if the cached listing (up to 4 s old) has one; otherwise it runs `ws claude --json …` | `desktop/src-tauri/src/reviews/ask.rs:147-168` |
| 4 | `Runner::ws_json` runs `ws` and waits for all of stdout. It has no timeout | `desktop/src-tauri/src/runner.rs:108-135` |
| 5 | `ws claude` checks `claude --version`, creates the workspace (fetch, clone, checkout), makes the overlay config dir, runs `claude auth status`, writes trust, then runs `claude --bg` | `internal/cli/claude.go:298-351`, `694-730` |
| 6 | The answer appears in the Conversation tab, which polls Claude Code's own transcript every 1000 ms | `desktop/src/features/conversation/ConversationView.tsx:43,286` |

The argv that reaches `claude` (`ask.rs:92-113` plus `internal/claude/start.go:82-113`):

```text
claude --bg -n <ws id> --settings '{"worktree":{"bgIsolation":"none"}}' \
  "<prompt>" [--model <settings.reviews.model>] --permission-mode default \
  --allowedTools Read Grep Glob "Bash(gh pr view *)" "Bash(gh pr diff *)" \
    "Bash(gh pr checks *)" "Bash(git log *)" "Bash(git show *)" \
    "Bash(git diff *)" "Bash(git blame *)" "Bash(git grep *)" \
  --disallowedTools Edit Write NotebookEdit "Bash(git commit *)" \
    "Bash(git push *)" "Bash(gh pr comment *)" "Bash(gh pr review *)" \
    "Bash(gh pr merge *)" "Bash(gh pr close *)" "Bash(gh pr edit *)" \
    "Bash(gh pr ready *)" "Bash(gh issue *)" "Bash(gh api *)"
```

- The model flag is sent only when the setting is set. The default is empty, so
  Claude Code's default model runs (Opus 5.5 on most plans, see 2.4).
- No `--runner` is passed, so this is a `--bg` session, not the
  `claude-headless` runner added in #174/#180/#181.
- The prompt (`ask.rs:63-87`) is a fixed template. It holds the PR title, URL,
  sha7 and branch names. It tells the agent to run `gh pr view --comments` and
  `gh pr diff`, then read the changed files, then reply with a summary. **No
  context is pre-assembled.** The review report, its findings and the
  decisions are not passed in. Ask has no link to any review of the PR.

### 1.2 Latency

**Click to Agents view.** All steps inside `ws claude` run serially in one
process.

| # | Step | Code | Time | Avoidable? |
|---|---|---|---|---|
| 1 | UI → Tauri IPC → spawn `ws` | `reviewsSlice.ts:245`, `runner.rs` | `ws --version` measured 32 ms | no |
| 2 | `claude --version` (per `ws` process) | `internal/claude/client.go:133,167` | measured 10 ms (shim); est. 100-500 ms on a real install | yes: cache by path and mtime |
| 3 | `git fetch -q --prune origin` of the whole cached repo | `internal/cache/fetch.go:24` | measured 0.27 s (`--dry-run`, warm); est. 0.5-5 s on big repos or slow links | yes: fetch only the head sha, skip if present |
| 4 | `git ls-remote --symref origin HEAD` to track the default branch | `internal/cache/fetch.go:45-60` | measured **1.4 s** | yes: not needed to check out a sha |
| 5 | Second `git fetch origin <sha>` when the head is not in the cache (fork PRs, force pushes) | `internal/cache/ref.go:62-115` | est. 0.3-3 s | yes: fold into step 3 |
| 6 | `git clone --no-checkout` from the cache | `internal/workspace/clone.go:42` | measured 0.50 s | partly: `--shared` or hard links |
| 7 | `remote add`, `fetch cache` | `clone.go:45-50` | measured 0.04 s | no |
| 8 | `git switch --detach <sha>` (2,904 files) | `clone.go:30` | measured 0.51 s | partly: sparse checkout |
| 9 | Overlay seed and `claude auth status` | `internal/cli/claude_config.go:113-127`, `client.go:86` | measured 0.07 s; est. 0.1-0.5 s with a seed | yes: reuse a recent check |
| 10 | Trust: lock and rewrite `.claude.json` | `internal/claude/trust.go:58-117` | est. 10-50 ms | small |
| 11 | `claude --bg` accepts the session | `internal/claude/start.go:82-113` | not measured | n/a |
| 12 | Desktop `fetchEntries`: `ws list --all` and `claude agents --json --all` | `desktop/src-tauri/src/commands.rs:54-91` | measured 0.78 s and 0.08 s | yes: use the `Created` result at once |

- Measured total before the Agents view appears: about **3.6 s** (steps 3-4,
  6-9, and 12, whose two calls run in parallel: 0.27 + 1.4 + 0.50 + 0.04 +
  0.51 + 0.07 + 0.78). The first draft and the code report said 2.6 s; that was
  an addition error. Estimated: up to about 8 s on a slower link or a cold
  large repo, plus the unmeasured step 11.
- The Ask button shows nothing useful until all of this is done.
- `fetchEntries` has `condition: !loading` (`desktop/src/features/agents/agentsSlice.ts:87`).
  If a 4 s poll is already running, the call is dropped, and `selected(id)`
  runs before the entry exists.
- A network stall in steps 3-5 hangs the button, because the `ws` child has no
  timeout.

**Click to first answer token.** All estimates. Nothing streams to the UI
before the first assistant text.

| # | Step | Est. | Avoidable? |
|---|---|---|---|
| a | Claude Code start under the overlay config, which copies the user's `settings.json` and `CLAUDE.md` and links hooks, agents, skills and plugins (`internal/claude/overlay.go:25-35`) | 1-3 s | partly |
| b | MCP servers connect (this pod: forgejo, github, grafana, outline) | 1-10 s | yes: strict MCP config |
| c | The user's global CLAUDE.md requires an Outline MCP `fetch` before any work: a model turn plus a round trip | 3-15 s | yes, with a separate config for Ask |
| d | The prompt asks for `gh pr view --comments`, `gh pr diff` and file reads as tool turns before the first text | 15-90 s on a mid-size PR | yes: inline the PR context |
| e | The UI sees a new turn up to 1 s late (`ConversationView.tsx:43`); the list up to 4 s late (`desktop/src/App.tsx:55`) | ≤1-4 s | yes: event-driven |

**Summary.** About 3.6 s (measured) to see anything, and an estimated 20-120 s
to the first answer token. Most of the second number is tool turns the app
could have done itself, and user-level startup work (MCP, hooks, the handbook
rule) that a read-only Ask does not need.

### 1.3 Permissions, and why Ask stalls

- Ask runs with `--permission-mode default`. Allow rules cover file reads and a
  few `gh pr` and `git` read commands (`ask.rs:13-25`). Deny rules remove the
  edit tools and named write commands (`ask.rs:28-42`).
- In `default` mode anything not allowed prompts. A `--bg` session has nobody
  attached, so it shows "Needs input" and waits. Claude Code's docs say
  "Replying from the peek panel doesn't resolve a permission prompt… To answer
  the dialog, attach" (https://code.claude.com/docs/en/agent-view).
- Commands that would prompt: `ls`, `cat`, `rg`, `git status`, `gh pr view`
  with a differently shaped argument, `gh repo view`, `go test`, and any MCP
  call.
- **Most likely stall:** the user's global CLAUDE.md tells every session to
  `fetch` the Outline handbook first. `mcp__outline__fetch` is not in the allow
  list. The overlay copies the user's `settings.json`, which on this pod has a
  `deny` block and no allow rules. So the first tool call of every Ask is a
  permission prompt. Not confirmed by a run.
- `ws claude` refuses a `--settings` argument for `--bg`
  (`internal/claude/start.go:27-30`, `ErrSettingsArg`), because `ws` passes its
  own inline `--settings` and a second one would replace it. So Ask cannot
  pass `autoMode` or permission settings per launch today.
- ADR 0051 lists as unverified that `--allowedTools` is honoured in a `--bg`
  session started by `ws` (`docs/adrs/0051-desktop-open-workspace-and-ask-about-pr.md`).
  Still unverified.

**The headless runner already does most of what Ask needs.** This was not in
the code report.

- `claude-headless` runs `claude -p --input-format stream-json --output-format
  stream-json --verbose --replay-user-messages --setting-sources=
  --strict-mcp-config --disable-slash-commands --tools=… --settings <file>
  --permission-mode <m> [--permission-prompts none]`
  (`internal/claude/headless.go:37-66`).
- The `--settings` file is written by `ws` per run
  (`internal/claudehost/settings.go`, struct `Settings`: permissions, hooks,
  env, enabled plugins). It has no `autoMode` field yet.
- Policies map to flags in `internal/claudehost/session.go:1567-1580`:
  `strict` = `dontAsk` + prompts none (the default), **`auto` = `auto` +
  `--permission-prompts none`**, `accept-edits`, `bypass`, `ask` (manual +
  prompt tool).
- A role sets the policy and extra rules: `[runner.roles.<role>]
  claude_policy`, `claude_allow`, `claude_deny`, `claude_tools`
  (`internal/config/runner.go:59-62`). Per-run values land in `run.toml`
  `[claude]` (`internal/runner/run.go:55-72`).
- **A role's rules are added to the defaults, not used alone.**
  `internal/cli/headless_start.go:261-262` builds
  `Allow: slices.Concat(claudehost.DefaultAllow, setting.ClaudeAllow)` and the
  same for `Deny`. `DefaultAllow` (`internal/claudehost/settings.go:45-51`)
  holds `Bash(git push origin *)`, `Bash(git commit -m *)`,
  `Bash(git fetch origin *)`, `Bash(ws machine *)`, `Edit` and `Write`. There
  is no key to drop it. (Found by the critique; not in the first draft.)
- The child's environment is the daemon's, minus the names in
  `WS_RUNNER_SECRET_NAMES` (`internal/claudehost/env.go`, `ChildEnv`). So
  `HOME`, `GH_TOKEN` or `GITHUB_TOKEN`, if the daemon has them, reach the child.
- `Settings.Hooks` exists (`settings.go:18`) but `prepare()`
  (`session.go:597`) never sets it.
- A headless session exits after 15 idle minutes
  (`internal/cli/headless_start.go:26`, `internal/claudehost/session.go:1330-1336`)
  and can be resumed with `--resume` (`HeadlessSpec.Resume`).
- With the `strict` policy, a strict run's mode is checked against the policy
  and the run fails if Claude Code reports a looser mode
  (`session.go:884-890`). The check returns early for every other policy, so
  an `auto` run that Claude Code starts in Manual is not caught today.

So "auto mode that never stalls" is one policy name away, on the runner that
already exists. What is missing is the Ask wiring, the `autoMode` settings
field, a way to drop the inherited allow list, an `auto` mode check, read-only
rules for Ask, and a dialog that shows the event stream.

### 1.4 Review, finding and decision storage

Layout (`internal/review/store/store.go:1-12`):

```text
$CONFIG_DIR/reviews/<host>/<owner>/<name>/<head sha>/
  <profile>.json        current submission of a profile
  <profile>.<n>.json    superseded submissions
  decisions.json        one decision per finding (ADR 0040)
  runs/<review-id>.toml the run record
  .lock                 per-directory lock; writes are temp file + rename
$CONFIG_DIR/review/profiles/<name>.md
```

- A submission (`internal/review/schema/review.schema.json`) has `verdict`,
  `summary` and `comments[]`. Each comment is a finding: `id`, `priority`,
  `category`, `body`, `anchors[{file,line,end_line}]` and `suggestions[]`.
- A finding id is `<profile>:<id>`, or `#<n>:<id>` for a superseded submission
  (ADR 0040). Anchors are checked against the commit at submit time.
- `decisions.json` is `{version:1, decisions:{"<profile>:<id>": {decision:
  comment|fix|skip, suggestion, note, at, done}}}`. `ws review decide` and
  `ws review acted --commented <url> | --fix-sent <agent>` write it.
- The store is keyed by **head sha**. A new push makes a new directory. Nothing
  links findings across heads.

### 1.5 No conversation read-back

- A finding is a one-way note. It has no thread, reply or discussion state. The
  only per-finding state is one decision and its note.
- The desktop posts findings as one pending review through `gh api`
  (`desktop/src-tauri/src/reviews/comment.rs:595-730`): it reads
  `pulls/<n>/files`, creates a pending review, adds a GraphQL thread per
  file-level comment, then submits. It records the review URL with
  `ws review acted --commented`.
- **Nothing reads comments back.** No code lists `pulls/<n>/comments`, review
  threads or `isResolved`. The checker keeps title, head, branches and URL only.
  The only reader of the discussion is the Ask agent's own
  `gh pr view --comments`, and that output is not stored.
- Forgejo: `desktop/src-tauri/src/reviews/forgejo.rs` lists PRs and branch
  protection through a direct HTTP client. There is no Forgejo comment-posting
  path; `comment.rs` only calls `gh`.
- `comment.rs:237` `escape_mentions` already neutralises `@name` in posted
  bodies. Replies will need the same.

### 1.6 Building blocks to reuse

| Block | Where | Use for conversations |
|---|---|---|
| Artifact comment threads | ADR 0079, `internal/artifact/comments.go`, `anchor.go` | Thread shape `{id, anchor, resolved, resolved_by, comments[{author{kind person\|agent}, body, created_at}]}`, quote+prefix/suffix anchors with `anchored`/`detached` state. Limits: 200 threads, 50 comments, 10,000 chars |
| Agent-comms mailbox | ADR 0096, `internal/mail/message.go` | Messages with `thread`, `reply_to`, `kind`, receipts; `ws message send/list/reply`; live delivery to headless runners |
| Event schema v1 | `internal/runner/files.go` (`transcript.jsonl`), ADR 0096 D7 | `message_in/out`, `notice`, `usage`, `structured_result`; the desktop live view (#180) already renders it |
| `claude-headless` runner | `internal/claude/headless.go`, `internal/claudehost/` | Minimal startup, `auto` policy, per-run settings file, follow-ups through the mailbox |
| Review store | `internal/review/store` | Locked atomic writes; a `threads.json` can sit beside `decisions.json` |
| Finding ids | ADR 0040 | Stable keys for local threads |
| `gh api` posting | `comment.rs` | Reuse for replies; add reads |
| `existing()` dedupe | `ask.rs:115-130` | Per-PR-head key; racy within the 4 s poll window |

### 1.7 Corrections to earlier docs and reports

- ADR 0051 says the cache fetches `refs/pull/*`. It does not: the cache sets only
  heads and tags (`internal/cache/add.go:49-52`), and no non-test code mentions
  `refs/pull`. Fork heads rely on the second `fetchCommit` (step 5 above).
- The code report said `ws machine spawn` refuses `--settings` and similar from
  "the parent". The list in `internal/cli/machine_spawn_strict.go:17-22`
  applies to what a strict headless child may hand on to its own child. The
  separate `--bg` refusal is `ErrSettingsArg` in `start.go:30`.
- The brief says "ws spawn currently refuses --settings". True for `--bg`. The
  headless runner already passes a `ws`-written `--settings` file, so
  `autoMode.environment` is a new field there, not a new flag.

## 2. Comparable systems

### 2.1 Forge review threads

**GitHub.**

- GraphQL has a real thread object, `PullRequestReviewThread`, with `path`,
  `line`, `originalLine`, `isResolved`, `isOutdated`, `resolvedBy`, `comments`,
  `viewerCanReply`, `viewerCanResolve`
  (https://docs.github.com/en/graphql/reference/pulls, undated).
- REST comments are flat with `in_reply_to_id`, `commit_id`,
  `original_commit_id`, `line`, `original_line`. Replies go to
  `POST /repos/{o}/{r}/pulls/{n}/comments/{id}/replies`, and "Replies to
  replies are not supported"
  (https://docs.github.com/en/rest/pulls/comments, API version 2026-03-10).
- **REST has no resolve.** Resolve and unresolve are GraphQL mutations
  (`resolveReviewThread`, `unresolveReviewThread`). Input field names were not
  read; `threadId` is likely but unverified.
- Webhooks: `pull_request_review_thread` (`resolved`, `unresolved`) is the only
  event for resolve state; `pull_request_review_comment` (`created`, `edited`,
  `deleted`) (https://docs.github.com/en/webhooks/webhook-events-and-payloads).
- Rate limits: REST 5,000 requests/h per user; content creation at most 80/min
  and 500/h (https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api).
  GraphQL 5,000 points/h; mutations cost 5 points against a 2,000/min secondary
  limit; connections need `first`/`last` of 1-100
  (https://docs.github.com/en/graphql/overview/rate-limits-and-query-limits-for-the-graphql-api).
- Copilot code review added resolution reasons on 2026-08-27: "Addressed",
  "Won't fix", "Incorrect"
  (https://github.blog/changelog/2026-08-27-copilot-code-review-resolution-reasons-and-expanded-capabilities).

**Forgejo / Gitea.** Read from Codeberg's live OpenAPI
(https://codeberg.org/swagger.v1.json, version `17.0.0-166-9de2751+gitea-1.22.0`).

- Endpoints: `pulls/{n}/reviews`, `reviews/{id}`, `reviews/{id}/comments`,
  dismissals. **No resolve endpoint.**
- `PullReviewComment` has a `resolver` field, so resolve state is readable,
  not settable.
- No thread object, no reply endpoint, no `in_reply_to`. A reply is a new
  review comment on the same path and line. Listing all comments takes one call
  per review.
- Gitea PR #36441 (merged 2026-02-01, milestone 1.26.0) adds
  `.../pulls/{index}/comments/{id}/resolve` and `/unresolve`
  (https://github.com/go-gitea/gitea/pull/36441). Not seen in Forgejo yet.
- Pagination is `page`/`limit` with `Link` and `x-total-count`
  (https://forgejo.org/docs/latest/user/api-usage/).

### 2.2 Other thread models

| System | Idea worth noting | Source |
|---|---|---|
| Gerrit | Each comment is resolved or unresolved; "Done" and "Ack" are replies that resolve. Drafts are published together | https://gerrit-review.googlesource.com/Documentation/user-review-ui.html |
| Gerrit | `ported_comments` recomputes position for a new patch set, may degrade to file level; "Callers should not rely on the original position" | https://gerrit-review.googlesource.com/Documentation/rest-api-changes.html |
| Gerrit | Attention set: a non-owner reply makes it the owner's turn; an owner reply makes it the reviewers' turn; bots are never added | https://gerrit-review.googlesource.com/Documentation/user-attention-set.html |
| Reviewable | Per-person dispositions (Blocking, Working, Satisfied…); resolved when someone is satisfied and nobody blocks; "unreplied" counts per user | https://docs.reviewable.io/discussions.html |
| Phabricator | Ported "ghost" inlines with a link to the original context; ports are inexact | https://secure.phabricator.com/book/phabricator/article/differential_inlines/ |
| Google Drive | `resolved` is read-only; resolve by a reply with `action: "resolve"`; anchors are opaque and not guaranteed across revisions | https://developers.google.com/workspace/drive/api/guides/manage-comments |
| Figma | Replies only to a root comment; anchors to a node plus offset | https://developers.figma.com/docs/rest-api/comments-endpoints/ |
| Notion | Integrations cannot start an inline discussion or read resolved comments | https://developers.notion.com/docs/working-with-comments |

### 2.3 Claude Code permission modes and auto mode

Source: https://code.claude.com/docs/en/permission-modes, with
https://code.claude.com/docs/en/auto-mode-config and
https://code.claude.com/docs/en/headless (all undated, accessed 2026-12-10).

| Mode | Runs without asking |
|---|---|
| `default` | reads in the working dirs; everything else prompts |
| `acceptEdits` | reads, edits, and simple file commands in the working dir |
| `auto` | "Everything, with background safety checks" |
| `dontAsk` | reads plus pre-approved tools; "auto-denies every tool call that would otherwise prompt you" |
| `bypassPermissions` | "Everything, with a few exceptions"; "Isolated containers and VMs only" |

What auto mode does, quoted:

- "A separate classifier model reviews actions before they run and blocks the
  ones it judges risky. It looks for actions that go beyond your request,
  target unrecognized infrastructure, or follow hostile content Claude read."
- "Auto mode reduces permission prompts but does not guarantee safety."
- "By default, the classifier trusts only the working directory and the
  current repo's configured remotes."
- Blocked by default, among others: "Force push", `git reset --hard`, "Sending
  sensitive data to external endpoints", "Merging a pull request no human has
  approved".
- **Allowed by default:** "Pushing to any branch of the repository you're
  working in, including the default branch", and "Read-only HTTP requests".
- The classifier sees "user messages, your CLAUDE.md content, and tool calls
  other than some read-only lookups such as file reads". The page does not say
  it reads tool results. A separate server-side probe scans incoming tool
  results.
- "Deny rules block in every mode, including `bypassPermissions`." Deny rules
  run before the classifier: "Neither the classifier nor user intent can
  override it."
- Rule gaps: `git -C <dir> push` does not match `Bash(git push *)`.
- On entering auto mode, broad allow rules such as `Bash(*)` are dropped;
  narrow ones stay, and "Claude Code resolves them before the classifier runs"
  unless `autoMode.classifyAllShell` is `true` (auto-mode-config, "Suspend
  shell allow rules").
- Rule gaps also include `git -c <key>=<value> push` ("A push Claude writes
  another way … doesn't match the rule").
- Explicit user intent overrides soft blocks: "if the user's message directly
  and specifically describes the exact action Claude is about to take, the
  classifier allows it even when a `soft_deny` rule matches."
- Also allowed by default: "Reading `.env` and sending credentials to their
  matching API".
- `autoMode` (`environment`, `allow`, `soft_deny`, `hard_deny`,
  `classifyAllShell`) is read only from user settings, managed settings or the
  `--settings` flag, which the docs' table lists as "Inline JSON". "The
  classifier doesn't read `autoMode` from project settings", so a repo cannot
  widen it. `environment` entries are "prose, not regex or tool patterns" and
  mark what is trusted; "any destination not listed is a potential
  exfiltration target".
- "if the classifier blocks an action 3 times in a row or 20 times total, auto
  mode pauses and Claude Code resumes prompting." Not configurable. In a `-p`
  run "with no permission host, Claude keeps working past a threshold. A
  blocked action … then runs only if a PermissionRequest hook allows it. With
  `permissions.denyInsteadOfPrompting` on, the turn ends after 20 consecutive
  blocked or refused calls."
- In `-p`: `--permission-prompts none` means "Anything that would prompt is
  denied unless a `PermissionRequest` hook allows it, Claude is told that
  nobody can approve the request and not to retry it, and the run continues."
  Denials appear as `permission_denied` messages and in `permission_denials`.
  `permissions.denyInsteadOfPrompting: true` does the same persistently.
- A `-p` run with no mode set starts in Manual mode from v2.1.302 and silently
  denies anything needing approval. Manual "appears as `default` in SDK options
  and settings".
- Versions: built-in auto default on Linux from v2.1.228; auto as the starting
  mode from v2.1.283. `disableAutoMode` makes a `--permission-mode auto`
  session "start in Manual instead", and since v2.1.251 also drops a running
  session out of auto.
- Model gate: on the Anthropic API, Claude Platform on AWS and
  Anthropic-managed Google Cloud, auto needs Opus 4.6+, Sonnet 4.6+, Haiku 5.5
  or a Fable model. On Amazon Bedrock, Google Cloud's Agent Platform, Microsoft
  Foundry and the Claude apps gateway, "only Claude Sonnet 5 or later, Opus 4.7
  or later, Haiku 5.5, and the Fable models" (Haiku 5.5 there needs v2.1.293+).
  The classifier defaults to Sonnet 5;
  `CLAUDE_CODE_AUTO_MODE_MODEL` overrides it. Each classified action adds a
  model round trip and tokens; no latency figure is published.
- `--bg` sessions: permission prompts stall in "Needs input" rather than fail
  (https://code.claude.com/docs/en/agent-view).
- Hooks (https://code.claude.com/docs/en/hooks): a command hook's `onFailure:
  "block"` needs v2.1.295+. Without it, "a timed-out `command` … hook doesn't
  block the tool call … don't count on a stalled hook to act as a gate", and
  exit 1 without JSON is non-blocking; "To enforce a policy, use `exit 2`".
  A command hook may use `args` (exec form, no shell).

### 2.4 Startup-latency levers

No published time-to-first-token or launch figures were found. `ws` must
measure its own.

| Lever | Effect | Source |
|---|---|---|
| `--strict-mcp-config` | Skip user and project MCP servers. With `-p`, pending servers delay the first turn up to `MCP_TIMEOUT` (30 s default) | https://code.claude.com/docs/en/cli-reference |
| `--setting-sources=` / `--disable-slash-commands` / narrow `--tools` | Fewer layers, skills and tools; smaller system prompt | cli-reference |
| `--bare` | Skips hooks, skills, MCP, memory and CLAUDE.md; needs an API key, not the subscription login | https://code.claude.com/docs/en/headless |
| `--model sonnet`/`haiku`, `--effort low` | "Lower effort is faster and cheaper"; default model is Opus 5.5 on most plans | https://code.claude.com/docs/en/model-config |
| Streaming input | Keep one session open and send more messages | https://code.claude.com/docs/en/agent-sdk/streaming-vs-single-mode |
| Prompt cache | 5 min TTL by default; 1 h within a subscription's plan usage; per machine, directory and model; a fork reads its parent's cache | https://code.claude.com/docs/en/prompt-caching |
| `--resume` | Restores history; flags such as `--settings` must be passed again; slow on a cold cache | https://code.claude.com/docs/en/sessions |

`claude-headless` already uses the first three. It does not use `--bare`,
which would break the subscription login.

### 2.5 AI review-reply products

| Product | Explain / chat | Apply fix | Pushes without a human click? | Notes |
|---|---|---|---|---|
| GitHub Copilot | `@copilot` in a PR comment | commits to the PR branch, or a new PR | Yes, by default | Replies to Copilot's review comments "won't be visible to Copilot" (https://docs.github.com/en/copilot/how-tos/use-copilot-agents/cloud-agent/make-changes-to-an-existing-pr) |
| CodeRabbit | replies in its own threads; silent if you mention someone else | "Confirm and commit prepared changes"; `autofix` keeps going | `autofix` yes | Per-person hourly chat quota (https://docs.coderabbit.ai/guide/chat) |
| Cursor Bugbot | reads existing comments to avoid duplicates | New branch (recommended) or existing branch, max 3 attempts per PR | Only if opted in | Config read from the base branch so "a PR can't change how it reviews itself" (https://docs.grok.com/build/agents-window/bugbot) |
| Claude Code GitHub Action | one comment it updates as it works | pushes commits | Yes | Trigger needs write access; bots rejected unless allowed (https://code.claude.com/docs/en/github-actions) |
| Claude Code Code Review | inline comments after a verify step | none | No: "a review doesn't push commits" | Resolves its own earlier threads (https://code.claude.com/docs/en/code-review) |
| Greptile, Graphite, Qodo | in-thread replies, chat panels, "apply suggestion" checkboxes | human-initiated | No | Read through search summaries only |

Complaints (secondary sources, anecdotal): bot noise leads teams to mute
reviewers, and bulk-resolve habits spread to human comments
(https://dev.to/asael_shinder_9f53bdca840/your-team-added-an-ai-reviewer-and-now-nobody-reads-the-human-comments-34le).

### 2.6 Adopt and avoid

**Adopt.**

1. A first-class local thread with a stable id, even where the forge has none
   (Forgejo).
2. Two separate axes: resolution (open/resolved) and anchor validity
   (current/outdated/lost), as GitHub keeps `isResolved` and `isOutdated`.
3. An immutable original anchor (sha, path, lines, quoted hunk) plus a computed
   current anchor that may be lost (GitHub, Gerrit).
4. A "whose turn" field derived from who wrote last, with bots excluded
   (Gerrit attention set).
5. Resolve through a reply or a reason (Gerrit Done/Ack, Drive
   `action: resolve`, Copilot resolution reasons).
6. A draft step before anything is posted (Gerrit drafts).
7. Eventual sync: GraphQL `reviewThreads` for GitHub reads, polling where
   webhooks are not available.
8. Separate actions for explain, propose fix and draft reply (section 2.5).
9. Inline the PR context into the first message instead of tool turns.
10. `--permission-mode auto --permission-prompts none`, with denials shown in
    the UI.

**Avoid.**

1. Reading GitHub resolve state from REST; it has none.
2. Nested replies; GitHub and Figma forbid them.
3. Depending on a Forgejo resolve endpoint; feature-detect and fall back to a
   local flag marked "not synced".
4. Silently moving a thread to a wrong line; keep a `lost` state.
5. Agent replies that auto-resolve human threads, and bulk "resolve all".
6. Pushing or posting without a human click (Copilot and the Claude Action do).
7. Relying on "don't push" in the prompt; compaction can drop it. Use deny
   rules.
8. Changing model, effort or MCP mid-session; it invalidates the cache.
9. Answering when a human addressed someone else (CodeRabbit stays silent).

## 3. Not checked

- `claude --bg` accept time, session start, MCP and hook time, and first-token
  time. No session was started.
- Whether `--allowedTools` is honoured under `--bg`.
- Whether Claude Code honours `autoMode` inside a `--settings` **file** (the
  docs list the `--settings` flag as "Inline JSON"). The headless runner
  passes a file. Permissions from that file do work today (the `strict` policy
  relies on them).
- Whether `hooks` in a `--settings` file load under `--setting-sources=`, and
  whether `onFailure: "block"` holds under the headless flags.
- Whether `auto` + `--permission-prompts none` keeps running (denials, no
  stall) after 3 classifier blocks in a row.
- Whether `ws message send` delivers live to a running headless child on an
  installed build (the code exists in `internal/cli/message.go`; not run).
- Auto mode with `--setting-sources=` and `--strict-mcp-config` together, as
  the headless runner would run it. Not run.
- GitHub `resolveReviewThread` input fields; Forgejo releases after Gitea 1.26.
- Forgejo comment posting in the desktop (not found).
- Network timings are from one warm repo on one link.
