# progress-bar-rollup: environment constraints

Every task in [tasks.md](tasks.md) links here. The design is
[ADR 0092](../../adrs/0092-progress-bar-primitive-and-retained-rollups.md).
Everything below was run by the designer on 2026-12-06 in the ws-online pod,
on `main` at `0488f50b`, unless a line says "not run".

## The pod

| Fact | Value |
| --- | --- |
| OS / arch | Linux 6.18 (Talos), `x86_64` |
| CPUs / memory | 48 / 128 GB, no swap; load average 10 to 18 while measuring |
| Go | `go1.27.3 linux/amd64` |
| Node / npm | **v20.19.2 / 9.2.0** (CI uses Node 22: `.github/workflows/ci.yml`) |
| Rust | `cargo 1.99.1`, `rustc 1.99.1` |
| Browser | none installed; Playwright and `chrome-headless-shell` are downloaded per run (see Screenshots) |
| Docker | client only, remote daemon: no bind mounts, no published ports. Nothing in this feature needs Docker |

## Commands that work here (proven)

Run them from the repository root unless a `cd` is shown. Heavy suites one at a time.

| What | Command | Result here |
| --- | --- | --- |
| Build everything | `go build ./...` | ok, 2 s (warm cache) |
| Machine and scope packages | `go test -p 4 -count=1 ./internal/machine ./internal/envscope` | ok, under 1 s |
| CLI progress, rollup, guide and error tests | `go test -count=1 -run 'Progress\|LLM\|Guide\|Rollup\|ErrorCodes\|Errors' ./internal/cli` | ok, 3 s |
| Lint (golangci-lint, the grep rules, the no-blank-lines rule) | `make lint` | `0 issues.`, 5 s warm |
| Desktop install | `cd desktop && npm ci --no-audit --no-fund` | ok, 5 s; prints `EBADENGINE` warnings (vitest 5.1 wants `^22.12.0`, a dependency wants `>=22`). **Ignore them: everything below still runs on Node 20.19.2** |
| Desktop typecheck | `cd desktop && npm run typecheck` | ok, 11 s |
| Desktop tests for this feature | `cd desktop && npx vitest run src/features/agents src/ui src/styles` | the first two dirs: 50 files, 980 tests, ok, 34 s |
| Contrast gate (CI `ui-docs` job) | `node docs/ui/contrast.mjs --self-test && node docs/ui/contrast.mjs --check` | ok |
| Mockup consistency (CI `ui-docs` job) | `node docs/ui/mockups/shoot.mjs --check` | ok |
| Tauri Rust, web build | `cd desktop/src-tauri && cargo test --no-default-features --features online -j 8 <filter>` | ok, 46 s cold |
| Tauri Rust, desktop build | `cd desktop/src-tauri && cargo test -j 8 <filter>` | ok (default features compile here: the GTK/webkit libraries are in the image) |

`go test` flags: use `-count=1`; under load, add `-p 2`. Vitest under load:
`npx vitest run --maxWorkers=2 --testTimeout=60000 <paths>`.

## Not run here, and why

- `make test` (all of `go test ./...`): not run by the designer (long; slow
  suites such as `internal/shell` time out under load). The verifier runs it.
- `make desktop-test` in full: runs `npm ci`, the whole Vitest suite and both
  cargo feature sets with clippy. Each piece was proven above on a filter; the
  full run belongs to the verifier.
- `npm run tauri build` / `make desktop`: not needed; nothing here changes packaging.
- e2e targets (`make e2e-runner`, `make e2e-wiki`): unrelated to this feature.
- Real remote environments: there is none in the pod. Remote behaviour is
  tested with the existing in-process fakes (`internal/environment/envtest`,
  the scope tests in `internal/environment/scope_test.go`, and the CLI's
  remote-children tests in `internal/cli/machine_remote_test.go`).

## Repo rules that bite

- **No `Co-Authored-By` trailer** in commits (workspaces rule; it overrides the implementer role's own instruction).
- **No blank lines inside Go function bodies** (`internal/blanklines`, run by `make lint`).
- **Go errors**: wrap with `%w`; new error text is lower-case, no trailing period.
- **Every visible `ws` command needs a guide** in `internal/cli/guides/<topic>.md` and an entry in the topic list in `internal/cli/llm.go` (`TestGuideTopics`): the guide must have the heading, the synopsis, a `## JSON output` section with a JSON block, `## Exit codes` naming only real codes, `## Examples`, and must mention every flag by name. Hidden commands (`Hidden: true`, like `ws wiki`) are exempt.
- **The overview `internal/cli/guides/ws.md` lists every error code under its exit code** (`TestGuideTopics/"the overview lists every error code under its exit code"`). This feature adds **no** error code.
- **Desktop CSS**: no hex, rgb, hsl, `NNms` or z-index numbers in `*.module.css` (`desktop/src/styles/noLiterals.test.ts`), tokens only; tap targets use `--hit-target-min` (24px, 44px on coarse pointers and phones; `desktop/src/styles/layoutRules.test.ts` checks named rules).
- **Contrast**: a new colour pair is added to `docs/ui/contrast.mjs`, and `docs/ui/contrast.md`'s table is regenerated with `node docs/ui/contrast.mjs --markdown` (else `--check` fails in CI).
- **Mockups are living docs** (ADR 0089): a UI change updates the matching mockup in `docs/ui/mockups/`. `shoot.mjs --check` must stay green.

## Pinned values and tests that a task must update

| Pinned | Where | Touched by |
| --- | --- | --- |
| `FormatVersion = 1` for every machine record | `internal/machine/result.go` | **must not change** (an older `ws` refuses `version > 1`) |
| `ledgerVersion = 1`, strict decode of `scopes.json` | `internal/envscope/ledger.go`, `file.go` | **must not change**; T3 adds a separate `retained.json` |
| Guide topics list (`"machine progress set"`, …) | `internal/cli/llm.go` lines 127-130 | T2 adds `"machine progress reset"` |
| Guide assertions for `machine progress` | `internal/cli/llm_test.go` lines 205-209 | T2 adds one (`"removed"`) |
| `rollup` JSON `{"total","done","fraction"}` | `internal/cli/machine_progress.go` `rollupJSON`; `docs/tools/ws-machine.md` section `## ws machine progress` (lines ~480-520) and `docs/tools/ws-list.md` line 184 | T2 adds `"retained"` |
| `WsRollup { total, done, fraction }` | `desktop/src-tauri/src/model.rs` line 107 | T6 adds `retained` with `#[serde(default)]` |
| `EntryRollup` | `desktop/src/api.ts` line 107 | T6 adds `retained: number` |
| Test fixtures with `rollup` objects | `desktop/test/tauri-mock.js` (lines ~55, 723-930), `desktop/src/test/fixtures.ts` line 64 (`rollup: null`) | T6 (mock), T5 only if a test needs it |
| Tests asserting MUI classes on progress bars | `ChildrenCard.test.tsx:84-85`, `EntryRow.test.tsx:84`, `RootProgress.test.tsx:39`, `StepProgress.test.tsx` | T5 rewrites them for `ProgressBar` (`data-tone="danger"`) and deletes `StepProgress.test.tsx` |
| Online dispatch command list | `desktop/src-tauri/src/online/dispatch.rs` (the `&[...]` list near line 99 and the `match` near line 244) | T6 adds `reset_progress` |
| Tauri handler list | `desktop/src-tauri/src/lib.rs` `generate_handler![...]` near line 115 | T6 adds `commands::reset_progress` |

## Limits a task must enforce (hostile or broken input)

Removed-workspace records and `retained.json` are local files, but they can be
hand-edited or half-written:

- At most **4096** removed workspaces read per root, in name order; more is a warning, not an error.
- `ancestors` cut at **64** entries; each id is a single path element (`checkComponent` in `internal/machine/store.go`).
- A removed workspace whose `progress.toml`, `result.toml` or `forgotten.toml` doesn't parse, or whose `progress.toml` fails `Progress.Check`, is **skipped with a warning**; it never fails the tree (a live workspace's bad record keeps today's behaviour).
- `retained.json`: at most 1 MiB, at most 4096 entries in each of `seen` and `retained`, `0 <= done <= 1_000_000_000` (`envscope.MaxRollupSteps`), valid environment ids (`envproto.ValidID`) and workspace ids (as `validWorkspaceID` in `internal/envscope/rollup.go`); strict decode; a file with a `version` other than 1 is ignored with a warning (never an error, never rewritten).
- Sums saturate at `envscope.MaxRollupSteps` like today's `Steps.Add`, and keep `0 <= retained <= done <= total`.

## Screenshots (for the screenshot child, not a task)

Method: [Project: workspaces screenshots of the desktop app](https://docs.bobcob7.com/doc/reference-screenshots-of-a-tauri-app-UkMTbJVVvq).
The Tauri mock is **already committed** at `desktop/test/tauri-mock.js` (with
`desktop/test/web-mock.js`); T6 extends it with `reset_progress` and with
`retained` in one root's rollup, so no task needs to create a mock.

- `cd desktop && npx vite --port 1420` in the background; Playwright installed outside the repo in `$CLAUDE_JOB_DIR/tmp/pw`, then `npx playwright install chromium-headless-shell`.
- `page.addInitScript({ path: "desktop/test/tauri-mock.js" })`.
- Shots to take, at 1440 × 900 and 390 × 844, dark and light: the Agents list with a root row and child rows that have progress (bar visible and wider than 40px, caption `N of M steps`, no horizontal scroll); a failed row (danger fill); the detail pane's root progress with the "Includes N steps from removed agents" line and **Forget**; Forget on a phone is at least 44px tall.
- Check `getComputedStyle` of the fill in the browser (width or transform not zero), not class names.
- Delete `.playwright-mcp/` afterwards.
