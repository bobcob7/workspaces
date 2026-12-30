# workspaces

`ws`: a CLI that gives each AI agent, or shell, its own disposable workspace.

A **workspace** is a short-lived directory containing git repositories, each
checked out at a requested branch, tag, or commit, or nothing at all. Repositories are cloned
from a **local cache** of upstream repos, so creating a workspace is fast, works
with short names, and doesn't re-download history every time.

```console
# Hand a task to a Claude Code agent in a new workspace
$ ws claude --name fix-login buff-bear -- "Fix the login bug"
fix-login-d8efb24f  e8cdf5d8  /Users/me/Library/Application Support/workspaces/workspaces/fix-login-d8efb24f

# Open a shell in a new workspace with two repos
$ ws shell buff-bear@feat/new-thing bobcob7/other-repo@v1.2.0

# Restart agents after a reboot
$ ws restore

# Give every agent a new environment (a rotated token, new MCP servers,
# a Claude Code update); run from a shell that has the change
$ ws restart
```

Agents run as Claude Code background sessions, so `claude agents`,
`claude attach`, and `claude logs` work on them. Each workspace lives as long
as its session: an agent's workspace is removed when its session is deleted
(`claude rm` or `ws rm`), so its conversation can be reviewed next to the
code until then, and a shell's workspace is removed when the shell exits.
Agents learn the tool by running `ws llm`, which tells them to use only
[`ws machine`](docs/tools/ws-machine.md) (and `ws review`); the other
commands are for people and the desktop app. A [desktop app](desktop/README.md)
shows every agent's status, attaches to them, and starts new ones; its Inbox
holds what agents [tell and ask you](docs/tools/ws-machine.md#ws-machine-send-ask-reply-and-inbox). [Workspace Online](docs/online.md)
runs the same app on a server, in Docker, for any browser. Common questions, including what `ws`
does about Claude Code's folder trust, are in the [Q&A](docs/qa.md). How the app's UI should look and behave
is in the [UI design system](docs/ui/README.md).

> **Status:** in progress; see the [roadmap](#roadmap). The commands
> described here are decided in the [ADRs](docs/adrs/README.md).

## Concepts

### Repository specs

Every command that takes a repository accepts a **repo spec**:

```
[[host/]owner/]name[@ref]
<url>[@ref]
```

| Spec                                   | Resolves to                                         |
| -------------------------------------- | --------------------------------------------------- |
| `buff-bear`                            | `github.com/bobcob7/buff-bear` (via cache or config) |
| `bobcob7/buff-bear`                    | `github.com/bobcob7/buff-bear`                      |
| `github.com/bobcob7/buff-bear`         | `github.com/bobcob7/buff-bear`                      |
| `git@github.com:bobcob7/buff-bear.git` | `github.com/bobcob7/buff-bear`                      |
| `buff-bear@feat/new-thing`             | branch `feat/new-thing`                             |
| `buff-bear@v1.2.0`                     | tag `v1.2.0`                                        |
| `buff-bear@3f2a9c1`                    | commit `3f2a9c1`                                    |

Short names are resolved by searching the cache first, then by trying the
default owners from configuration. Ambiguous names are an error, never a guess.
See [0007](docs/adrs/0007-repo-spec-syntax-and-resolution.md).

### Repository cache

Each upstream repository is stored once as a bare clone under the cache
directory (default `$CONFIG_DIR/cache/repos/<host>/<owner>/<name>.git`). The
cache is the index: listing, searching, and short-name resolution are derived
from its layout. Before a workspace is created, every involved cache repo is
fetched so workspaces start from current upstream state.
See [0008](docs/adrs/0008-repository-cache.md).

### Workspaces

A workspace is a directory under the workspace root (default
`$CONFIG_DIR/workspaces`) containing one directory per repository, named after
it, even when there is only one
([0100](docs/adrs/0100-single-repo-in-a-subfolder.md); a workspace made by an
older `ws` keeps the layout it was made with). A new one-repo workspace's agent
starts above the repo, so the repo's Claude Code settings (deny rules
included), hooks and `.mcp.json` don't load
([issue 203](https://github.com/bobcob7/workspaces/issues/203)). `ws` keeps its own state about the workspace (metadata,
session record) in `$CONFIG_DIR/state/<id>/`
([0012](docs/adrs/0012-workspace-layout.md)). Each repository is a
hard-linked clone of the cache, not a git worktree
([0017](docs/adrs/0017-clones-not-worktrees.md)), with two remotes:

| Remote   | URL                                  | Purpose                              |
| -------- | ------------------------------------ | ------------------------------------ |
| `origin` | upstream (e.g. `git@github.com:...`) | default for fetch, pull, and push    |
| `cache`  | local cache path                     | fast, offline fetches of known refs  |

See [0009](docs/adrs/0009-workspace-repository-remotes.md).

### Remote children and scopes

A person grants an agent a scope with `ws claude --env-scope <name>`, or
`[environments] default_scope` in `config.toml`. The desktop's New agent
preselects `default_scope`: duplicates are dropped, at most 64 names are kept
(63 besides the agent's own environment), and the dialog refuses to start above
64. If `default_scope` can't be read, the dialog warns and the agent starts with
its own environment only. The agent may then start a
child on one of those environments with `ws machine spawn --env <name>`. The
controller checks each request against its own ledger, so an agent on one
machine can't reach past what was granted to its workspaces. `ws machine wait`
copies a finished remote child's result and report into the local state.
`ws list` nests a remote child under its parent in the table, and
`ws list --parent <id>` lists the children on every environment. `-q` stays
local-only; with `--parent`, `--env` names the parent's environment, and the
children on other environments are still listed.

## Commands

`ws` is a single binary with subcommands
([0014](docs/adrs/0014-command-set.md)):

| Command                                  | Purpose                                              |
| ---------------------------------------- | ---------------------------------------------------- |
| [`ws claude`](docs/tools/ws-claude.md)   | New workspace with a Claude Code background agent    |
| [`ws shell`](docs/tools/ws-shell.md)     | New workspace with an interactive shell, here or on an environment |
| [`ws attach`](docs/tools/ws-attach.md)   | Attach this terminal to a workspace's Claude Code agent, here or on an environment |
| [`ws restore`](docs/tools/ws-restore.md) | Restart agents after a reboot or crash               |
| [`ws restart`](docs/tools/ws-restart.md) | Restart all agents with a fresh environment          |
| [`ws continue`](docs/tools/ws-continue.md) | Carry on agents stopped by a usage limit once it resets |
| [`ws loop`](docs/tools/ws-loop.md)       | Start an agent in a new workspace every period       |
| [`ws list`](docs/tools/ws-list.md)       | List workspaces and their sessions                   |
| [`ws rm`](docs/tools/ws-rm.md)           | Remove workspaces and their sessions now             |
| [`ws stop`](docs/tools/ws-stop.md)       | Stop the Claude Code agents of workspaces, here or on an environment |
| [`ws rename`](docs/tools/ws-rename.md)   | Change a workspace's display name                    |
| [`ws hide`](docs/tools/ws-hide.md)       | Hide a workspace from default views, or `unhide` it  |
| [`ws cache`](docs/tools/ws-cache.md)     | Manage, search, and resolve cached repos             |
| [`ws config`](docs/tools/ws-config.md)   | List, read, and change `config.toml`'s settings      |
| [`ws review`](docs/tools/ws-review.md)   | Start structured reviews and triage their reports    |
| [`ws artifact`](docs/tools/ws-artifact.md) | Hidden: share files with agents and read their comments |
| [`ws wiki`](docs/tools/ws-wiki.md)       | Hidden: read and edit the wiki for people and the desktop app |
| [`ws machine`](docs/tools/ws-machine.md) | For agents: start, list, and remove their child workspaces, and send and ask messages |
| [`ws message`](docs/tools/ws-message.md) | For people: message agents, answer their questions, and read the feed |
| [`ws llm`](docs/tools/ws-llm.md)         | Print guidance for AI agents                         |

Share screenshots and documents with agents: people use the desktop app's Artifacts section or the hidden `ws artifact` command (it is not in `ws --help`; see [`ws artifact`](docs/tools/ws-artifact.md)), and agents use `ws machine artifact`, on this machine or on a remote environment: the same commands, with the remote's agent reaching this controller's store ([0087](docs/adrs/0087-artifacts-from-remote-environments.md)).

Commands are non-interactive, write results to stdout and diagnostics to
stderr, and take `--json` for machine-readable output
([0016](docs/adrs/0016-output-contract.md)). See the
[command reference](docs/tools/README.md).

## Locations and configuration

| What           | Where                                                     |
| -------------- | --------------------------------------------------------- |
| `CONFIG_DIR`   | `--config-dir`, else `$WS_CONFIG_DIR`, else `os.UserConfigDir()/workspaces` (`~/.config/workspaces` on Linux, `~/Library/Application Support/workspaces` on macOS) |
| Config file    | `$CONFIG_DIR/config.toml`, generated with comments on first run; [schema](docs/config.md#schema) |
| Repo cache     | `$CONFIG_DIR/cache/`                                      |
| Workspaces     | `$CONFIG_DIR/workspaces/`; each removed when its session is gone ([0015](docs/adrs/0015-workspace-lifetime-follows-session.md)) |
| Workspace state | `$CONFIG_DIR/state/<id>/`: metadata and the session record |
| Agent pointer  | `$CONFIG_DIR/workspaces/CLAUDE.md`: tells agents to run `ws llm` |

See [Configuration](docs/config.md) for how `CONFIG_DIR` is chosen, the
`config.toml` schema, and how to use SSH instead of HTTPS, and
[Workspace state](docs/state.md) for what `ws` keeps under it, its locks,
and when workspaces are removed.

## Install

Download the binary for your platform from the
[latest release](https://github.com/bobcob7/workspaces/releases/latest),
check it against `SHA256SUMS`, and install it on your `PATH` as `ws`:

```console
$ os=$(uname -s | tr '[:upper:]' '[:lower:]')
$ arch=$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')
$ base=https://github.com/bobcob7/workspaces/releases/latest/download
$ curl -fLO "$base/ws-$os-$arch" -fLO "$base/SHA256SUMS"
$ shasum -a 256 --check --ignore-missing SHA256SUMS
$ mkdir -p ~/.local/bin && install -m 755 "ws-$os-$arch" ~/.local/bin/ws
```

On Linux without `shasum`, check with
`sha256sum --check --ignore-missing SHA256SUMS`.

The macOS binaries aren't signed with an Apple Developer ID or notarized;
the arm64 one has only the Go linker's ad-hoc signature. Downloaded with
`curl` as above, they run. Downloaded with a browser, Gatekeeper blocks
them; clear the quarantine flag with
`xattr -d com.apple.quarantine ws-darwin-<arch>` before installing.

Releases have binaries for darwin and linux, on amd64 and arm64, built
with `CGO_ENABLED=0`, so the linux ones are static
([0002](docs/adrs/0002-implementation-language.md)). To build from source
instead, run `make build` and copy `bin/ws`.

## Requirements

- `git` 2.23 or newer on `PATH`; `ws` shells out to it
  ([0003](docs/adrs/0003-use-git-cli.md))
- Claude Code 2.1.302 or newer, with background sessions (`claude --bg`),
  on `PATH` for `ws claude`; the version is enforced. Last tested with 2.1.304
- Go 1.27+ to build ([0002](docs/adrs/0002-implementation-language.md))

## Roadmap

Each step builds on the ones before it. A command is done when it matches
its page in [`docs/tools`](docs/tools/README.md), with unit tests.

- [x] **CLI skeleton**: every command and flag as a stub; error codes, exit
  codes, and JSON output; golangci-lint and the Makefile
  ([0005](docs/adrs/0005-cli-framework.md), [0016](docs/adrs/0016-output-contract.md))
- [x] **Config**: resolve `CONFIG_DIR`; read `config.toml`, writing a
  commented default when it's missing; `--config-dir` and `WS_CONFIG_DIR`
  ([0011](docs/adrs/0011-config-dir.md))
- [x] **Git runner** `internal/git`: the only place git runs, with
  `GIT_TERMINAL_PROMPT=0` and the 2.23 version check
  ([0003](docs/adrs/0003-use-git-cli.md))
- [x] **Repo specs**: parse `repo@ref`, canonical ids, upstream HTTPS URLs
  ([0007](docs/adrs/0007-repo-spec-syntax-and-resolution.md),
  [0019](docs/adrs/0019-https-upstream-urls.md))
- [x] **Cache**: bare clones, refspecs, fetch with prune, locking; short-name
  and ref resolution; `ws cache`; Time Machine exclusion for
  `cache/` ([0007](docs/adrs/0007-repo-spec-syntax-and-resolution.md),
  [0008](docs/adrs/0008-repository-cache.md), [0011](docs/adrs/0011-config-dir.md))
- [x] **Workspaces**: ids and `--name`, `state/<id>/workspace.toml`,
  hard-linked clones with `origin` and `cache` remotes, the deletion guard;
  Time Machine exclusion for `workspaces/`; `ws cache prune`
  ([0009](docs/adrs/0009-workspace-repository-remotes.md),
  [0012](docs/adrs/0012-workspace-layout.md),
  [0017](docs/adrs/0017-clones-not-worktrees.md))
- [x] **`ws shell`**: run the shell under the session lock, remove the
  workspace when it exits
  ([0015](docs/adrs/0015-workspace-lifetime-follows-session.md),
  [0023](docs/adrs/0023-shell-session-keeps-creation-lock.md))
- [x] **Claude Code client** `internal/claude`: the only place claude runs;
  `claude --bg`, `agents --json`, `stop`, `rm`, `respawn`, `daemon`, and the
  2.1.302 version check ([0015](docs/adrs/0015-workspace-lifetime-follows-session.md),
  [0024](docs/adrs/0024-claude-code-client.md))
- [x] **`ws claude`**, including the trust error and attaching without a
  prompt ([0014](docs/adrs/0014-command-set.md),
  [0025](docs/adrs/0025-ws-claude-session-hand-off.md))
- [x] **Lifetime**: remove workspaces whose session is gone; `ws list`,
  `ws rm` ([0015](docs/adrs/0015-workspace-lifetime-follows-session.md),
  [0026](docs/adrs/0026-removal-pass-timing.md), [state](docs/state.md))
- [x] **`ws restore`** ([0015](docs/adrs/0015-workspace-lifetime-follows-session.md),
  [0027](docs/adrs/0027-respawn-lock-and-record-versions.md)):
  respawns, one at a time, each stopped session that Claude Code lists in
  its own workspace
- [x] **`ws restart`**, under the respawn lock
  ([0018](docs/adrs/0018-restart-claude-daemon.md),
  [0027](docs/adrs/0027-respawn-lock-and-record-versions.md))
- [x] **`ws llm`**: embedded guides with the coverage test, and
  `workspaces/CLAUDE.md`, written if missing
  ([0014](docs/adrs/0014-command-set.md))
- [x] **Desktop app** ([0029](docs/adrs/0029-desktop-app.md), proposed):
  agents grouped by status, attach and reply, new agents and shells
- [x] **Release**: `make dist` binaries for darwin and linux, amd64 and
  arm64, with `SHA256SUMS`; CI, and a GitHub release from **Run workflow** or a `v*` tag
  ([0002](docs/adrs/0002-implementation-language.md), [0104](docs/adrs/0104-release-versions-from-commits.md))
- [x] **Structured reviews**, forked from loam-refinery ([design](docs/design/loam-refinery-reviews/README.md),
  [0037](docs/adrs/0037-review-engine-forked-from-loam-refinery.md)–[0042](docs/adrs/0042-review-profile-management.md),
  [0045](docs/adrs/0045-finished-reviews-are-removed.md), accepted): `ws review
  start`, `wait`, `report`, `list`, `profiles`, `decide`, and `acted`, with
  `prime`, `describe`, and `submit` for the reviewer agents; one subagent per
  reviewer profile; findings triaged, commented, and fixed from the desktop
  app ([0041](docs/adrs/0041-desktop-acts-on-findings.md))
- [x] **`ws continue`** ([0047](docs/adrs/0047-ws-continue-after-usage-limit.md),
  proposed): carries on agents stopped by a 5-hour or weekly limit once it
  resets, only while the Mac is fully awake
- [x] **`ws loop`** ([0048](docs/adrs/0048-agent-loop-scheduler.md),
  proposed): starts an agent with the same prompt in a new workspace
  every period, from launchd or the desktop app's Loops section
  ([tasks](docs/design/agent-loop-scheduler/tasks.md))
  Each loop also keeps a run history and a memory its runs share
  ([0056](docs/adrs/0056-loop-history-and-memory.md), proposed); see
  [`ws loop`](docs/tools/ws-loop.md). Its runs are hidden in Agents by
  default (`--show` changes that). A run that is blocked, recording a
  `BLOCKED` verdict for a question, or idle without a verdict, is shown and
  notified once ([0057](docs/adrs/0057-loop-visibility-and-blocked-runs.md),
  proposed).
- [x] **Remote environments, core**: `ws env`, enrollment, the CA, the broker
  in the daemon ([0073](docs/adrs/0073-environment-agent-is-ws.md),
  [0074](docs/adrs/0074-mqtt-transport-embedded-broker.md),
  [0075](docs/adrs/0075-environment-enrollment-and-certificates.md)), and
  `ws env agent`, which runs on the remote machine
- [x] **Remote environments, operations**: `ws claude --env`, `ws list --env`,
  the nine operations of the environment agent, and the environment fields of
  `ws list --json`
  ([0072](docs/adrs/0072-remote-environments.md),
  [0076](docs/adrs/0076-environment-platforms-and-phasing.md))
- [x] **Remote environments, terminals and desktop**: `ws shell --env` and
  `ws attach` over the terminal streams of
  [0074](docs/adrs/0074-mqtt-transport-embedded-broker.md), `ws stop` and
  `--env` on `ws rm`, `ws rename`, `ws hide` and `ws unhide`, `ws list`
  showing every environment (`-q` stays local), and in the desktop app and
  Workspace Online Settings › Environments, an Environment picker, badges,
  a filter and an offline state on the Agents list, and an integrated
  terminal on a remote workspace ([design](docs/design/remote-environments/tasks-ui.md)).
  Not yet: a remote agent's conversation view, stopping a `ws` runner agent
  on a remote, and Windows
- [x] **Artifacts** ([0078](docs/adrs/0078-artifacts.md), [0079](docs/adrs/0079-artifact-comments-and-anchors.md), [0087](docs/adrs/0087-artifacts-from-remote-environments.md)): done
- [x] **Artifact links** ([0084](docs/adrs/0084-bidirectional-artifact-links.md)): done
- [x] **Wiki** ([0088](docs/adrs/0088-wiki.md), [tasks](docs/design/wiki/tasks.md)): `ws wiki` and
  `ws machine wiki`, projects, conversation references, `ws wiki serve`, the
  global wiki's offline cache with `ws wiki sync`, the desktop app's Wiki
  section, and the end-to-end tests
- [ ] **Windows environment agent** ([0081](docs/adrs/0081-windows-environment-agent.md),
  proposed): `ws env agent run` built natively for Windows, with terminals and
  `agent.send` on ConPTY ([0086](docs/adrs/0086-windows-conpty-terminals.md))
  ([design](docs/design/env-windows/tasks.md)). Cross-built, vetted and linted for
  amd64 and arm64; an allow-list of packages tested on windows-latest; not yet
  run on a Windows machine with Claude Code
- [x] **claude-headless runner** ([0093](docs/adrs/0093-agent-sessions.md), [design](docs/design/agent-sessions/design.md)): `ws machine spawn --runner claude-headless` runs Claude Code as `claude -p` in the `ws` daemon (the daemon holds claude's pipes; no `ws` host process per session, though `claude -p` is still one process per session) (opt-in; needs Claude Code 2.1.337 or newer; `make e2e-claude`)
- [ ] **Notifications** ([design](docs/design/notifications/design.md),
  [0100](docs/adrs/0100-single-repo-in-a-subfolder.md)–[0103](docs/adrs/0103-claude-questions-through-ws.md)).
  Phase 1, in 0.12.0: `ws machine send person` and `ask person`, the Inbox in
  the desktop app and Workspace Online with push, items for blocked actions and
  untrusted folders, and no `AskUserQuestion` for new agents on this machine.
  [Not verified in phase 1](docs/design/notifications/design.md#status).
  Phase 2 ([design](docs/design/notifications/phase2-design.md),
  [0105](docs/adrs/0105-agents-without-a-terminal.md)): headless and `ws` runner
  agents on this machine ask and tell the person too, `ws` runner loop runs can
  end `BLOCKED`, and the apps handle agents that have ended or have no terminal.
  Not verified in phase 2: a real model, a denial by the real auto mode
  classifier in a headless session, the apps against a live headless or `ws`
  agent, and macOS and Windows.
  Phases 3 and 4 of the [spec](docs/design/notifications/spec.md#implementation)
  (remote machines, popup buttons) aren't built.

Longer term, `ws` aims to depend on no particular model, provider or
agent harness, with Claude Code staying the default until measured runs
say otherwise: see the [model and provider roadmap](docs/roadmap.md) and
[0071](docs/adrs/0071-claude-code-default-runner-as-peer.md).

## Development

```console
$ make build      # bin/ws
$ make test
$ make lint       # golangci-lint; `make fmt` applies its formatters
$ make dist       # dist/: a binary per platform, and SHA256SUMS
$ make desktop    # desktop app bundle; `make desktop-dev`, `make desktop-test`
```

CI lints, tests, and builds every pull request on Linux and macOS
(Linux on Woodpecker, see [`.woodpecker/ci.yaml`](.woodpecker/ci.yaml); macOS and the
Workspace Online image on GitHub Actions).

### Releasing

In GitHub, open **Actions**, **Release**, **Run workflow**, on `main`. The
[release workflow](.github/workflows/release.yml) works out the version from
the commits since the last release, runs CI, tags the commit, and publishes a
GitHub release with the binaries and checksums
([0104](docs/adrs/0104-release-versions-from-commits.md)). Or:

    gh workflow run release.yml -f dry_run=true   # only show the version
    gh workflow run release.yml
    gh workflow run release.yml -f bump=minor     # or patch, or major

- A `feat:` or a breaking change (`!` or `BREAKING CHANGE:`) raises the minor
  version, and anything else the patch version. From 1.0, a breaking change
  raises the major version. Only `bump=major` makes 1.0.0.
- For a prerelease, push a tag with a `-`, such as `v0.2.0-rc.1`. Only tags
  shaped `vX.Y.Z` or `vX.Y.Z-suffix` are released; any other `v*` tag fails the
  run.
- If a run fails, use **Re-run failed jobs**, not **Re-run all jobs**, which
  works out the version again and, after the tag was made, finds nothing new.
- One exception: if the tag push is refused for lack of `workflows` permission,
  start a new run. Others report this when `main`'s workflows change during a
  run (not confirmed here). No tag was made, so it releases `main`'s new head.
- To finish or repair a tag's release, run the workflow with that tag as the
  ref: `gh workflow run release.yml --ref v0.12.0`. This only works for tags
  that contain this workflow, so not for v0.11.0 or earlier.
- A release of a tag below the newest doesn't become "latest".
- Woodpecker builds the Workspace Online image from the tag. Check that
  `ci/woodpecker/tag/manifest` passed on the released commit.

The workflow must be allowed to create tags: the "Version" tag ruleset must not
have **Restrict creations** on. It should keep restricting updates, deletions
and force pushes.

```
cmd/ws/                       # main: streams, signals, exit code
internal/
  cli/                        # cobra commands and the output contract (0005, 0016)
  config/                     # CONFIG_DIR and config.toml (0011)
  git/                        # the only place git is executed (0003)
  gh/                         # the only place gh runs (0039)
  claude/                     # the only place claude is executed, and its transcripts read (0015, 0018, 0024, 0047)
  repo/                       # repo@ref specs, canonical ids, upstream URLs (0007, 0019, 0020)
  cache/                      # bare clones, locking, spec and ref resolution (0007, 0008)
  workspace/                  # creating, finding, and removing workspaces (0009, 0012, 0017)
  lifetime/                   # removing workspaces whose session is gone; ws list, ws rm, ws restore, ws continue (0015, 0025, 0027, 0047)
  machine/                    # ws machine: children, results, roles, and progress (0046, 0050, 0077)
  review/                     # the review engine: documents, checks, store, start (0037-0045)
  loop/                       # agent loops: records, schedule, store (0048)
  gate/                       # runs a loop's gate script (0049)
  proc/                       # when processes started, from the operating system (0018, 0026)
  power/                      # whether the Mac is fully awake, not in a dark wake; the only place ioreg runs (0047)
  shell/                      # ws shell's interactive shell: lock, signals, exit status (0015, 0023)
  lockfile/                   # flock locks, exclusive and shared (0008)
  writeonce/                  # files written once, never overwritten: config.toml, workspaces/CLAUDE.md
  backup/                     # Time Machine exclusion (0011)
  gittest/                    # local upstreams for tests, via insteadOf (0020)
  exectest/                   # fake executables for tests
desktop/                      # Tauri desktop app: Rust backend in src-tauri/, React frontend in src/ (0029)
docs/
  adrs/                       # architecture decision records
  tools/                      # command reference
```

## Contributing

Significant design decisions are recorded as ADRs. Read the
[ADR process](docs/adrs/README.md) before proposing a change to behavior
described in an accepted ADR.
