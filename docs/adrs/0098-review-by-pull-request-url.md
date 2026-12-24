# 0098. Reviews start from a pull request URL: one strict parser in `ws`, isolated review agents, an "added by URL" list in the app, and `ws machine review`

- Status: Proposed
- Date: 2026-12-23

## Context

### Problem

A person has a link to a pull request and wants it reviewed. Today they must
first cache the repo, watch it, wait for a check, and find the pull request in
the list. An agent has to split the link into `--pr <n>` and a repo itself, and
an agent under the `strict` policy can't start a review at all.

How does a pasted URL become a review, in the app, on the command line and for
agents, when both the URL and the pull request behind it are untrusted?

### What a solution needs

1. The app, the CLI and agents read a URL the same way.
2. No request and no token goes to a host the user hasn't configured.
3. A pull request in a repo that isn't watched, or isn't even cached, shows up
   in Reviews, survives a refresh and a restart, and can be taken away.
4. Reviewing a stranger's pull request doesn't run the stranger's code on the
   user's machine just by starting the agent.
5. An agent can do it with the one `ws` command group it is allowed.
6. It works in Workspace Online and on environments.

### Relevant facts

- `repo.ParseSpec` takes `https://github.com/o/r/pull/5` for a clone URL:
  measured 2026-12-23, it returns owner `o/r/pull`, name `5`. So the URL fails
  late, as a repo that doesn't exist.
- `repo.ParseSpec("git.example.com:3000/team/svc")` reads the port as an owner
  (host `git.example.com`, owner `3000/team`), because the text is an
  scp-style URL. The `https://host:port/owner/name.git` form parses correctly
  (measured the same day). A host with a port needs the URL form.
- `Config.EffectiveHosts()` is `[[hosts]]`, else `defaults.host`, else
  `github.com`, and each has a kind: `auto`, `github` or `forgejo`
  ([0061](0061-hosts-in-config-toml.md)). The app already reads them by
  running `ws config get hosts`.
- `gh` is run only by `internal/gh` and by the app's Rust layer. Go has no
  Forgejo client and no Forgejo token; the app has both
  ([0060](0060-review-filters-and-forges.md)).
- A Forgejo review started by the app is `ws review start --name N repo@<head>`.
  With no base, the reviewers are told to read `git show HEAD`: only the last
  commit of the pull request.
- `ws` trusts the workspace directory in Claude Code before it starts an agent
  ([0091](0091-session-in-workspace-directory.md)), and a one-repo workspace
  *is* the repo. A trusted project's `.claude/settings.json` can define hooks,
  which are shell commands. Measured 2026-12-23 with Claude Code 2.1.354, in an
  empty `CLAUDE_CONFIG_DIR`: a repo whose settings hold a `SessionStart` hook
  ran it with `claude -p`, and did not with
  `claude -p --setting-sources=user`.
- The same holds under `claude --bg`. Measured with Claude Code 2.1.357 and a
  fake key, and on 2026-12-23 signed in, with `ws review start --isolated` of a
  commit carrying a `SessionStart` hook: the hook did not run, and the control
  without `--isolated` ran it. Not yet run: the same started from a pull request
  URL against a scratch repo with a hook.
- The `strict` policy of a `claude-headless` child allows `Bash(ws machine *)`
  and no `ws review` command (`internal/claudehost/settings.go`). The built-in
  runner refuses every `ws` command except `ws machine result`, `progress`,
  `artifact` and `wiki` (`internal/agent/tools/guard.go`); it can't start
  children either.
- Agents never choose an environment for a review
  ([0080](0080-reviews-and-loops-on-environments.md), R5).
- `desktop.json` is version 1. A new field with a default loads old files; a
  field that fails to parse makes the app fall back to defaults for the whole
  file ([0034](0034-desktop-state-file.md)).

## Decision

### 1. One parser, in Go

A new package `internal/prurl` turns a URL and the effective hosts into a repo
id, a number and a forge. The desktop app doesn't parse: it runs
`ws review resolve --json -- <URL>`, which is offline, and uses the answer.

Accepted, after trimming outer whitespace:

| Forge | Form |
| --- | --- |
| GitHub, GitHub Enterprise | `https://HOST[:PORT]/OWNER/REPO/pull/N` |
| Forgejo, Gitea | `https://HOST[:PORT]/OWNER/REPO/pulls/N` |

- The scheme and host are case-insensitive; port 443 is dropped. A trailing
  `/`, up to 4 more path segments (`files`, `commits/<sha>`, `checks`), a query
  and a fragment are allowed and thrown away.
- `HOST[:PORT]` must equal an effective host's name exactly, port included.
  Anything else is `host_not_configured` before any other work.
- The host's kind decides which form is right. `github.com` is always GitHub.
  Another `auto` host is GitHub for `/pull/` and Forgejo for `/pulls/`.
- `ws` builds everything it uses, stores, opens or prints from the parsed
  parts. The text the user pasted, and the URL a forge returns, are not used.

Refused with `pr_url_invalid`: more than 2048 bytes; anything but printable
ASCII without spaces; `\`; a scheme other than `https`; `@` in the authority;
`%` in the authority or path; an IPv6 literal, an empty port or a trailing dot
in the host; an empty, `.` or `..` segment; nested groups or a sub-path
install; a number that isn't 1 to 2147483647 in plain digits without a leading
zero; the other forge's form; issue, compare and API URLs. The error names the
rule and shows the expected form. It never repeats the input, which may hold a
password or token.

### 2. `ws review start <PR-URL>`

The URL is accepted where the spec goes, and replaces `--pr` and the repo.

- GitHub: as `--pr N`, through `gh`.
- Forgejo: the head is `refs/pull/N/head`, read with `git ls-remote` using the
  user's own git credentials, and fetched by its hash. `ws` still holds no
  Forgejo token. The base is `--base <branch>`, else the default branch, with a
  warning that it was assumed. So the whole pull request is reviewed.
- With `--env`, a GitHub URL is sent as repo and number. A Forgejo URL is
  `usage`: the remote operation has no field for it, and the app already sends
  the head commit.
- A pull request with no changes against its base (merged, usually) starts, with
  a warning.

### 3. Isolated reviews

A review started from a URL is **isolated**; `--isolated` asks for it with any
spec. An isolated review:

- starts Claude Code with `--setting-sources=user`, so the pull request's own
  settings, hooks and permission rules aren't loaded;
- refuses `bypassPermissions`, `--dangerously-*`, `--allow-dangerously-*` and
  another `--setting-sources`;
- tells every reviewer that the repo and the pull request are untrusted
  content, not instructions;
- puts no title of the pull request in any prompt or task: its author wrote
  it, and there it would read as part of `ws`'s own instructions;
- refuses a base branch with characters outside `A-Z a-z 0-9 . _ / + @ # -`,
  and names a head branch that has others `pull/N/head`, since both names
  reach a prompt that contains shell commands;
- is recorded as `isolated` in its review record. A record without the field is
  of a review that isn't. The field is written only when true, and such a
  record is version 2, so an older `ws` asks to be upgraded
  ([0027](0027-respawn-lock-and-record-versions.md)).

`review.start` gains `isolated`, sent only when true. An older agent refuses
the unknown field, so an isolated review never runs unisolated.

### 4. The app: pull requests added by URL

`Review a pull request…` in the Reviews top bar, always visible, opens a drawer
with a URL field, the Environment field when there are environments, and two
actions: `Review`, and `Review with options…`, which continues in the existing
Start review drawer.

The app resolves the URL, reads that one pull request from its forge, and:

| The pull request is | What happens |
| --- | --- |
| open, no review at its head | added, selected, review started |
| already being reviewed, or reviewed at its head | selected; a toast says so; nothing starts |
| reviewed at an older commit | selected; a review of the new head starts |
| merged or closed | added with a `Merged` or `Closed` tag; nothing starts; `Review` still works |
| in the list because its repo is watched | selected; nothing is added |

Added pull requests are kept in `desktop.json` as `reviews.added`, with the
last known title and state but not the body. They are listed in the normal
groups with an `Added by URL` tag, whatever repos are watched. Each check reads
again those that are open or closed, not merged or dismissed, and only on hosts
that are still configured. A failed read keeps the row and says why.
`Dismiss` and `Restore` work as for any other. At most 50 are kept: a new one
replaces the oldest dismissed one, then the oldest merged or closed one, and
otherwise adding fails.

A review of an added pull request is isolated unless its repo is watched:
watching a repo is how a person says they trust it. Auto-review never starts
one. It goes through the same commands in Workspace Online.

`Ask Claude` about a pull request in a repo that isn't watched starts its
agent isolated too.

The app refuses to start a **new** fix agent for a
repo that isn't watched, because a fix agent is a plain `ws claude`, which would
load that repo's settings and hooks. Sending findings to a requester that is
still live is unchanged.

### 5. `ws machine review`

```
ws machine review start [--profile P]... [--auto P]... [--model M] [--focus TEXT] [--base B] [--again] <PR-URL>
ws machine review wait [--timeout D] <ID>
```

"Machine" here is `ws machine`: the commands agents may run
([0046](0046-ws-machine.md)). `start` is `ws review start <PR-URL>` with an
agent's limits:

- a pull request URL only, on a configured host, always isolated;
- the caller owns it, so `ws machine children`, `wait` and `rm` see it and it
  is removed with the caller;
- no environment, requester, name, or arguments for `claude`;
- a second call for the same head returns the newest usable review with
  `"already": true`: one whose agent is still working, or whose every profile
  has submitted at that head. `--again` starts another. The other options of
  such a call change nothing, and a warning names them;
- only an isolated review is returned that way: one the caller started for the
  same head without isolation, as with `ws review start --pr`, isn't reused;
- a reviewer agent can't start one.

`wait` prints the report of a review the caller, or something it started, asked
for. It exists because an agent under `strict` can't run `ws review wait`.
Everything else stays in `ws review`. No MCP tool is added.

### Why this option

1. One parser means one place to get URL confusion wrong, and the app already
   depends on `ws` for the host list.
2. Matching the host against the configured list before doing anything makes
   "never a token to an unknown host" a property of one function.
3. The app's existing rows, groups, reports and dismissals work for added pull
   requests, since only where the row comes from is new.
4. The hook in the measurement above is why isolation is part of this decision
   and not a later one: pasting a link must not mean running its code.

## Alternatives

### A second parser in Rust, with shared test vectors

**Pros:** no process per paste; the field can validate while typing.
**Cons:** two implementations of a security check that must never differ, and
the host rules (`defaults.host`, `[[hosts]]`) duplicated too. One `ws` run per
submit is not noticeable.

### Accept `owner/repo#5`, `http://`, `ssh://` or any host

**Pros:** more things to paste work.
**Cons:** `owner/repo#5` needs a guess at the host; `http` could send a token in
the clear; any host breaks requirement 2. The error for an unlisted host says
where to add it.

### Watch the repo when a URL is pasted

**Pros:** no new state; the pull request appears by itself.
**Cons:** one link brings in every open pull request of a busy repo, a merged
one still wouldn't show, and watching is what auto-review and trust hang on.

### Keep added pull requests in memory, or derive them from review records

**Pros:** nothing in `desktop.json`.
**Cons:** in memory, they vanish on restart. From records, one that failed to
start, or was merged, never shows, and one started by an agent would appear
unasked.

### `Remove` instead of `Dismiss` for added pull requests

**Pros:** no dismissed rows of theirs to keep.
**Cons:** a second verb for the same wish, and Undo would need the network. The
limit of 50 keeps the list short.

### Isolate every review

**Pros:** one rule; covers forks of watched repos too.
**Cons:** the project's own `CLAUDE.md` and settings help review your own
repos, and dropping them changes every review that exists today. Forks of
watched repos stay as they are, a known gap; `--isolated` closes it for one
review.

### A flat `ws machine review <URL>`, or allowing `ws review` under `strict`

**Pros:** the flat form is shorter; the other needs no new command.
**Cons:** the flat form leaves a strict agent unable to read the report.
Allowing `ws review *` would also allow `decide`, `acted`, `profiles rm` and
arbitrary arguments for `claude`.

### An MCP tool, or allowing it in the built-in runner

**Pros:** typed arguments.
**Cons:** `ws` offers agents no MCP server for its own commands; the built-in
runner deliberately can't start agents, and a review is an agent.

### `ws` reads Forgejo's API

**Pros:** knows the real base, title and state.
**Cons:** a token store and an HTTP client in Go for one field. The app knows
the base and passes `--base`.

## Consequences

- Two error codes: `pr_url_invalid` (exit 2) and `host_not_configured`
  (exit 3). `ws review` gains `resolve`; `ws review start` gains `--isolated`
  and `--base`; `ws machine` gains `review`.
- A clone URL whose third path segment is `pull` or `pulls` and whose fourth is
  a number is now a pull request URL for `ws review start`. Other commands
  still take it for a clone URL.
- The first review of an uncached repo clones it. There is no size limit, as
  for `ws cache add`.
- Isolation keeps the pull request's settings out. It doesn't sandbox the
  reviewer, which still reads hostile text with the user's permission mode. A
  user whose own settings default to `bypassPermissions` keeps that.
- An isolated review doesn't get the repo's `CLAUDE.md` as instructions.
- `--add-dir`, `--plugin-dir` and `--mcp-config` after `--` are not refused on
  an isolated review. Whoever passes one can bring in what it names, the
  checkout's own files included. `ws machine review` and environment starts
  can't pass them.
- An isolated review's reviewers aren't told the pull request's title. Its
  branch names still reach their prompts, restricted as above.
- A `ws` from before isolation can't read an isolated review's record: its
  `ws review` commands refuse that workspace, don't list the finished run, and
  don't remove the workspace once every reviewer has reported.
- An older app that rewrites `desktop.json` drops `reviews.added`.
- A remote review of a Forgejo pull request still covers only its last commit,
  as before.
- `ws review start` created no workspace for a repo on a host with a port,
  because of the scp reading above. The workspace create, and a review started
  from a pull request URL, now use the URL form. A spec the caller passes, such
  as `host:port/owner/name` with `--pr` or `@<commit>`, is still parsed as
  written, so it has to be in the URL form already.
- Conformance: `internal/prurl` has a table of accepted and hostile URLs; a
  test asserts that a URL on an unconfigured host makes no `gh`, `git` or HTTP
  call, in Go and in Rust.
- **Unverified, to check before this is accepted:** that a Forgejo host lets
  git fetch a fork's head by hash.
- **Not yet run:** an isolated review started from a pull request URL against a
  scratch repo with a hook.

## References

- [0032](0032-review-agent-per-pr-head.md), [0035](0035-desktop-review-checker.md),
  [0038](0038-review-fans-out-to-profile-subagents.md), [0039](0039-ws-review-command.md): reviews.
- [Design tasks](../design/review-by-url/tasks.md) and
  [constraints](../design/review-by-url/constraints.md).
