# Review conversations: summary

One page for the owner. Branch: `design/review-conversations`.
Status: Draft for review, revised after critique, 2026-12-10.

Docs (read in this order):
- `docs/design/review-conversations/summary.md` (this page)
- [`docs/design/review-conversations/research.md`](research.md): how Ask and the review store work today, timings, comparable systems, Claude Code auto mode
- [`docs/design/review-conversations/requirements.md`](requirements.md): personas, FR-1 to FR-24, NFR-1 to NFR-31, open questions Q1-Q18
- [`docs/design/review-conversations/proposals.md`](proposals.md): options A1-A3 and B1-B3, safety, recommendation, roadmap, where it runs, test plan

## Top findings

1. **Ask stalls by design.** It runs `claude --bg` with `--permission-mode default`; anything not allow-listed prompts, and a `--bg` session waits in "Needs input" with nobody attached. The likely first prompt is the Outline handbook `fetch` that the global CLAUDE.md asks for (not confirmed by a run). Research 1.3.
2. **About 3.6 s (measured) before anything shows**, all serial: `ls-remote` 1.4 s, agent-list refresh 0.78 s, clone 0.50 s, checkout 0.51 s, fetch 0.27 s, the rest 0.11 s. First answer token is an **estimated 20-120 s**, mostly tool turns (`gh pr view`, `gh pr diff`, file reads: est. 15-90 s) and user MCP/hook startup. Single runs on the ws-online pod. Research 1.2.
3. **No timeout** on the `ws` child the desktop runs (`runner.rs:81-100`): a network stall leaves the button spinning forever.
4. **The `claude-headless` runner already has most of the fix**: no user settings, MCP or plugins, a `ws`-written settings file, an `auto` policy with prompts as denials, ADR 0096 events. But every role inherits `DefaultAllow`, which includes `git push origin *`, `git commit`, `ws machine *`, `Edit` and `Write` (`headless_start.go:261`), and the mode check covers only `strict` (`session.go:884-890`).
5. **Auto mode is not a sandbox.** By default it allows pushing to the working repo and read-only HTTP; narrow allow rules skip the classifier; deny rules match the command as written, so `git -C … push` or `git -c … push` slip through. Only removing tools is firm.
6. **Nothing reads PR discussion back.** The review store is keyed by head sha, a finding keeps only the review URL, and no code lists comments or `isResolved` (research 1.4-1.5).
7. **Forges differ.** GitHub resolve state and resolve are GraphQL-only; Forgejo has no thread object, no reply endpoint and no resolve endpoint (Codeberg, 2026-12-10).

## Recommendation

**A2 + B2.** A2 runs Ask as a `claude-headless` child with a new `ask` role in
auto mode, prompts as denials, and a streaming dialog; the runner already does
the hard parts, while A1 (tune `--bg`) depends on unverified `--bg` behaviour
for the exact bug we are fixing. B2 mirrors forge threads per PR with a local
overlay for drafts and explanations; it is the only option that sees replies
from others, survives pushes and keeps resolve state in step with GitHub. A3
(pre-warmed sessions) is a later extension, only if measured first-token time
misses its goal.

## Roadmap (what ships first)

| Phase | Ships | Tasks |
|---|---|---|
| 0 | Dialog opens on click, optimistic selection, 30 s timeouts, timing marks; smoke tests K1-K4 with a decision rule; latency baseline | ~6 |
| 0b | Cache fast path for a pinned sha; `refs/pull/*` for fork PRs | ~3 |
| 1a | Safe `ask` role (Read/Grep/Glob, no inherited allow), auto-mode check and preflight, CLI only behind a flag | ~8 |
| 1b | Context bundle, Ask dialog with streaming and follow-ups, injection test | ~8 |
| 1c (optional) | `Bash` in Ask behind a default-deny hook and a required sandbox | ~5 |
| 2 | Read-only Conversations tab (GitHub sync, badges, whose turn) | ~10 |
| 3 | Explain, Draft reply, Post, Resolve (GitHub) | ~7 |
| 4-6 | Fix agent from a thread; Forgejo; warm Ask | ~6 / ~5 / ~8 |

## Auto-mode safety model

- **Can do:** read files in the Ask workspace, answer, draft text. Never waits on a prompt: blocked calls become one-line denials in the dialog.
- **Cannot do:** edit, write, push, post, fetch URLs or run shell commands. v1 Ask has only `Read`, `Grep`, `Glob`, and its settings allow nothing else.
- **No credentials in reach:** forge tokens and `gh` config are stripped from the child's environment; the workspace repo holds no token.
- **Forge text is data:** other people's comments go in a workspace file, fenced and labelled, not in the user turn (where they could pass as user intent). Secret-looking strings are redacted.
- **Fail closed:** wrong `claude` version, a model the provider does not allow, or Claude starting in another mode stops the run with `auto_mode_unavailable`. No silent fallback.
- **People post:** only a click in the desktop (or a person's TTY) posts or pushes; drafts show the exact text, flag new links, and carry an invisible idempotency marker.
- **Later, `Bash` and the fix agent:** a `PreToolUse` allowlist hook with `onFailure: "block"` is the only Bash gate, plus a required sandbox. The classifier and `autoMode.environment` are defence in depth only.

## Decisions needed from you

These block or shape Phase 0 and Phase 1. Defaults apply if you do not answer.

1. **Q9 Auto mode unavailable: fail or fall back?** Default: fail with a clear reason; opt-in setting "Ask fallback: strict".
2. **Q10 `Bash` in Ask v1?** Default: no; Read/Grep/Glob plus the bundle, `Bash` in Phase 1c.
3. **Q12 Minimum Claude Code version?** Default: v2.1.302; older installs get "update Claude Code".
4. **Q1 Model?** Default: `claude-sonnet-5-5` for Ask, Explain and Draft; the Reviews model for fix agents.
5. **Q2 Load your global CLAUDE.md (handbook rule) in Ask?** Default: no; Ask uses `ws`'s own short instructions, so handbook rules do not apply there.
6. **Q11 Send private-repo and third-party comment bodies to Claude?** Default: yes for your own repos, ask once per private org repo, always redact secrets.
7. **Q18 Forge text in a file (safer, +1 turn) or in the user turn (faster)?** Default: file; revisit after injection test T3.
8. **Q17 Keep the classic `--bg` Ask?** Default: one release behind a setting, then remove.
9. **Q14 Ask and threads on remote environments in v1?** Default: no, controller only.

Later phases also need Q3-Q8, Q13, Q15 (fix-agent policy, default `accept-edits`) and Q16 (retention, default 30 days); see [requirements §6](requirements.md#6-open-questions-for-the-owner).
