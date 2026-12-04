# Bulk agent actions: environment constraints

Facts every task needs, each proven in the designer's pod on 2026-12-03
(x86_64, 48 cores, 128 GB, at commit `10b3060`). Read this before running
anything. Paths are from the repo root.

## Node 22 (required; the pod has Node 20)

CI (`actions/setup-node` 22) and the Dockerfile (`node:22`) use Node 22.
Install it into **your own** job tmp dir; never system-wide; never wait on a
permission prompt:

```bash
N=$CLAUDE_JOB_DIR/tmp/node22; mkdir -p $N && cd $N && A=$(uname -m | sed 's/x86_64/x64/;s/aarch64/arm64/') \
 && curl -fsSLO https://nodejs.org/dist/latest-v22.x/SHASUMS256.txt \
 && F=$(grep "linux-$A.tar.xz" SHASUMS256.txt | awk '{print $2}') \
 && curl -fsSLO https://nodejs.org/dist/latest-v22.x/$F \
 && grep " $F\$" SHASUMS256.txt | sha256sum -c - && tar xJf $F \
 && export PATH=$N/${F%.tar.xz}/bin:$PATH && node --version
```

Shell state does not persist between commands, so start **every** command
that needs node, npm or npx with:

```bash
export PATH=$(ls -d $CLAUDE_JOB_DIR/tmp/node22/node-*/bin):$PATH
```

Proven: `node-v22.23.5-linux-x64.tar.xz: OK`, `v22.23.5`, npm `10.9.9`.

## Desktop checks (proven)

| Command (in `desktop/`) | Result here | Time |
|---|---|---|
| `npm ci` | exit 0 (audit warnings only) | ~1 min |
| `npm run typecheck` | exit 0 | 9 s |
| `npx vitest run --maxWorkers=2 --testTimeout=60000 src/features/agents/agentsSlice.test.ts` | 47 passed | 3 s |

Rules for vitest under load (the pod is shared):

- Always `--maxWorkers=2 --testTimeout=60000`.
- Run only the files you touched while working, then the full suite **once**
  at the end: `npx vitest run --maxWorkers=2 --testTimeout=60000`.
- Commit and push before the full suite. If a run is killed, say so; don't
  claim it passed. A timeout in a file you didn't touch: rerun that file
  alone before treating it as real.
- Tests use jsdom, RTL and `user-event`; helpers in `desktop/src/test/`:
  `entry()`, `treeEntries()`, `remoteEnvironment()`, `fakeApi(overrides)`,
  `testStore({ api, state })` (`fixtures.ts`), `renderWithStore(ui, store)`
  (`render.tsx`).

## Rust (only T2 touches it; proven)

`cargo 1.99.1`. Both feature sets build and test in the pod:

```bash
cd desktop/src-tauri
cargo test -j 4 --no-default-features --features online resume   # online feature: ~45 s cold, 6 s warm
cargo test -j 4 resume                                             # default (Tauri) feature: ~65 s cold
cargo clippy -j 4 --all-targets -- -D warnings
cargo clippy -j 4 --no-default-features --features online --all-targets -- -D warnings
cargo fmt --check
```

Proven: `rm_args` tests pass with default features (65 s cold);
`remove_entry` dispatch tests pass with `--features online`;
`cargo clippy --no-default-features --features online --all-targets -- -D warnings`
and `cargo fmt --check` exit 0 (17 s warm). The default-feature clippy was not
run here (same toolchain; expected to work, the verifier runs it). Use `-j 4` and run one cargo command at
a time. If `cargo test` fails with `Text file busy` (ETXTBSY, a known flake
of the fake-`ws` helpers), rerun with `-- --test-threads=1`.

## Mockup tooling (proven)

- `node docs/ui/mockups/shoot.mjs --check` needs **no browser** and no
  Playwright. Today it prints:
  `check ok: 150 screens in 15 pages, all in index.html; 49 icon names used, all in the sprite; 66 committed screenshots present`.
- `node docs/ui/contrast.mjs --check` → `contrast.md matches 564 pairs`
  (only changes if tokens change; this feature changes none).
- Rendering needs Playwright **outside the repo** (never in
  `desktop/package.json`):

```bash
export PATH=$(ls -d $CLAUDE_JOB_DIR/tmp/node22/node-*/bin):$PATH
P=$CLAUDE_JOB_DIR/tmp/pw; mkdir -p $P && cd $P && npm init -y >/dev/null && npm i playwright \
 && npx playwright install chromium-headless-shell
cd <repo> && PW_DIR=$CLAUDE_JOB_DIR/tmp/pw node docs/ui/mockups/shoot.mjs agents.html
```

  Proven: Playwright 1.65.2 uses the cached `chromium_headless_shell-1255`
  in `~/.cache/ms-playwright` (no download needed); `shoot.mjs agents.html`
  wrote 4 PNGs in 1.1 s, byte-identical to the committed ones (git clean).
- `shoot.mjs <page>.html` writes that page's **first** screen in
  dark/light × desktop/phone, plus every `EXTRA` entry of that page. New
  screens that should be committed must be added to `EXTRA` in `shoot.mjs`.
- Never edit `kit.css` or `kit.js` in this feature: a kit change requires
  re-shooting all 66+ committed PNGs. Style new mockup bits with existing
  kit classes, or inline `style="…"` using `var(--…)` tokens only.

## Pinned values tests or checks assert

| What | Where | Today | This feature |
|---|---|---|---|
| Command list == `generate_handler!` order | `desktop/src-tauri/src/online/dispatch.rs` test `commands_match_generate_handler` (line 1092) | `"restore_agents"` follows `"stop_agent"` | T2 adds `"resume_agent"` **directly after** `"restore_agents"` in both `COMMANDS` and `lib.rs` |
| Every command handled | same file, `every_command_is_handled` | — | T2 adds the match arm |
| `fakeApi` implements every `Api` method | `desktop/src/test/fixtures.ts` (typed `Api`) | — | T2 adds `resumeAgent` (typecheck fails otherwise) |
| Every `UndoKind` has a handler | `desktop/src/features/undoHandlers.ts` (a `Record`) and `undoHandlers.test.ts` `allKinds` | 11 kinds | T5 adds `retryBulk` to `notice.ts`, the Record and the test list |
| Shortcut table rows | `desktop/src/ui/shortcuts.ts` `shortcutTable`, `ShortcutsPanel` test "lists every row" | 15 rows | unchanged (no new shortcut) |
| Mockup screen ids | `shoot.mjs --check`: every `<section class="screen" id>` in `index.html`, no duplicates | 150 screens, 15 pages | 155 screens, 15 pages (T4 adds 5) |
| Committed mockup PNGs | `shoot.mjs --check`: first screen × 4, `EXTRA`, 4 scheme shots | 66 | 70 (T4 adds 4 `EXTRA`) |
| Prose counts | `docs/ui/mockups/README.md` lines 3 and 52 | "150 screens in 15 pages", "66 PNGs" | T4: "155 screens in 15 pages", "70 PNGs" |

## Tests and snapshots that will need updating

- No snapshot tests exist for these files.
- `desktop/src/ui/Tree.test.tsx`: existing cases must pass unchanged (the
  new props are optional).
- `desktop/src/features/agents/Sidebar.test.tsx`: existing cases must pass
  unchanged with the mode off; Needs input is hidden only in the mode.
- `desktop/src/features/agents/EntryRow.test.tsx`: unchanged without
  `bulkStatus`.
- `desktop/src/features/undoHandlers.test.ts`: add `"retryBulk"` (T5).
- `desktop/src/api.test.ts`: add a `resumeAgent` case (T2).

## What cannot run in the pod

- The Tauri app window (no display). UI is checked with vitest and, for
  screenshots, Playwright against Vite with `desktop/test/tauri-mock.js`
  (`docs/ui/screenshots/shoot-app.mjs`, not run in CI).
- Real `ws`/`claude` agents: never run `ws rm`, `ws restore` or other
  non-`ws machine` commands. Rust tests use fake `ws` scripts
  (`fake_programs`, `ctx_with`).
- The Docker image build and Compose (no local daemon). Not needed here.
- e2e: the repo has no Playwright e2e for the desktop UI in CI (`e2e/` is
  Go: runner and wiki). Don't add Playwright to `desktop/package.json`.
