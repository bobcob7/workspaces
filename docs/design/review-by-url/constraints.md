# Review by pull request URL: environment and constraints

Checked on 2026-12-23 in the agent pod (Linux x86_64, 48 cores) at `0db5ab5e`,
before any change. Every command under "Proven" passed.

| Tool | Version |
| --- | --- |
| Go | 1.27.3 |
| cargo, rustc | 1.99.1 |
| Node on `PATH` | 20.19.2, **too old** for `desktop/` |
| Node used | 24.12.0, from nodejs.org |
| Claude Code | 2.1.354 |

## Node

`desktop/` needs Node 22.12+ or 24.12+. With 20.19.2 npm only warns
(`EBADENGINE`), so nothing stops you from using the wrong one. Install one in a
temporary directory; don't add it to the repo.

```bash
T=$(mktemp -d) && cd "$T"
V=v24.12.0; F=node-$V-linux-x64.tar.xz
curl -fsSLO "https://nodejs.org/dist/$V/$F"
curl -fsSL "https://nodejs.org/dist/$V/SHASUMS256.txt" | grep " $F\$" | sha256sum -c -
tar xf "$F" && export PATH="$T/node-$V-linux-x64/bin:$PATH" && node --version
```

The checksum was
`bdebee276e58d0ef5448f3d5ac12c67daa963dd5e0a9bb621a53d1cefbc852fd`. Each Bash call
is a new shell: set `PATH` again in each one.

## Proven

From the repo root:

| Command | Time | Result |
| --- | --- | --- |
| `make build` | 27 s | ok |
| `make lint` | 4 s | 0 issues |
| `go test -count=1 ./internal/repo ./internal/config ./internal/cli ./internal/gh ./internal/cache` | 102 s | ok |
| `go test ./...` | 117 s | ok, some packages cached |
| `go generate ./internal/cli` | 1 s | no diff |
| `node docs/ui/contrast.mjs --check && node docs/ui/mockups/shoot.mjs --check` | <1 s | 159 screens, 74 screenshots |

From `desktop`, with Node 24:

| Command | Time | Result |
| --- | --- | --- |
| `npm ci` | 5 s | ok, warm npm cache |
| `npm run typecheck` | 9 s | ok |
| `npx vitest run --maxWorkers=4 --testTimeout=60000` | 165 s | 208 files, 3351 tests |
| `npm run build` | 10 s | ok |

From `desktop/src-tauri`:

| Command | Time | Result |
| --- | --- | --- |
| `cargo fmt --check` | <1 s | ok |
| `cargo test --no-default-features --features online` | 45 s | 1157 passed, 4 ignored |
| `cargo clippy --no-default-features --features online --all-targets -- -D warnings` | 17 s | ok |
| `cargo test` | 70 s | 1015 passed, 5 ignored |
| `cargo clippy --all-targets -- -D warnings` | 44 s | ok |

These ran one after another. When other agents share the pod, use
`go test -p 2`, `cargo -j 2` and `--maxWorkers=2`, one heavy check at a time. A
foreground Bash call stops after 2 minutes by default and 10 at most, so run the
full suites in the background or raise the timeout.

## Not run, or can't run here

| What | Why |
| --- | --- |
| `npm run tauri dev`, the native window | No display. Use the web build with `desktop/test/tauri-mock.js`, or `ws-online` |
| `online-image`, `online-smoke` | They need Docker. The pod's daemon is remote: no bind mounts, no published ports |
| `test-windows`, macOS PTY code | Other platforms; CI covers Windows |
| `shellcheck` in `make lint` | Not installed; the target skips it, CI may not |
| `make e2e-*`, `measure-profile`, `test-race` | Not tried for this design |
| Live GitHub and Forgejo calls | Tests must not make them. The `#[ignore]`d `check_live` test does |
| Mockup screenshots | Not tried. Playwright isn't a repo dependency; `chromium_headless_shell-1255` is in `~/.cache/ms-playwright`. The recipe is in [bulk-agent-actions](../bulk-agent-actions/constraints.md) |
| `--setting-sources=user` under `claude --bg` | Needs a sign-in and a daemon. Measured with `claude -p` only (ADR 0098) |

CI doesn't run the Rust half. Whoever changes Rust must run it and say so.

## Makefile targets that need more than their name says

- `desktop-test` runs `npm ci`, the type check, all of vitest, then cargo test and
  clippy twice. It uses the Node on `PATH`, so it picks up 20.19.2 unless you set it.
- `desktop*` and `online` need npm and Rust. A Go task needs only `make build`,
  `make lint` and `go test`.
- `generate` runs `go generate ./...` for every package. For this feature use
  `go generate ./internal/cli`.

## Tests that pin lists, counts or order

| Test | What it wants |
| --- | --- |
| `TestGuideTopics` in `internal/cli/llm_test.go` | A guide file per command, with synopsis, exit codes, examples and JSON sections; every flag mentioned; every error code in the exit table of `guides/ws.md`; every topic listed there; `guideTopics()` in step |
| `exitCode()` and `known()` in `errors.go` | Every error code, once in each. The `exhaustive` linter fails otherwise |
| `internal/blanklines` | No blank line inside any Go function |
| `commands_match_generate_handler` in `online/dispatch.rs` | `COMMANDS` equals `generate_handler!` in `lib.rs`, in order |
| `every_command_is_handled` in the same file | A dispatch arm for each |
| `Api` in `desktop/src/api.ts` | `fakeApi` in `test/fixtures.ts` must have every method, or the type check fails |
| `shoot.mjs --check` | Every mockup screen is in `index.html`, and the curated screenshots exist |
| `review_start_test.go`, `plan.rs`, `groups.test.ts` | Exact arguments of `ws review start`. Reviews not started from a URL must not change |

## Code facts that are easy to get wrong

- `repo.ParseSpec("host.tld:3000/o/r")` is an scp-style URL, not a host with a
  port. Use `https://host.tld:3000/o/r.git` (ADR 0098).
- `Runner::ws_json` puts `--json` after the first word: `ws review --json resolve
  -- <url>`. Fake `ws` scripts must match that.
- `Store::open` falls back to defaults for the whole of `desktop.json` when any
  field fails to parse.
- `check_steps` drops state for repos that aren't watched
  (`s.repos.retain`), and `ReviewsState::prune` drops dismissals of pull requests
  that aren't in a repo's open list.
- `gh` is run only from `internal/gh` in Go, and from `reviews::github::gh` in Rust.
- `review.start` arguments are decoded with unknown fields refused, so a new field
  must be left out when it isn't used.
