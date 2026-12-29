# Architecture Decision Records

An ADR records one significant decision: why it was needed, what was chosen,
and what follows from it. Read them in order to understand why the code is the
way it is.

The lifecycle is borrowed from AWS's ADR guidance[^aws-process][^aws-blog]:
one decision per ADR, immutable once accepted, replaced rather than edited,
and rejected decisions kept along with the reason. This project adds one rule
of its own: **claims are backed by sources or measurements, not assertion.**

## When to write one

Write an ADR when a decision is expensive to reverse or becomes a contract
with users:

- CLI flags, output, exit codes, spec syntax, config keys
- on-disk formats and layouts (cache, workspace metadata)
- dependencies and core approaches (e.g. "shell out to git")

Skip it for refactors, bug fixes, and anything cheap to undo. If you'd ask
"why is it like this?" six months from now, write the ADR.

## Lifecycle

```
Proposed ──► Accepted ──► Superseded by NNNN
    │
    └──────► Rejected
```

1. Copy [`template.md`](template.md) to `NNNN-kebab-title.md`, using the next
   number. Numbers are never reused.
2. Write it with `Status: Proposed` and open a PR.
3. On merge, change the status to `Accepted (YYYY-MM-DD)`. If you decide
   against it, set it to `Rejected`, add a sentence saying why, and merge it
   anyway. The reason stops the question from being reopened later[^aws-process].
4. Add it to the index below.

Accepted and rejected ADRs don't change, apart from status lines, typos, and
dead links. To change a decision, write a new ADR. In the new one, say which
ADR it supersedes and what changed. Then set the old one's status to
`Superseded by NNNN`[^aws-process].

## Writing each section

Keep the whole ADR to one or two screens. If it's longer, it probably covers
more than one decision, or it contains design exploration that belongs in a
PR description or issue.

**Title.** Name the decision, not the topic. "Clone workspaces from a
hard-linked local cache", not "Cloning".

**Context.** Write it as if you hadn't decided yet: a reader should be able
to reach their own conclusion from it. Cover three things, using
sub-headings when they help:

- *Problem:* what forces a decision, stated as a question.
- *What a solution needs:* the criteria the options will be judged on, in
  priority order.
- *Relevant facts:* measurements and citations. State facts without saying
  which option they favor. Leave out "so option X fails"; that judgment
  belongs in Decision.

**Decision.** Start with the recommendation ("We will…" or "We recommend…").
Be specific enough that someone could implement it without guessing:
commands, formats, names, defaults. Then explain *why this option*: walk
through the criteria from Context, and say where the chosen option is weak
as well as where it's strong.

**Alternatives.** Give each serious option a fair hearing, the way its
strongest advocate would make the case. List its **pros** and **cons**, back
both with citations or measurements where possible, and say whether it
could complement the decision later. "Worse" isn't a con; "corrupts the
workspace after `git gc`", with a footnote saying how that was reproduced,
is.

**Consequences.** The trade-offs you're accepting, negatives included. Also
include:

- how conformance is checked (a test, or a rule for code review)
- anything still **unverified**, marked as such, with how it will be checked
- open questions that must be settled before the ADR is accepted

**References.** Footnote definitions only (see below).

## Citing sources

### When to cite

Cite whenever the ADR states something you didn't establish yourself:

- **How a tool, library, or platform behaves:** "`git clone --shared` can
  corrupt the clone", "macOS purges `$TMPDIR`". Cite the official docs.
- **Any number** that came from somewhere else.
- **Prior art** used as an argument: "`go get` and `npm` use `pkg@version`".

Don't cite your own reasoning or judgment. Phrase it as reasoning instead
("we think an extra 0.4 s is acceptable because…"). Common knowledge needs no
citation either.

If you can't find a source, don't drop the claim silently. Mark it
**unverified** in Consequences, and say how you'll check it.

### How to cite

Use Markdown footnotes with short descriptive names. GitHub renders them as
links.

```markdown
Local clones hard-link object files[^git-clone].

[^git-clone]: git-clone(1), `--local`. <https://git-scm.com/docs/git-clone>
    (accessed 2026-10-17). "The files under `.git/objects/` directory are
    hardlinked to save space when possible."
```

- **Prefer primary sources:** official docs, specs, man pages, release notes,
  source code. If a blog post, forum thread, or issue comment is all you
  have, mark it `(secondary)` and don't let it carry the decision alone.
- **Quote the sentence you rely on** whenever the claim is about behavior.
  Docs change; the quote keeps the ADR checkable later.
- **Record when you looked:** an access date, or a version or commit for
  sources that have one. For local man pages, give the OS version.

## Measurements

When a decision depends on performance, size, or correctness under some
condition, measure it rather than guess.

Cite a measurement with a footnote, just like a source. The footnote
describes the method well enough for someone to rerun it:

```markdown
Cloning from the cache took 0.28 s versus 4.40 s from upstream[^bench-clone].

[^bench-clone]: Measured 2026-10-17 on an Apple M4, macOS 26.6.2, git 2.50.1.
    3 runs each of `git clone <upstream>` and `git clone <cache>` on
    rust-lang/cargo, median reported. Upstream time depends on the network.
```

- **Say what was run**, in commands or a precise sentence: the machine, OS,
  and tool versions, and the date.
- **Report the number of runs and the median or range**, never a single run.
- **Compare options measured in the same session**, and prefer ratios to
  absolute times.
- **Note anything that could skew the result**, such as network variance or
  timer overhead.
- **Small experiments count.** A failure reproduced in a few commands beats a
  paragraph arguing that it might happen.
- **Don't commit scripts or raw data for an ADR.** If the result needs
  re-checking, the footnote should be enough to redo it. Behavior that must
  keep holding belongs in a test, named in Consequences.

## Self-check before accepting

- [ ] The title names a single decision.
- [ ] Every claim about external behavior has a footnote, and the claims that
      matter quote their source.
- [ ] Every number has a footnote: a source, or how it was measured.
- [ ] Each rejected alternative has a concrete reason.
- [ ] Consequences include the downsides and how conformance is checked.
- [ ] No open questions are left (or they're explicitly deferred to a future
      ADR).

## Index

| ADR | Title | Status |
| --- | ----- | ------ |
| [0001](0001-record-architecture-decisions.md) | Record architecture decisions with cited evidence | Accepted |
| [0002](0002-implementation-language.md) | Write the tools in Go | Accepted |
| [0003](0003-use-git-cli.md) | Shell out to the git binary | Accepted |
| [0004](0004-single-binary-with-subcommands.md) | One `ws` binary with subcommands | Superseded by [0014](0014-command-set.md) |
| [0005](0005-cli-framework.md) | Use cobra for command parsing | Accepted |
| [0006](0006-session-based-cleanup.md) | Remove workspaces a grace period after their last session ends | Superseded by [0013](0013-cleanup-ignores-git-state.md) |
| [0007](0007-repo-spec-syntax-and-resolution.md) | `repo@ref` spec syntax and cache-first resolution | Accepted; short specs across several hosts changed by [0061](0061-hosts-in-config-toml.md) |
| [0008](0008-repository-cache.md) | Bare, locked, heads-and-tags repository cache | Accepted; default-branch step amended by [0021](0021-cache-default-branch.md) |
| [0009](0009-workspace-repository-remotes.md) | Hard-linked workspace clones with upstream as `origin` | Accepted |
| [0010](0010-unsaved-work-detection.md) | Detect unsaved git work with three porcelain checks against `origin` | Rejected |
| [0011](0011-config-dir.md) | Keep config, cache, and workspaces under one overridable config dir | Accepted |
| [0012](0012-workspace-layout.md) | Workspace names, state kept outside the workspace, and deletion guard | Accepted; state files amended by [0015](0015-workspace-lifetime-follows-session.md), creation order by [0022](0022-workspace-record-before-rename.md); removal-pass timestamp in `state/` amended by [0026](0026-removal-pass-timing.md); `state/.respawn.lock` and session record version added by [0027](0027-respawn-lock-and-record-versions.md); `review.toml` in state and `reviews/` in `CONFIG_DIR` added by [0039](0039-ws-review-command.md); `hidden` and `workspace.toml` version 2 added by [0043](0043-hidden-workspaces.md); `parent` and version 3 added by [0044](0044-workspace-trees.md); `state/<id>/claude/` added by [0085](0085-per-workspace-claude-config.md) |
| [0013](0013-cleanup-ignores-git-state.md) | Remove workspaces a grace period after their last session ends, whatever their git state | Superseded by [0015](0015-workspace-lifetime-follows-session.md) |
| [0014](0014-command-set.md) | `ws` command set: one command per use case, and an agent guide | Accepted; `ws restart` added by [0018](0018-restart-claude-daemon.md); `ws claude` attach conditions and session name amended by [0025](0025-ws-claude-session-hand-off.md); `ws cache refs` added by [0033](0033-ws-cache-refs.md) (proposed); `ws review` added by [0039](0039-ws-review-command.md); `ws machine` added by [0046](0046-ws-machine.md) (proposed); `ws continue` added by [0047](0047-ws-continue-after-usage-limit.md) (proposed); `ws hide`, `ws unhide`, `ws claude --hidden`, and `ws list -a` added by [0043](0043-hidden-workspaces.md); `ws claude --parent`, `ws rm --keep-children`, and `ws list --parent` added by [0044](0044-workspace-trees.md); `ws loop` added by [0048](0048-agent-loop-scheduler.md) |
| [0015](0015-workspace-lifetime-follows-session.md) | A workspace lives exactly as long as its one session | Accepted; session reading amended by [0024](0024-claude-code-client.md); agent lock and orphaned-session removal amended by [0025](0025-ws-claude-session-hand-off.md); removal timing and `ws rm` amended by [0026](0026-removal-pass-timing.md); session directory and repo trust amended by [0028](0028-single-repo-session-directory.md), superseded by [0091](0091-session-in-workspace-directory.md); removal with a parent added by [0044](0044-workspace-trees.md); removal of finished reviews added by [0045](0045-finished-reviews-are-removed.md) |
| [0016](0016-output-contract.md) | Output contract: one JSON object on stdout, errors as JSON on stderr, five exit codes | Accepted; shell exit status amended by [0023](0023-shell-session-keeps-creation-lock.md); `ws claude` attached exit status amended by [0025](0025-ws-claude-session-hand-off.md); `workspace_busy` and `session_mismatch` added by [0026](0026-removal-pass-timing.md); review error codes added by [0039](0039-ws-review-command.md); profile error codes added by [0042](0042-review-profile-management.md); `child_kept` added by [0044](0044-workspace-trees.md); loop error codes added by [0048](0048-agent-loop-scheduler.md); `loop_skipped` and `loop_script_failed` added by [0049](0049-loop-scripts-and-variables.md) |
| [0017](0017-clones-not-worktrees.md) | Workspace repos are clones of the cache, not git worktrees | Accepted |
| [0018](0018-restart-claude-daemon.md) | `ws restart` swaps Claude Code's background service and respawns each session once it's idle | Accepted; "working" amended by [0024](0024-claude-code-client.md); stale detection amended by [0026](0026-removal-pass-timing.md); respawn lock added by [0027](0027-respawn-lock-and-record-versions.md) |
| [0019](0019-https-upstream-urls.md) | Build HTTPS upstream URLs; SSH through git's `insteadOf` | Accepted |
| [0020](0020-repo-spec-edge-cases.md) | Repo specs: no local paths, ports stay in ids, passwords are rejected | Accepted |
| [0021](0021-cache-default-branch.md) | The cache follows upstream's default branch through `ls-remote --symref` | Accepted |
| [0022](0022-workspace-record-before-rename.md) | Build workspaces in state, write the record, then move them into place | Accepted |
| [0023](0023-shell-session-keeps-creation-lock.md) | `ws shell` keeps creation's lock for the shell, and waits out the terminal's signals | Accepted |
| [0024](0024-claude-code-client.md) | Read Claude Code sessions by `kind`, `pid`, `status`, and exit status, through one client that requires Claude Code 2.1.302 | Accepted; `claude attach` and `--bg` process group amended by [0025](0025-ws-claude-session-hand-off.md); start options amended by [0103](0103-claude-questions-through-ws.md) |
| [0025](0025-ws-claude-session-hand-off.md) | `ws claude` keeps creation's lock until the session is recorded, lets `claude --bg` finish, and becomes `claude attach` for an idle session on a terminal | Accepted; orphaned sessions in a one-repo workspace's repo amended by [0028](0028-single-repo-session-directory.md), superseded by [0091](0091-session-in-workspace-directory.md) (legacy workspaces only) |
| [0026](0026-removal-pass-timing.md) | The removal pass runs before every command that reads `CONFIG_DIR`, at most once a minute, except in `ws list`, which runs it every time | Accepted |
| [0027](0027-respawn-lock-and-record-versions.md) | `ws restore` and `ws restart` share one respawn lock, and a record from a newer `ws` is left alone | Accepted; the no-agent exception applies only to `ws restore` |
| [0028](0028-single-repo-session-directory.md) | A one-repo workspace's session starts in its repo, which `ws claude` trusts in Claude Code's config for the workspace's lifetime | Superseded by [0091](0091-session-in-workspace-directory.md) |
| [0029](0029-desktop-app.md) | A Tauri desktop app drives agents through `ws --json` and `claude attach` in a pseudo-terminal | Proposed |
| [0030](0030-desktop-conversation-from-transcript.md) | The desktop app shows an agent's conversation by following its transcript file | Proposed |
| [0031](0031-desktop-sections-rail.md) | The desktop app is split into sections chosen from a left rail: Agents, Repos, Reviews, and Settings | Proposed; the Agents list's Hidden group added by [0043](0043-hidden-workspaces.md); the Loops section added by [0048](0048-agent-loop-scheduler.md); the Agents list's tree and filters by [0058](0058-workspace-tree-and-filters.md); Inbox section added by [0102](0102-person-mailbox-and-inbox.md) |
| [0032](0032-review-agent-per-pr-head.md) | A pull request review is a `ws claude` agent on the PR's head commit, named after the PR and that commit | Proposed; task and matching amended by [0038](0038-review-fans-out-to-profile-subagents.md) and [0039](0039-ws-review-command.md) |
| [0033](0033-ws-cache-refs.md) | `ws cache refs` lists a cached repo's branches and tags with their last commits, and `ws cache list` counts them | Proposed |
| [0034](0034-desktop-state-file.md) | The desktop app keeps watched repos, dismissals, auto-review records, and settings in one `desktop.json` in its own config directory | Proposed; `settings.forges` and `forge-tokens.json` added by [0060](0060-review-filters-and-forges.md); `settings.forges` moved to `config.toml` by [0061](0061-hosts-in-config-toml.md) |
| [0035](0035-desktop-review-checker.md) | The desktop app checks watched repos for pull requests in its Rust backend, with `gh pr list --repo <cache id>`, four at a time, and starts auto-reviews there | Proposed; Forgejo hosts, per-host errors and merge status added by [0060](0060-review-filters-and-forges.md) |
| [0036](0036-workspace-id-suffix-and-rename.md) | An id from `--name` ends with 8 random hex digits, and `ws rename` changes the display name without moving the workspace | Proposed |
| [0037](0037-review-engine-forked-from-loam-refinery.md) | Reviews are a `ws` feature built from a fork of loam-refinery's code and specialized for workspaces; `ws` doesn't run or depend on loam-refinery | Accepted |
| [0038](0038-review-fans-out-to-profile-subagents.md) | A review stays one agent per PR head; `ws` chooses its profiles and defines one Claude Code subagent per profile, with that profile's model | Accepted; profiles managed by [0042](0042-review-profile-management.md) |
| [0039](0039-ws-review-command.md) | `ws review` starts a review with a record of what it reviews and who asked, keeps submissions in `CONFIG_DIR/reviews/`, and `wait` hands the requester the combined report | Accepted; review workspaces hidden by [0043](0043-hidden-workspaces.md), no longer hidden from 2026-11-12; the requester is the review's parent per [0044](0044-workspace-trees.md); `runs/` in the store and `ws review list` added by [0045](0045-finished-reviews-are-removed.md) |
| [0040](0040-review-decisions-kept-with-findings.md) | A decision per finding is kept with the review in `ws`'s store, set with `ws review decide`; the desktop app renders findings itself from `ws review report --json` | Accepted |
| [0041](0041-desktop-acts-on-findings.md) | Selected findings are posted as one GitHub review at the reviewed commit after a preview, and sent to fix to the requesting agent, or else to a new agent on the PR's branch | Accepted |
| [0042](0042-review-profile-management.md) | Review profiles are added, edited, and deleted with `ws review profiles`, as files in `CONFIG_DIR/review/profiles/`; a built-in is edited by overriding it and restored by deleting the override | Accepted |
| [0043](0043-hidden-workspaces.md) | A workspace can be hidden: `hidden = true` in its record, set by `ws review start`, `ws claude --hidden`, and `ws hide`; `ws list` and the desktop app show hidden workspaces only when asked | Accepted; the desktop Agents list's Hidden group superseded by [0058](0058-workspace-tree-and-filters.md); review workspaces no longer start hidden (2026-11-12) |
| [0044](0044-workspace-trees.md) | A workspace started from inside another is its child; removing a workspace removes its descendants first | Accepted; the desktop Agents list nests children per [0058](0058-workspace-tree-and-filters.md) |
| [0045](0045-finished-reviews-are-removed.md) | A finished review's workspace and agent are removed; its record is kept in the review store, where `ws review` and the desktop app find it | Accepted |
| [0046](0046-ws-machine.md) | Agents manage their child workspaces with `ws machine`; the top-level commands are for people and the desktop app | Proposed; `wait`, `result`, `roles` and `spawn --role` added by [0050](0050-machine-wait-results-and-roles.md) |
| [0047](0047-ws-continue-after-usage-limit.md) | `ws continue` tells an agent stopped by a usage limit to carry on once the limit resets, and only while the Mac is fully awake | Proposed; typing amended by [0103](0103-claude-questions-through-ws.md) |
| [0048](0048-agent-loop-scheduler.md) | `ws loop` starts an agent in a new workspace every period, from a record in `CONFIG_DIR/loops/`, when `ws loop tick` runs from launchd or the desktop app | Proposed; gate scripts, variables, and record version 2 added by [0049](0049-loop-scripts-and-variables.md); history and memory added by [0056](0056-loop-history-and-memory.md) |
| [0049](0049-loop-scripts-and-variables.md) | A loop can have a gate script that must exit 0 before a run starts, and variables; its prompt is a Go template of both, in a version 2 record | Proposed; `ws loop edit` added by [0052](0052-loop-edit-and-structured-forms.md) |
| [0050](0050-machine-wait-results-and-roles.md) | Agents wait on children with `ws machine wait`, children record a verdict with `ws machine result`, and `ws machine spawn --role` starts a child from a stored role | Proposed |
| [0050](0050-desktop-tray-notifications.md) | The desktop app has a menu-bar tray counting top-level agents that need input, sends a native notification when one starts needing input or finishes, and keeps running in the tray when its window closes | Proposed |
| [0051](0051-desktop-open-workspace-and-ask-about-pr.md) | The desktop app opens a workspace in a configurable file manager or editor (default `code`), and Ask Claude starts a read-only `ws claude` agent at a pull request's head that reads it and waits for questions | Proposed |
| [0052](0052-loop-edit-and-structured-forms.md) | A loop is changed in place with `ws loop edit` (every field but the name; same checks as `add`; a new period counts from the last run), and the desktop app edits it in the same sectioned form that adds it | Proposed |
| [0053](0053-workspace-online.md) | Workspace Online: the desktop backend runs headless as `ws-online` (a cargo feature of the desktop crate) in a Docker image, serving the same frontend as a PWA behind a username and password, with Web Push for the tray's notifications | Proposed; runtime image slimmed by [0055](0055-slim-online-runtime-image.md) |
| [0054](0054-settings-all.md) | Every setting is shown and edited in Settings, in the desktop app and Workspace Online; `ws config` is the only writer of `config.toml` and keeps its comments; profile settings move from `desktop.json` to `config.toml` | Proposed |
| [0055](0055-slim-online-runtime-image.md) | The Workspace Online runtime image ships no Node.js, npm or make; a derived dev image (`sudo-core/ws-dev-image`) adds the toolchains | Proposed |
| [0056](0056-loop-history-and-memory.md) | A loop keeps a run history and a shared memory in `state/.loops/<name>/`, which outlive the runs' workspaces | Proposed |
| [0057](0057-loop-visibility-and-blocked-runs.md) | Loop runs are hidden by default (per loop); a run's `BLOCKED` verdict or an idle run with no verdict shows it in the Agents list and notifies once | Proposed |
| [0058](0058-workspace-tree-and-filters.md) | The Agents list shows root workspaces as a tree with their children nested beneath them, filtered by a search box, a status filter and a Show hidden switch; the Hidden group goes, and Needs input stays at the top | Proposed |
| [0059](0059-stats.md) | A stats bar at the bottom of the desktop app and Workspace Online, and a Stats section, from one `stats_get` command that reads Claude Code's transcripts incrementally (tokens, cache, cost, lines of code by model and language, agent time) and the host's CPU, memory and disk | Proposed |
| [0060](0060-review-filters-and-forges.md) | Reviews checks each host through its forge (GitHub through `gh`, Forgejo through its REST API, chosen per host), shows a merge status per pull request, and filters by author and by you | Proposed; the host setting superseded by [0061](0061-hosts-in-config-toml.md) |
| [0061](0061-hosts-in-config-toml.md) | One ordered `[[hosts]]` list in `config.toml` (name and forge kind, no secrets) holds every host; short specs try each host, then each default owner, in order; Settings › Forges is its only editor | Proposed |
| [0062](0062-agent-runner-built-into-ws.md) | A provider-neutral agent runner is built into `ws` (hidden `ws runner run`); the loop speaks `ws`'s own message types and a `Provider` translates them; the first provider is OpenAI-compatible chat completions (Ollama, llm-router, LM Studio, vLLM), Ollama-native is planned next, and OpenAI Responses and Anthropic Messages are reserved; the loop is copied from llm-router and maintained here | Proposed |
| [0063](0063-runner-children-are-supervised-sessions.md) | A `ws`-runner child is a session of kind `runner` (`state/<id>/runner/`), listed as an agent with `runner: "ws"`; every agent reports `model`; idle when finished, removed by `ws rm`, resumed by the daemon or `ws restore`, logged by `ws machine logs`, stopped without removal by the desktop's Stop | Proposed |
| [0064](0064-choosing-the-runner-model-and-endpoint.md) | `ws machine spawn --runner claude\|ws`, or `[runner.roles.<role>]`, picks the runner; `[models.<alias>]` and `[endpoints.<name>]` (with `api`, default `openai`) describe models; `qwen/qwen3.5-9b` is the starting model; model ids keep their `/` and `:`; tokens in the environment or `secrets.env`; the daemon preflights a `ws` spawn and it fails fast, with no fallback to another runner | Proposed |
| [0065](0065-runner-agent-loop-tools-and-budgets.md) | The runner's loop has seven built-in tools plus per-role MCP tools (with `tool_search` past a cap), step/time/token budgets, deterministic context compaction, recovery from malformed calls, a fail verdict with a reason on every exit the model didn't end, and OpenTelemetry traces, metrics and logs under the GenAI conventions, without content | Proposed |
| [0066](0066-runner-security-boundaries.md) | The runner's boundary is the user's account, as for auto-mode Claude children, with a scrubbed environment, path confinement, a command deny-list, per-role MCP allow-lists and redacted transcripts; `GH_TOKEN` scoping deferred; no sandbox (a non-goal) | Proposed |
| [0067](0067-runner-tests-use-vendored-fakes.md) | Runner tests use mocks in `make test`, and in `make e2e-runner` fake-ollama (copied from llm-router @9789c32 and maintained here) and a scripted fake MCP server, both test-only; real models and real MCP servers are opt-in | Proposed |
| [0068](0068-ws-daemon.md) | `ws daemon` (`run`, `status`, `stop`): one long-lived process per config directory, on a user-only Unix socket, starts, restarts and resumes runners and builds their environment (`[runner.env]`, `secrets.env`); hosted by the desktop app as a supervised sidecar, run managed by `ws-online`, or auto-started on demand; loops and the watcher may move into it later | Proposed |
| [0069](0069-runner-mcp-tools-and-claude-code-parity.md) | The runner reads Claude Code's MCP server definitions (`.mcp.json`, `~/.claude.json`), starts only those a role names (none by default), filters their tools, defers the rest behind `tool_search`, redacts their secrets, and records feature-by-feature parity with Claude Code | Proposed |
| [0070](0070-runner-agents-for-people-and-loops.md) | `ws claude --runner` and loops (`--runner`, `--endpoint`, record version 4) can start agents on `ws`'s runner with the same model choice and preflight as `ws machine spawn`; the desktop's loop form and New agent dialog gain runner and model pickers | Proposed |
| [0071](0071-claude-code-default-runner-as-peer.md) | Claude Code stays the default and the supported path, untouched by the runner; `ws`'s runner is a peer any role, loop or command may opt into; no automatic fallback between runners; disturbing the Claude path needs measured runs and the owner; the long-term goal is no dependence on any particular model, provider or agent harness ([roadmap](../roadmap.md)) | Proposed |
| [0072](0072-remote-environments.md) | A workspace belongs to one environment (the local machine or an enrolled remote one), fixed at creation; a child inherits its parent's, and a different one is refused; an offline environment is visible and never falls back to local | Accepted (2026-11-22), with amendments; PR 3 deviations listed in the ADR |
| [0073](0073-environment-agent-is-ws.md) | The environment agent is `ws` itself (`ws env agent run`), running a fixed table of operations with the code a local `ws` uses; Claude Code isn't bundled, and agents on the remote use the remote `ws`, so children land there | Accepted |
| [0074](0074-mqtt-transport-embedded-broker.md) | MQTT 5 over mutual TLS through a broker embedded in the `ws` daemon; agents dial out; topics per environment, ACLs keyed to the certificate's common name; retained status and snapshot, request/response and QoS 0 terminal streams | Accepted |
| [0075](0075-environment-enrollment-and-certificates.md) | A one-time code pins `ws`'s CA and buys a 90-day client certificate for a key generated on the remote; renewal in-band, a configurable lead time (`renew_before_days`), a 1-year CA rotated with `ws env ca rotate`, revocation by `ws env rm` | Accepted |
| [0076](0076-environment-platforms-and-phasing.md) | Linux and macOS agents first; a Windows spike (native, WSL2 or runner-only) decides the rest; four stacked PRs | Accepted (2026-11-23) |
| [0077](0077-agent-progress-reporting.md) | `ws machine progress`: each workspace reports its own steps and a short name; the workspace tree nests them and a rollup sums them | Proposed |
| [0078](0078-artifacts.md) | Artifacts: immutable revisions of images, Markdown and text in one store, `CONFIG_DIR/artifacts/`, that outlives workspaces; type from the bytes, 10 MiB / 1 MiB limits and a 2 GiB quota; agents use `ws machine artifact` (`get` copies to `<workspace>/.ws-artifacts/`), the desktop and Workspace Online a hidden `ws artifact`; `@artifact:<id>` references in prompts; refused on remote environments for now | Accepted; the remote-environments refusal superseded by [0087](0087-artifacts-from-remote-environments.md) |
| [0079](0079-artifact-comments-and-anchors.md) | Artifact comments are threads anchored to a quote of a text revision's source with prefix and suffix context, computed in `ws`; each new revision moves anchors by exact quote and context, or marks them detached; `put --base-rev` refuses a stale edit | Accepted |
| [0080](0080-reviews-and-loops-on-environments.md) | Reviews and loops run on the environment that owns them: the agent runs `review.*` and `loop.*` with the remote's own `ws` and sign-in, ticks its loops every 60 s while connected (`--max-starts 2`), redacts results (best effort), and the controller keeps the forge side; protocol 3 | Accepted (2026-11-23) |
| [0081](0081-windows-environment-agent.md) | `ws env agent run` on native Windows: `internal/procgroup` (process groups, tree kill), `LockFileEx`, owner-only DACLs on the key and the daemon socket directory (`internal/privfile`), Git for Windows' `sh` for loop gates, `%LocalAppData%` config dir; terminals and `agent.send` on ConPTY since [0085](0085-windows-conpty-terminals.md); a `windows-latest` CI job and `.zip` releases | Proposed; D5 superseded by [0085](0085-windows-conpty-terminals.md) |
| [0082](0082-environment-scopes-for-children.md) | A person grants each agent an environment scope (`ws claude --env-scope`, `[environments] default_scope`; default its own environment); `ws machine spawn --env` starts a child on an environment in it, checked by the controller against its own ledger (`environment_out_of_scope`, exit 4); a child's scope is never wider than its parent's; `ws machine envs`; protocol 4 | Proposed |
| [0083](0083-env-scope-followups.md) | Remote children count in a parent's rollup through the controller's ledger (snapshots carry `progress`/`rollup`, one `envscope.Merger`, `scope.children` gains `rollup`); `ws list` nests them under their ledger parent and `--parent` spans environments; the desktop's New agent grants a scope explicitly (`--env-scope=<own>,...`, own environment locked, `default_scope` preselected, never remembered) | Proposed |
| [0084](0084-bidirectional-artifact-links.md) | Artifacts and conversations link both ways: `@artifact:` references render as in-app links, `ws` records `read` and `cited` in `artifacts/<id>/links.json` and derives the rest, the desktop scans local transcripts every 30 s and records citations through `ws artifact scan record` (deduped per message and artifact in `state/<id>/citations.json`), and the artifact page lists conversations while the conversation view shows a strip of its artifacts | Accepted |
| [0085](0085-per-workspace-claude-config.md) | Each workspace's Claude Code session gets its own config directory by default: an overlay in `state/<id>/claude/` with private `.claude.json`, settings and history, symlinked sign-in, add-ons, `projects/` and `jobs/`; `[claude] config_dir` (`auto`, `workspace`, `shared`), `WS_CLAUDE_CONFIG_DIR` and `--claude-config-dir` choose; `auto` falls back to the shared directory with a warning when Claude Code isn't signed in there; one client pool lists and routes sessions across the daemons | Proposed |
| [0086](0086-windows-conpty-terminals.md) | `terminal.open` and `agent.send` run on ConPTY on Windows: one `ptyproc.Proc` API, the console closed on exit and on Close, no job object; `platform_unsupported` only without pseudo-terminals | Proposed |
| [0087](0087-artifacts-from-remote-environments.md) | An agent on a remote environment uses the controller's artifact store over HTTPS with mutual TLS on a third listener, `api_listen` (8885), authenticated by its enrolment certificate and `policy.connect`; same JSON as the local commands, raw 10 MiB bodies, roots recorded as `<env id>/<root>`; the address arrives by `api.update` over MQTT into `environment/api.toml`; protocol 5; `artifact_unreachable` with a reason when it can't | Accepted |
| [0088](0088-wiki.md) | A wiki of Markdown pages with YAML front matter in four scopes (repo `docs/wiki/`, project, local, global over HTTPS); files are the source of truth with a derived pure-Go BM25 index in `index.gob`; stable `wp-` ids in the front matter survive renames (old paths kept as aliases); links extracted on save for backlinks and graphs; `ws machine wiki` for agents, hidden `ws wiki` for the desktop; `@wiki:` references recorded like artifacts; global degrades to a read-only cache | Proposed |
| [0089](0089-ui-design-system.md) | A UI design system for the shared desktop and web frontend: semantic CSS-variable tokens in `docs/ui/tokens.css` (exists); planned for PR 3, not built yet: a byte-identical copy at `desktop/src/styles/tokens.css` with a Vitest test, `data-theme` light/dark (from `ws.theme`: system, light, dark) and `data-scheme` default/contrast/graphite (`ws.scheme`) set before first paint by `public/theme-init.js`, the MUI theme built from the computed tokens, and shared primitives in `desktop/src/ui/` on top of MUI with inline SVG icons; modal dialogs only for destructive confirmations and blocking flows; one toast system; guidelines in `docs/ui/` | Proposed |
| [0090](0090-bulk-agent-actions.md) | The Agents list gets a selection mode; its bar resumes (one at a time, new single-item `resume_agent`) or removes (three at a time, existing `remove_entry`) the selection, skips with a reason what an action can't apply to, continues past failures and offers Retry; a selected child is removed before its selected parent, never twice, and an unselected child of a removed parent stays as a top-level agent | Proposed |
| [0091](0091-session-in-workspace-directory.md) | Every session runs in the workspace directory; a one-repo workspace's repo is cloned at it (`path = "."`); `ws` trusts the workspace directory for every Claude workspace at creation and before every respawn and continue, in the owning config; the pool routes sessions by the overlay whose workspace contains their cwd; 0028's one-repo subdirectory stays readable as legacy | Proposed; supersedes [0028](0028-single-repo-session-directory.md); one-repo layout amended by [0100](0100-single-repo-in-a-subfolder.md), trust by [0101](0101-trust-every-workspace.md) |
| [0092](0092-progress-bar-primitive-and-retained-rollups.md) | Removed workspaces keep their done steps (as done and total) in their ancestors' rollups, read from the records left under the root (`progress.toml` gains `ancestors`); remote children are retained by the controller in `environments/retained.json`; `rollup.retained` and removed `tree` nodes; `ws machine progress reset [--own] [--removed]` (hidden `ws progress reset <workspace>` for people and the desktop) forgets them with `forgotten.toml`; one token-based `ProgressBar` primitive in `desktop/src/ui/` draws every determinate bar, below the row text | Proposed |
| [0093](0093-agent-sessions.md) | Provider-neutral agent sessions in the `ws` daemon: a session interface whose first adapter runs unattended Claude children as headless `claude -p` processes (runner `claude-headless`, no Claude daemon) whose pipes the `ws` daemon holds itself (no host process); a minimal flag profile, a token read only into the child's env, approvals by policy (default `strict`: `dontAsk` with a short allow list, the whole config dir denied), a v3 session record behind a store interface; a daemon restart ends the current turn, which is recorded as `interrupted` and resumed with `--resume` on the next message, never replayed; opt-in until measured runs against `--bg` make it the default | Proposed; amends [0063](0063-runner-children-are-supervised-sessions.md) and [0071](0071-claude-code-default-runner-as-peer.md) |
| [0094](0094-embedded-state-database.md) | `ws` state may later move from files to one embedded database: SQLite in WAL mode through the CGO-free `modernc.org/sqlite`, opened by every `ws` process directly; not bbolt, whose one-process file lock would force every short-lived CLI read and write through the daemon; files stay in this build behind store interfaces (ADR 0093 D11); import with dual writes for one release | Proposed |
| [0096](0096-agent-comms.md) | A `ws`-owned mailbox between agents of one workspace tree (ancestors and descendants, plus the person): durable per-tree log behind a store interface, framed down delivery acknowledged by the model, child messages never written into a parent's input, `ws machine wait` returning `input` on a question, `ws machine send/ask/reply/inbox`; a live view and an exclusive hand-off (`ws attach --takeover`) for headless children; transcript event schema v1 and structured results validated by `ws` | Proposed; builds on [0093](0093-agent-sessions.md); person as a target and poll limits amended by [0102](0102-person-mailbox-and-inbox.md) |
| [0097](0097-cache-published-branches.md) | Branches published to the cache with `ws machine publish` live at `refs/ws/branches/<name>` and are named only as `repo@cache:<name>`; a workspace started from one tracks it under `refs/remotes/cache-published/`; `ws cache prune` keeps one while its publishing workspace exists or a workspace was started from it; the owner is recorded in the cached repo's config | Proposed |
| [0098](0098-review-by-pull-request-url.md) | A pull request URL starts a review: one strict parser in Go (`internal/prurl`, `ws review resolve`) that accepts only configured hosts and that the app calls; `ws review start <PR-URL>`; reviews from a URL are isolated (`--setting-sources=user`, no bypass), since a trusted checkout's hooks run; the app keeps up to 50 pull requests added by URL in `desktop.json`; `ws machine review start\|wait` for agents, owned by the caller | Proposed |
| [0099](0099-review-history-after-the-draft.md) | A reviewer sees a pull request's earlier findings and skips after it submits a draft; decisions record `person` or `agent`, an agent must explain a skip and can't replace a person's decision or one of unknown authority; a finding can name the earlier one it relates to with `prior`; amends [0040](0040-review-decisions-kept-with-findings.md) | Proposed |
| [0100](0100-single-repo-in-a-subfolder.md) | A new one-repo workspace holds its repo in `<workspace>/<repo>` and its session starts above it, so the workspaces folder's trust covers it; the record says so with `session_dir = "."` (version 5); a plain subfolder, with no `--add-dir` and no symlinks, so the repo's settings (deny rules included), hooks, `.mcp.json`, slash commands and agents don't load, and its `CLAUDE.md` loads once a file in it is read or written (a shortcoming, [issue 203](https://github.com/bobcob7/workspaces/issues/203)); existing workspaces are unchanged | Accepted; amends [0091](0091-session-in-workspace-directory.md) |
| [0101](0101-trust-every-workspace.md) | `ws` writes Claude Code's trust for every workspace it makes, at creation and before every start or typed message, whether or not the workspaces folder is trusted | Accepted; amends [0091](0091-session-in-workspace-directory.md) |
| [0102](0102-person-mailbox-and-inbox.md) | Agents reach the person with `ws machine send person`, `ask person` and `withdraw`; the apps read one snapshot feed for the whole machine and show it in an Inbox section; the person can answer a child's question after 10 minutes | Accepted; amends [0096](0096-agent-comms.md), [0031](0031-desktop-sections-rail.md) |
| [0103](0103-claude-questions-through-ws.md) | `ws` starts Claude without AskUserQuestion and with a hook that reports blocked actions, and types into a session only when it recognises the input box | Accepted; amends [0024](0024-claude-code-client.md), [0047](0047-ws-continue-after-usage-limit.md) |
| [0104](0104-release-versions-from-commits.md) | A release's version is worked out from its commits by `scripts/next-version.sh` (`feat:` raises the minor, other conventional commits the patch, `!` or `BREAKING CHANGE:` the minor while 0.x); **Run workflow** on `main` tests the commit, tags it and publishes it, pushing the tag with git; the ruleset stops restricting tag creation, but not updates, deletions or force pushes | Proposed |
| [0105](0105-agents-without-a-terminal.md) | Agents without a terminal ask through `ws`: a `claude-headless` agent ends its turn and gets the answer as a message; the `ws` runner gets `ask` and `send_message` tools, and `ask` waits; the command guard isn't loosened, and `Allow` isn't offered | Proposed |

[^aws-process]: AWS Prescriptive Guidance, "ADR process." <https://docs.aws.amazon.com/prescriptive-guidance/latest/architectural-decision-records/adr-process.html> (accessed 2026-10-17). "When the team accepts an ADR, it becomes immutable. If new insights require a different decision, the team proposes a new ADR." On rejection: "the ADR owner adds a reason for the rejection to prevent future discussions on the same topic."
[^aws-blog]: C. Kappey, D. Goby, D. Kunce, "Master architecture decision records (ADRs): Best practices for effective decision-making," AWS Architecture Blog, 2025-03-20. <https://aws.amazon.com/blogs/architecture/master-architecture-decision-records-adrs-best-practices-for-effective-decision-making/> (accessed 2026-10-17). "Keep ADRs concise by focusing on a single decision."
