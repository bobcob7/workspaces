# Constraints for the wiki

What a task in [tasks.md](tasks.md) breaks if it forgets something, what
the build pod can and can't run, and the limits on external data. Measured
2026-11-30 on `main` at `c76b2e1` in the ws-online pod. Every task names
the rows here that it touches (`C1`…`C12`) and updates each pinned value
in the same commit as the code that changes it.

## What the pod can and can't run — C1

Measured in this pod on 2026-11-30 by the designer:

| Check | Result |
| --- | --- |
| `uname -m`, CPUs, memory | `x86_64`, 48 CPUs, 125 GiB (97 GiB available); other agents share it |
| `go version` | `go1.27.3 linux/amd64` (`go.mod`: `go 1.27.0`) |
| `CGO_ENABLED=0 go build ./...` | **passes**, 32 s warm |
| `go test -p 2 -count=1 ./internal/artifact/` | **passes**, 13 s |
| `node --version` | `v20.19.2` on `PATH` |
| Node 24.12.0 from nodejs.org | downloaded to `$CLAUDE_JOB_DIR/tmp`, SHA-256 `bdebee276e58d0ef5448f3d5ac12c67daa963dd5e0a9bb621a53d1cefbc852fd` matches `SHASUMS256.txt` for `node-v24.12.0-linux-x64.tar.xz` |
| `npm ci` in `desktop/` with Node 24.12.0 | **passes** |
| `npm run typecheck` (Node 24.12.0) | **passes**, 9 s |
| `npx vitest run src/features/artifacts/references.test.ts --maxWorkers=2` | **passes** (20 tests, 5 s) with Node 24.12.0, and also with Node 20.19.2 for this one file; `desktop/README.md` says the tests need Node 22.12+, so use Node 24 |
| `cargo 1.99.1`, `rustc 1.99.1`, `clippy 0.1.99` | present |
| `cargo check -j 8 --no-default-features --features online --all-targets` in `desktop/src-tauri` | **passes**, 53 s cold |
| Playwright | not a `desktop/` dependency. `npm i playwright@1.65.1` in `$CLAUDE_JOB_DIR/tmp/pw` and a 390×844 headless screenshot **pass** with the cached `chromium_headless_shell-1255` in `~/.cache/ms-playwright` |
| Docker | only a remote daemon (`DOCKER_HOST=tcp://docker-host…:2375`): no bind mounts, no published ports reachable here |
| A Tauri window | no display: nothing runs the desktop app itself; screenshots use Vite + Playwright + `desktop/test/tauri-mock.js` |
| Windows, macOS | CI legs only (`make test-windows` lists the packages run there; the wiki adds none) |
| Network | loopback works; tests use **no** network beyond `127.0.0.1` (`httptest.NewTLSServer`, `ws wiki serve` on `127.0.0.1:0`) |

How to get Node 24 (every desktop task, and the verifier):

```bash
N=$CLAUDE_JOB_DIR/tmp; cd $N
curl -fsSO https://nodejs.org/dist/v24.12.0/SHASUMS256.txt
curl -fsSO https://nodejs.org/dist/v24.12.0/node-v24.12.0-linux-x64.tar.xz
grep " node-v24.12.0-linux-x64.tar.xz$" SHASUMS256.txt | sha256sum -c -
tar -xJf node-v24.12.0-linux-x64.tar.xz
export PATH=$N/node-v24.12.0-linux-x64/bin:$PATH
```

If that is refused, list the frontend checks under `## Not run here`; the
whole-branch verifier runs them.

**Heavy checks** (one heavy child at a time on an 8 GB pod): `go test` of
`./internal/cli/` (the largest package), `make lint` (whole repo, 2-4
min), `npm test` (vitest, 121 test files today), `cargo test` /
`cargo clippy` in `desktop/src-tauri`, `go test -tags e2e`. Light:
`go test -p 2` of one small `internal/wiki/...` package, `npm run
typecheck`, a single vitest file. Run heavy checks one at a time:
`go test -p 2 ./internal/<pkg>/...`, `npm test -- --maxWorkers=2
--testTimeout=60000`, `cargo test -j 2`.

## Error codes (`internal/cli`) — C2

82 codes today.

| Where | What is pinned | Breaks when |
| --- | --- | --- |
| `internal/cli/errors.go`, the `const` block of `errorCode` | every code, grouped under a comment naming its ADR | a new code isn't declared; add `// ADR 0088: the wiki.` before the wiki codes |
| `errors.go`, `errorCode.exitCode()` | a `switch` listing every code under its exit (`exhaustive` linter; `TestErrorCode_known` parses the file) | a new code isn't in its `case` |
| `errors.go`, `errorCode.known()` | a second `switch` of every code | a new code is missing: `TestErrorCode_known` fails |
| `internal/cli/errors_test.go`, `TestErrorCode_exitCode` | sample codes per exit (lines ~50, ~60) | add each new code to its exit's list |
| `internal/cli/llm_test.go` "the overview lists every error code under its exit code" | every declared code appears in the row `\| <exit> ` of the table under `## Output and exit codes` in `internal/cli/guides/ws.md` (lines 192-195 of `ws llm`) | a new code isn't in that row |
| `llm_test.go` "exit code sections name only real error codes" | every `` `snake_code` `` in a guide's `## Exit codes` is declared | a guide names a code before its constant exists |
| `unused` linter | a declared code must be used | declare each code in the task that first returns it |
| `docs/adrs/0016-output-contract.md` `Status:` line | lists each ADR that added codes | append ``; `wiki_invalid`, `wiki_unknown`, `wiki_forbidden`, `wiki_unreachable`, `wiki_exists`, `wiki_conflict` and `wiki_full` added by [0088](0088-wiki.md)`` (T10 writes it once all seven exist) |

Which task declares which: **T9** `wiki_invalid` (2), `wiki_unknown` (3),
`wiki_forbidden` (4), `wiki_unreachable` (1). **T10** `wiki_exists` (4),
`wiki_conflict` (4), `wiki_full` (4). 82 → 86 → 89.

## Command tree and `ws llm` guides (`internal/cli`) — C3

| Where | What is pinned | Breaks when |
| --- | --- | --- |
| `internal/cli/app.go` `newRootCmd`, the people slice | ends `a.newArtifactCmd(),` | `a.newWikiCmd()` isn't appended after it (T9) |
| `internal/cli/app_test.go:348` "has every command" | `ElementsMatch` over exactly `claude, shell, attach, restore, restart, continue, loop, list, rm, stop, rename, hide, unhide, cache, config, daemon, env, artifact, review, llm, machine, runner` | `"wiki"` isn't added (T9); also add a subtest "keeps wiki hidden from help" copying the artifact one |
| `internal/cli/machine.go` `newMachineCmd` `cmd.AddCommand(…)` | ends with `a.newMachineArtifactCmd()` | `a.newMachineWikiCmd()` isn't appended (T9) |
| `internal/cli/llm.go` `guideTopicsFromReview()` | ordered topics ending `"machine artifact comment resolve", "llm"` | T9 inserts before `"llm"`: `"machine wiki"`, `"machine wiki get"`, `"machine wiki search"`, `"machine wiki list"`, `"machine wiki scopes"`, `"machine wiki project"`; T10 inserts after `"machine wiki project"`: `"machine wiki create"`, `"machine wiki update"`, `"machine wiki mv"`, `"machine wiki rm"`, `"machine wiki links"`, `"machine wiki graph"`, `"machine wiki check"`; T22 adds `"machine wiki import-outline"` last before `"llm"` |
| `llm_test.go` `TestGuideTopics` | every non-hidden command has `guides/ws-<path with ->.md` (e.g. `ws-machine-wiki-get.md`); every local flag appears in its guide; each guide starts `# ws <path>\n`, has the synopsis line, non-empty `## Exit codes` and `## Examples`, and `## JSON output` with a ```` ```json ```` block when it prints JSON; `guides/ws.md` names `` `ws llm <path>` `` for every topic | any is missing |
| `internal/cli/guides/*.md` | 105 files today, embedded with `//go:embed` | a guide with no topic. T9 adds 6, T10 7, T22 1 (105 → 111 → 118 → 119) |
| `internal/cli/guides/ws.md` | the topic list (line ~239 ends with `ws llm machine artifact comment resolve`) and `## Rules for agents` | T9/T10/T22 add their topics' lines after the artifact ones; T12 adds the `@wiki:` rule bullet after the `@artifact:` one |
| `internal/cli/guides/ws-machine.md` | synopsis block and "When to use it" | T9 adds `ws machine wiki [get \| search \| list \| scopes \| project \| create \| update \| mv \| rm \| links \| graph \| check] …` and a bullet "`ws machine wiki` to read, search and write durable documentation (the wiki)…" |
| `internal/cli/guides/ws-claude.md` | every local flag of `ws claude` must appear (`TestGuideTopics`) | T11 adds `--project <name>` |

`ws wiki` (people) is **hidden** (`Hidden: true`), so it needs no guides
and isn't a topic; its subcommands are hidden by inheritance.

## Config (`internal/config`) — C4

| Where | What is pinned | Breaks when |
| --- | --- | --- |
| `internal/config/paths.go` `Paths`, `NewPaths` | one field per location, `Artifacts` last | add `Wiki string` (doc "Wiki holds the wiki's local and project pages, caches and conversation records (ADR 0088).") = `filepath.Join(root, "wiki")` after `Artifacts` (T5) |
| `paths_test.go` `TestNewPaths` | `assert.Equal` on the whole struct | add `Wiki: "/cfg/wiki"` (T5) |
| `config.go` `Config`, `coreFile`, `parseCore` | the tables decoded strictly (unknown keys error for every command) | add `Wiki Wiki \`toml:"wiki"\`` to both structs and copy it in `parseCore`; **don't** call `Wiki.Global.Check` in `normalize` (wiki commands check it lazily) (T14) |
| `edit.go` key rules | `environmentRules()`; `edit_test.go:546` `require.Len(t, settings, 12)` for the environments case; `runner_test.go:511` `keys[len(keys)-9]` | add `wikiRules()` (`wiki.global.url`, `ca_file`, `cert_file`, `key_file`, `timeout`, `cache`) listed **only when config.toml has a `[wiki]` table**, like `claudeRules()`, so both pins are unchanged; add the value checks to the two `switch`es (~580 and ~713) (T14) |
| `docs/config.md` | `### Layout` block, schema sections, `## Errors` | add `wiki/` to the layout after `artifacts/` (T15), a `### [wiki.global]` section after `### [environments]` (T14) |
| `secrets.env` | `config.ReadSecrets(configDir)` | the token name is `WIKI_GLOBAL_TOKEN`; the environment variable wins over the file |

## Runner guard (`internal/agent`) — C5

| Where | What is pinned | Breaks when |
| --- | --- | --- |
| `internal/agent/tools/guard.go` `isAllowedWS` (line ~108) and the refusal message (line ~100) | allows `machine result`, `machine progress set\|step\|show`, `machine artifact …` | add `ws machine wiki <get\|search\|list\|scopes\|project\|create\|update\|mv\|rm\|links\|graph\|check\|import-outline>` (an `isAllowedWiki` like `isAllowedArtifact`); bare `ws machine wiki` refused; message names `"ws machine wiki"` (T10) |
| `guard_test.go` table | allow/refuse cases | add "allows ws machine wiki get", "allows ws machine wiki create", "refuses bare ws machine wiki", "refuses ws machine wiki serve" (T10) |
| `internal/agent/preamble.md:9` | "Do not run ws (except `ws machine result`, `ws machine progress` and `ws machine artifact`)" | becomes "…, `ws machine artifact` and `ws machine wiki`)"; first `grep -rn 'and \`ws machine artifact\`' internal/` for a golden copy and update it too (T10) |
| `docs/adrs/0066-runner-security-boundaries.md` | allowed `ws` commands | add a line "`ws machine wiki` allowed by [0088](0088-wiki.md)" (T10) |

## Lint and code rules — C6

| Rule | Effect |
| --- | --- |
| **No blank lines inside function bodies** (`internal/blanklines`, `make lint`'s last step: `go test -count=1 -run '^TestRepository$' ./internal/blanklines/`) | write each body as one block; split functions instead |
| Makefile greps: `exec.Command…"git"` only in `internal/git/`, `"claude"` only in `internal/claude/`, `"gh"` only in `internal/gh/`, `/bin/sh` only in `internal/gate/` | `internal/wiki/...` runs **no programs**; the repo scope reads files, never git |
| `depguard`: cobra only in `internal/cli`, `cmd/ws`; the OpenTelemetry SDK only in `internal/telemetry` | `internal/wiki/...` imports neither |
| `forbidigo`: `fmt.Print*`, `print`, `log.*`, `os.Stdout/Stderr/Stdin`, `os.Exit` | output through `a.stdout`, input through `a.stdin`; `ws wiki serve` logs through `*slog.Logger` |
| `gochecknoglobals`, `gochecknoinits` | only `err*` sentinels and `regexp.MustCompile` patterns at package level |
| `funlen` 60 lines / 40 statements, `cyclop` 15, `gocognit` 20, `nestif` 4 | the query parser, link extractor and ranking split into small functions |
| `errname` | sentinels `ErrX`/`errX`, types `XError` |
| `godot`, `revive exported` | comments end with a period; every exported name has a doc comment |
| `tagliatelle` | JSON tags `snake_case` |
| `gosec` | `CONFIG_DIR` files 0600, dirs 0700; repo pages 0644/0755 need `//nolint:gosec // G306: repo pages are the repo's files, committed by the user.`; `G304` reads go through `os.Root` (no nolint needed) |
| `testifylint`, `thelper`, `usetesting` | `require` for preconditions, `assert` for checks, `t.Context()`, `t.TempDir()` |
| `exhaustive` | a `switch` on `ScopeKind`, link kind or status lists every value or has `default` |
| JSON | `encoding/json/v2` in new `internal/wiki/...` packages (as `internal/artifact`); the existing `encoding/json` in `internal/cli` |
| Owner rules (not linted) | interfaces at the consumer, all of a package's in its one `interfaces.go` with a `//go:generate go tool moq` line; mocks only from moq; unexported by default; `*slog.Logger` passed in; `t.Parallel()` only on tests that touch the filesystem, network or processes |
| Handbook Go testing | tests for `x.go` in `x_test.go`; `Test<Receiver>_<Method>` with `t.Run` per behaviour; tables only for 3+ simple cases |

## Docs with lists — C7

| File | What to add (T15 unless named) |
| --- | --- |
| `docs/tools/README.md` command table | a row ``[`ws wiki`](ws-wiki.md)`` after `ws artifact`: "The wiki for people and the desktop app; hidden from `ws --help`" |
| `docs/tools/ws-wiki.md` | new: the people commands, JSON, errors, the reference server |
| `docs/tools/ws-machine.md` | `## ws machine wiki` section before `## Errors`, the synopsis lines, the codes in `## Errors` |
| `docs/tools/ws-claude.md` | `--project <name>` (T11 adds the flag; T15 the doc) |
| `docs/state.md` `## Layout` | the rows in design.md › State layout; the "Workspace contents" bullet gains `.ws-wiki/` |
| `docs/config.md` | see C4 |
| `README.md` `## Commands` and `## Roadmap` | one line each for the wiki |
| `docs/adrs/0016-output-contract.md` | see C2 (T10) |
| `docs/adrs/README.md` | row 0088 already added by the design; don't add again |

## Desktop command lists (`desktop/src-tauri`) — C8

| Where | What is pinned | Breaks when |
| --- | --- | --- |
| `src/lib.rs` `tauri::generate_handler![…]` (from line 108) | **96** commands ending `artifacts::artifact_cite` | the 15 `wiki::…` commands aren't appended after it in design.md's table order (→ 111) |
| `src/online/dispatch.rs` `COMMANDS` (line 89) | the same 96 names, same order; `commands_match_generate_handler` (line ~959) parses `lib.rs` and compares | the names aren't appended in the same order |
| `dispatch.rs` `every_command_is_handled` (line ~973) | no name may answer `UnknownCommand` for `Value::Null` | a name has no `match` arm |
| `dispatch.rs` tests with `assert_eq!(calls.len(), 10)` (line ~1516) and `8` (line ~1406) | count the `ws` calls of the artifact tests | unchanged; add a new test `wiki_commands_reach_ws_with_their_camel_case_args` instead of editing them |
| `lib.rs` module list (lines 9-30), `dispatch.rs` `use crate::{…}` | modules | add `wiki` (and `wiki_citations` in `lib.rs`, desktop feature only) |
| `lib.rs` line ~85, desktop setup | spawns `citations::sweep_forever(runner, jobs_dir)` | spawn `wiki_citations::sweep_forever` beside it, desktop feature only |
| `src/citations.rs` | private transcript helpers | make only what `wiki_citations.rs` needs `pub(crate)`; no behaviour change; its tests unchanged |
| `capabilities/default.json`, CSP in `tauri.conf.json` and `online/server.rs` | `img-src 'self' data:` | nothing to change; Mermaid renders as a data-URI `<img>`; **don't** widen the CSP |
| `Cargo.toml` features | `default = ["desktop"]`; `online` | no new crate; no regex crate (hand-written validators) |

## Frontend sections (`desktop/src`) — C9

| Where | What is pinned | Breaks when |
| --- | --- | --- |
| `features/ui/uiSlice.ts:20` `Section` | `"agents" \| "repos" \| "reviews" \| "loops" \| "artifacts" \| "stats" \| "settings"` | add `"wiki"` after `"artifacts"` |
| `uiSlice.ts` `pickedTypes` (lines 7-12), `linkTypes` (line 14) and its matcher (139-145) | artifact actions | add `"wiki/pageSelected"` and `"wiki/wikiLinkOpened"`; the matcher sets `section = "wiki"` for it |
| `features/rail/Rail.tsx:88,91` `railOrder`, `shownSections`; icons (~55) and labels (~82) | 7 sections | insert `"wiki"` after `"artifacts"` in both; add a book icon and the label "Wiki" |
| `features/rail/Rail.test.tsx:24` | `["Agents","Repos","Reviews","Loops","Artifacts","Stats","Settings"]` | add `"Wiki"` after `"Artifacts"`; the shortcut tests at lines 68-79 move: **Wiki ⌘6, Stats ⌘7, Settings ⌘8** (rename "chooses Stats on ⌘6" → ⌘7, Settings → ⌘8, add "chooses Wiki on ⌘6") |
| `App.tsx:125-130` `sectionViews`; `Warnings`' exhaustive `switch` (~146) | one view per section | add `wiki: { actions: WikiActions, list: WikiList, pane: WikiPane }` and `case "wiki":` |
| `store.ts:27-31` | reducers | add `wiki: wikiReducer` |
| `api.ts` (wrappers from line ~1607, `call()` at 1473) | one wrapper per command | add 15 `wiki*` wrappers and the types (T16) |
| `test/tauri-mock.js` (1965 lines; artifact handlers 1472-1552; logs unhandled commands at 1957) | answers every command the app calls | add the 15 `wiki_*` handlers and `window.__wikiMock` (T17) |
| `test/web-mock.js` | forwards every command to the Tauri mock | nothing |
| `features/conversation/ConversationView.tsx:225` | renders `ConversationArtifacts` | render `ConversationWiki` after it (T20) |
| `features/terminals/ReplyBox.tsx` | calls `artifact_cite` after a send with refs | also `wiki_cite` for `@wiki:` refs (T20) |
| `package.json` | no `mermaid` | T17 adds `"mermaid": "11.4.1"` (exact) with `npm install --save-exact mermaid@11.4.1`; commit `package-lock.json`. If that version is missing from the registry, use the newest 11.x published before 2026-11-15 and record it |
| Breakpoints | `@media (max-width: 720px)` and `useMediaQuery("(max-width:720px)")` | use the same; tap targets `min-height: 40px` inside it |

## Pinned values elsewhere — C10

| Where | What | Task |
| --- | --- | --- |
| `internal/workspace/record.go` | `workspace.toml` versions 1-4; `record_test.go` "a newer version" uses 5 | **untouched**: the project tag is a separate file (W10) |
| `internal/cli/claude.go` `artifactHints` (line ~151) | appends the artifact hint | T12 adds `wikiHints` after it, never changing the artifact line |
| `internal/cli/machine.go` `runMachineSpawn` (line ~241), `runMachineSpawnRunner` (~323), `recordRole`/`opts.started` | the post-create hook | T11 chains the project inheritance into `opts.started` (claude runner) and after `startRunner` (ws runner) |
| `Makefile` `.PHONY`, `e2e-runner` | targets | T21 adds `e2e-wiki: build` → `go test -tags e2e -p 1 -timeout 10m ./e2e/wiki/`; `lint` already lints `./e2e/...` with `--build-tags e2e` |
| `Makefile` `WINDOWS_TESTS` | packages run on windows-latest | unchanged (the wiki adds none; `os.Root` works there, untested) |

## Limits on external data (E11) — C11

Every limit is a named constant in the package that enforces it, tested at
the limit and one past it. Reviewers check each row.

| Input | Limit | Over the limit |
| --- | --- | --- |
| A page file (front matter + body) | 1 MiB (`wiki.MaxPageBytes`) | `wiki_invalid` on write; skipped with a warning on scan |
| Front matter | 8 KiB, ≤ 32 extra keys, string ≤ 1024 B, list ≤ 64 items, YAML mapping, no anchors/aliases/tags | `wiki_invalid` / warning on scan |
| Title, description | 200 runes | `wiki_invalid` |
| Tags, aliases | ≤ 32 each | `wiki_invalid` (aliases: oldest dropped on move) |
| Page path | ≤ 8 segments, ≤ 64 B a segment, ≤ 200 B total, `[a-z0-9._-]`, no `.`/`..` | `wiki_invalid` |
| Scan depth under a page directory | 8 directories | deeper files ignored, warning |
| Pages per scope | 10 000 (`wiki.MaxPages`) | `wiki_full` on create; scan stops at 10 000 files with a warning |
| Links per page | 2000 extracted (`links.MaxLinksPerPage`) | rest ignored, warning |
| Link text | 300 B stored (cut with `…`); wikilink target 256 B; markdown dest 1024 B | not matched (regex bounds) |
| Search query | 1024 B, 64 atoms, nesting 16 | `wiki_invalid` with column |
| Search limit | 1-200 (default 20); prefix expansion 50 terms | `usage` |
| Graph | 2000 nodes, 5000 edges; depth 1-3 | `truncated: true`; `usage` for depth |
| List | 1-1000 a call | `usage` |
| `put -` stdin | 1 MiB + 64 KiB | `usage` |
| Global client: JSON answer | 8 MiB (`envproto.MaxAPIJSONBytes`); a page answer 2 MiB | `wiki_unreachable` reason `protocol` |
| Global client: request | dial 10 s, TLS 10 s, header 15 s, whole request `timeout` (default 15 s, 1 s-2 min) | `wiki_unreachable` reason `timeout` |
| Global cache | 20 000 pages, 256 MiB | least recently read dropped |
| Reference server: request body | 2 MiB | 413 `wiki_full` |
| Reference server: request deadline | 30 s | 503 |
| `wiki/links/<id>.json` | 500 entries; lock wait 2 s | oldest dropped; warning |
| `ws wiki scan record -` | 1 MiB stdin, 1000 citations, key 1-128 B, 4096 seen pairs | `usage` / oldest seen dropped |
| `ws wiki cite` | 100 refs | `usage` |
| Conversations per workspace | 200 pages; 20 000 link files read | truncated, warning |
| Mermaid source rendered | 50 000 characters | shown as code |
| Outline import archive | 512 MiB file; ≤ 20 000 entries; entry ≤ 1 MiB uncompressed (bigger skipped); total uncompressed ≤ 1 GiB (stop, warning); directory depth 8 (deeper flattened with `-`) | `wiki_invalid` for the archive limits; per-entry skips reported |
| Outline `--map` JSON | 16 MiB, 100 000 entries | `usage` |

**Hostile input checks** (tests required for each):

- **Path traversal in repo scope and every file-backed scope**: page paths
  are validated before use; all I/O goes through `os.Root` opened on the
  page directory; a symlink inside `docs/wiki/` (to a file or a directory,
  inside or outside the root) is skipped on scan and refused on write; a
  page path like `../x`, `a/../../x`, `/etc/passwd`, `a\b`, `C:x`,
  `a/./b`, or with `%2e%2e` after decoding is `wiki_invalid`.
- **Markdown relative links** that climb above the scope root are
  `broken`/`outside_scope`, never resolved to a file.
- **Import (zip-slip)**: an entry name that is absolute, contains `..`, a
  backslash, a drive letter, a NUL, or resolves outside the output after
  `path.Clean` is skipped (reason `unsafe_path`); symlink entries
  (`os.ModeSymlink` in the zip mode) are skipped; zip bombs are bounded by
  `io.LimitReader` on every entry and the totals above; an unpacked
  directory is walked with `os.Root` and symlinks skipped.
- **Front matter**: YAML decoded into `yaml.Node` and walked (no struct
  decoding of unknown shapes), anchors/aliases refused (billion laughs).
- **Global answers** are untrusted: sizes bounded, JSON decoded into fixed
  structs, every page re-validated with the `internal/wiki` rules before
  it is cached; a page from the server whose `path` is invalid is dropped
  with a warning; the cache writes files by page **id** (validated
  `wp-[0-9a-f]{12}`), never by a server-supplied path.
- **Reference server** validates every id, path and body as a write from a
  client; unknown JSON fields → 400; token compared in constant time.
- **Desktop**: Markdown rendered with `skipHtml`, no `rehype-raw`; Mermaid
  `securityLevel: "strict"`, output only as an `<img>` data URI; links to
  `http`, `https`, `mailto` only, through `open_external`; images in pages
  not loaded.

## Mutation check (E4) — C12

Every task's tests must be able to fail. Before recording PASS, the
implementer (and the reviewer again) copies the package to a scratch
directory or uses `git stash`-safe edits, applies each mutation named in
the task (flip a condition, drop a branch, change a constant), runs the
task's test command, confirms at least one test fails, and restores the
code (`git diff --exit-code` on the task's files after restoring). The
report lists each mutation and the test that caught it, and any survivor.

## Not verified by this design

- `make lint` and the full `make test` on `main` (the orchestrator's
  baseline verifier covers them).
- `cargo test` with the default `desktop` feature in this pod (only
  `cargo check --features online` was run; the artifacts run passed
  `cargo check --all-targets` with the default feature on 2026-11-23).
- That `mermaid@11.4.1` renders in jsdom (it doesn't need to: component
  tests mock the dynamic import; the screenshot child sees real diagrams).
- Index decode time above 5000 pages; Outline exports larger than the
  fixtures the import task writes.
