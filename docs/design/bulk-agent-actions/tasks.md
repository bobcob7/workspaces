# Bulk agent actions: tasks

Design: [design.md](design.md) (the source of every string and rule below).
Decision: [ADR 0090](../../adrs/0090-bulk-agent-actions.md). Environment:
[constraints.md](constraints.md) — **read it first** (Node 22 recipe, vitest
flags, cargo flags, mockup tooling, pinned counts).

## Order and parallel groups

```
wave 1:  T1 ∥ T2 ∥ T3 ∥ T4        (disjoint files; T4 is docs only)
wave 2:  T5 ∥ T6 ∥ T7             (T5 needs T1+T2; T6 needs T1; T7 needs T1+T3)
wave 3:  T8                        (needs T5, T6, T7)
```

File ownership (no file is in two tasks of the same wave; shared index,
ledger, mock and setup files are listed explicitly):

| File | Owner |
|---|---|
| `desktop/src/features/agents/selection.ts`, `selection.test.ts`, `selectionSlice.ts`, `selectionSlice.test.ts` | T1 |
| `desktop/src/store.ts` | T1 (adds `selection`), then T5 (adds `bulk`) — different waves |
| `desktop/src/api.ts`, `desktop/src/api.test.ts`, `desktop/src/test/fixtures.ts`, `desktop/test/tauri-mock.js`, `desktop/src-tauri/**` | T2 only |
| `desktop/src/ui/Tree.tsx`, `desktop/src/ui/Tree.test.tsx`, `desktop/src/ui/List.module.css` | T3 only |
| `docs/ui/**`, `desktop/README.md`, `docs/online.md` | T4 only |
| `desktop/src/features/agents/bulk.ts`, `bulk.test.ts`, `bulkSlice.ts`, `bulkSlice.test.ts`, `desktop/src/notice.ts`, `desktop/src/features/undoHandlers.ts`, `undoHandlers.test.ts` | T5 only |
| `desktop/src/features/agents/BulkRemoveDialog.tsx`, `.module.css`, `.test.tsx` | T6 only |
| `desktop/src/features/agents/SelectionHeader.tsx`, `.test.tsx`, `Sidebar.module.css` | T7 only |
| `desktop/src/features/agents/Sidebar.tsx`, `Sidebar.test.tsx` | T7, then T8 — different waves |
| `desktop/src/features/agents/BulkBar.tsx`, `.module.css`, `.test.tsx`, `EntryRow.tsx`, `EntryRow.test.tsx`, `EntryRow.module.css` | T8 only |

**Never touch** in any task: `agentsSlice.ts`, `RemoveDialog.tsx`,
`EntryPane.tsx`, `AgentsActions.tsx`, `undo.ts` (root and agents),
`terminalsSlice.ts`, `ui/shortcuts.ts`, `desktop/package.json`,
`desktop/package-lock.json`, `docs/ui/mockups/kit.css`, `kit.js`,
`docs/ui/tokens.css`, `desktop/test/web-mock.js`, any ADR.

## Rules for every task

- Branch `feat/bulk-agent-actions-tN` from `feat/bulk-agent-actions`; commit
  and push after each file and before the full suite. No Claude/Anthropic
  trailer in commit messages (the repo forbids it).
- Node 22 PATH prefix on every node/npm/npx command (constraints.md).
- Heavy checks one at a time; vitest with `--maxWorkers=2 --testTimeout=60000`.
- Never wait on a permission prompt: list refused or unrunnable commands under
  `## Not run here` and record `PASS` if everything that could run passed.
- Never wait with a loop on `pgrep -f`; never `pkill -f`; no background job
  left running before `ws machine result`.
- Before reporting, mutate each new test's target on a scratch copy (each
  task names the guards), check a test fails, restore, and list survivors.
- Strings are exact: copy them from this file. `…` is U+2026, `—` is U+2014,
  `’` is never used (apostrophes are ASCII `'`).
- UI tasks follow `docs/ui/checklist.md`: tokens only in CSS (no hex, px
  font sizes, z-index or ms literals), components from `desktop/src/ui/`,
  tests query by role and name.

Common verify prefix (desktop tasks):

```bash
export PATH=$(ls -d $CLAUDE_JOB_DIR/tmp/node22/node-*/bin):$PATH
cd desktop && npm ci && npm run typecheck
```

---

## T1. Selection model, eligibility and the selection slice

- Depends on: —
- Size: normal
- Parallel with: T2, T3, T4

### Files

Create:
- `desktop/src/features/agents/selection.ts`
- `desktop/src/features/agents/selection.test.ts`
- `desktop/src/features/agents/selectionSlice.ts`
- `desktop/src/features/agents/selectionSlice.test.ts`

Modify:
- `desktop/src/store.ts`: import `selectionReducer` and add
  `selection: selectionReducer,` to `combineReducers` (alphabetical: after
  `reviews`, before `settings`). Nothing else.

Must not touch: everything in the "Never touch" list; `test/fixtures.ts`.

### `selection.ts` (pure, no React, no Redux)

```ts
import type { Entry, RemoteEnvironment } from "../../api";
import { entryActions, type ActionState } from "./remote";
import { descendantsOf, isLive } from "./status";
import { ancestorKeys } from "./tree";

export type BulkAction = "resume" | "remove";

export interface EligibilityContext {
  /** The entry's environment record; undefined for local or an unknown one. */
  readonly environment: RemoteEnvironment | undefined;
  /** Date.now() at render, for offline reasons. */
  readonly now: number;
  /** The key is in agents.busy or in an unfinished bulk run. */
  readonly busy: boolean;
}

export const resumeEligibility: (entry: Entry, ctx: EligibilityContext) => ActionState;
export const removeEligibility: (entry: Entry, ctx: EligibilityContext) => ActionState;
export const eligibility: (action: BulkAction, entry: Entry, ctx: EligibilityContext) => ActionState;

export interface PlannedItem { readonly entry: Entry; readonly included: readonly Entry[] }
export interface SkippedItem { readonly entry: Entry; readonly reason: string }
export interface CoveredItem { readonly entry: Entry; readonly by: Entry }
export interface BulkPlan {
  readonly action: BulkAction;
  readonly items: readonly PlannedItem[];
  readonly skipped: readonly SkippedItem[];
  readonly covered: readonly CoveredItem[];
  /** Unique keys in items and their included descendants. */
  readonly total: number;
}

export const planBulk: (
  action: BulkAction,
  entries: readonly Entry[],
  orderedKeys: readonly string[],
  contextFor: (entry: Entry) => EligibilityContext,
) => BulkPlan;

/** "1 agent", "2 agents"; used by T5, T6 and T8. */
export const plural: (n: number, word: string) => string;
```

`ActionState` is `{ enabled: boolean; reason: string }` from `remote.ts`
(reason `""` when enabled).

Eligibility: exactly the two tables in design.md §2, first match wins, with
these strings:

Resume: `A shell can't be resumed` · `ws is still handing this workspace to its session` ·
`Only agents can be resumed` · `A ws runner can't be resumed` ·
`Not in a workspace; open it and use Resume` · `Has no session to resume` ·
`` `Resuming several agents on ${entry.environment} isn't supported yet; open it and use Resume` `` ·
`Already running` · `Its session is gone, so it can't be resumed` · `Working…`.

Remove: `A shell is closed from its pane, not removed` · `This entry can't be removed here` ·
the `entryActions(entry, ctx.environment, ctx.now).remove.reason` (or `Not available right now` when it is empty) ·
`` `Deleting a bare session on ${entry.environment} isn't supported` `` · `Nothing to remove` · `Working…`.

`planBulk`:
1. Map `orderedKeys` to entries (drop unknown keys and duplicates; keep order).
2. Ineligible → `skipped` with the reason, in order.
3. Remove only: an eligible entry with any ancestor (`ancestorKeys`) whose
   key is selected and eligible is `covered`; `by` is the **top-most** such
   ancestor (the last one in `ancestorKeys` order that qualifies).
4. `items` = eligible, not covered, in order; `included` =
   `descendantsOf(entries, item).map((d) => d.entry)` for remove, `[]` for
   resume.
5. `total` = size of the set of keys of items ∪ every included entry.

### `selectionSlice.ts`

```ts
export interface SelectionState {
  readonly active: boolean;
  readonly keys: readonly string[];
  readonly anchor: string | null;
}
export const selectionReducer: Reducer<SelectionState>;
export const {
  selectionStarted,  // PayloadAction<readonly string[]>: active=true, keys=unique payload, anchor=last of payload ?? null
  selectionEnded,    // back to { active: false, keys: [], anchor: null }
  keyToggled,        // PayloadAction<string>: add or remove the key; anchor=key; active unchanged
  rangeSelected,     // PayloadAction<readonly string[]>: keys = keys ∪ payload (existing first, then new in payload order); anchor unchanged
  allSelected,       // PayloadAction<readonly string[]>: keys = unique payload; anchor unchanged
  selectionCleared,  // keys=[], anchor=null; active unchanged
  selectionPruned,   // PayloadAction<readonly string[]> (keys on screen): keep only those, in order; anchor=null if not kept.
                     // Return the SAME state object (no change) when nothing is dropped and the anchor stays.
} = slice.actions;
```

`extraReducers`: on `fetchEntries.fulfilled` (import from `./agentsSlice`),
drop keys not among `action.payload.entries` keys (same "same object if
nothing changes" rule).

### Tests

`selection.test.ts` (use `entry()` and `treeEntries()` from `../../test/fixtures`):

| Test name | Must fail if… |
|---|---|
| `resume: a stopped local agent is allowed` | row 11 is not reached (any earlier guard misfires) |
| `resume: each guard gives its reason, first match wins` (table-driven, one case per resume row 1–10, plus "shell that is also busy says shell") | any guard is removed, reordered, or its text changes |
| `resume: a remote agent is refused even when online` | row 7 is dropped or checks `environmentOnline` |
| `remove: shell, unknown, bare remote session, nothing to remove and busy give their reasons` | any remove guard is removed or reworded |
| `remove: an offline environment gives entryActions' reason` (use `remoteEnvironment()` offline and `environmentOnline: false`) | row 3 ignores `entryActions` |
| `remove: a hidden agent, a review, a ws runner and a pending workspace are allowed` | an extra guard is added |
| `plan: a selected child of a selected parent is covered, not planned` (`orch` + `t1` from `treeEntries()`) | covering is removed (t1 would be planned twice) |
| `plan: covered by the top-most selected ancestor` (`orch`, `t1`, `t1r` all selected → both covered by `orch`) | `by` is the nearest instead of top-most |
| `plan: an ineligible parent does not cover its child` (parent busy) | covering ignores eligibility |
| `plan: included lists every descendant and total counts each once` | `included` or `total` is wrong |
| `plan: resume never covers or includes children` | resume uses remove's covering |
| `plan: keeps screen order and drops unknown and duplicate keys` | order or dedupe breaks |
| `plural: 1 agent, 2 agents` | plural off by one |

`selectionSlice.test.ts` (call the reducer directly):

| Test name | Must fail if… |
|---|---|
| `starting selects the given keys once and sets the anchor` | dedupe or anchor dropped |
| `toggling adds then removes a key and moves the anchor` | toggle never removes |
| `a range adds keys without dropping the existing ones` | range replaces |
| `select all replaces the selection` | select all merges |
| `clearing keeps the mode on` / `ending resets everything` | wrong reset |
| `pruning keeps only keys on screen and drops a hidden anchor` | prune keeps hidden keys |
| `pruning with nothing to drop returns the same state object` (`toBe`) | a new object is returned (would loop the Sidebar effect) |
| `a refresh drops keys no longer listed` (dispatch `fetchEntries.fulfilled` action shape) | the extraReducer is missing |

### Acceptance

- No React or MUI import in `selection.ts`. All strings exactly as above.
- `RootState` has `selection`; existing tests pass.

### Verify

```bash
npx vitest run --maxWorkers=2 --testTimeout=60000 src/features/agents/selection.test.ts src/features/agents/selectionSlice.test.ts
npx vitest run --maxWorkers=2 --testTimeout=60000
```

---

## T2. Backend: the `resume_agent` command in both transports

- Depends on: —
- Size: normal (Rust + TS)
- Parallel with: T1, T3, T4

### Files

Modify:
- `desktop/src-tauri/src/commands.rs`: add `resume_args`, `Resumed`,
  `resume_one` (private helper taking `&Runner`), `resume_agent` (command)
  and their tests, **after** `restore_agents` (line ~508). Do not change
  `restore_agents`, `remove_entry`, `rm_args` or `ws_items`.
- `desktop/src-tauri/src/lib.rs`: add `commands::resume_agent,` on the line
  **directly after** `commands::restore_agents,` in `generate_handler!`.
- `desktop/src-tauri/src/online/dispatch.rs`: add `"resume_agent",`
  **directly after** `"restore_agents",` in `COMMANDS`; add the match arm
  after the `"restore_agents"` arm; add tests.
- `desktop/src/api.ts`: add `export interface Resumed` (next to the other
  result types near `Renamed`/`HiddenSet`) and `resumeAgent` **directly
  after** `restoreAgents` in `api`.
- `desktop/src/api.test.ts`: one test.
- `desktop/src/test/fixtures.ts`: add `resumeAgent` to `fakeApi` next to
  `restoreAgents`.
- `desktop/test/tauri-mock.js`: add `resume_agent` next to `remove_entry`.

Must not touch: `web-mock.js` (it forwards to the tauri mock), any
frontend feature file, the "Never touch" list.

### Signatures

```rust
/// The arguments of `ws restore` for one workspace: `restore -- <id>`.
pub fn resume_args(workspace_id: &str) -> Vec<String>;

#[derive(Debug, Deserialize, Serialize, PartialEq, Eq)]
pub struct Resumed {
    pub id: String,
    /// True only when `claude respawn` ran; false when it was already running.
    pub restored: bool,
    /// The session state ws read before restoring (`stopped`, `idle`, …), if any.
    pub state: Option<String>,
}

/// Resumes one stopped agent without a terminal: `ws restore --json -- <id>`.
/// Local only (`ws restore` has no --env).
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn resume_agent(
    state: State<'_, AppState>,
    workspace_id: String,
    environment: Option<String>,
) -> CmdResult<Resumed>;
```

Behaviour, in order:
1. `refuse_remote(environment.as_deref(), "Resuming an agent from the list")?`
   (error code `local_only`, message
   `Resuming an agent from the list isn't supported for an agent on <env>`).
2. A blank `workspace_id` (after `trim`) → `AppError::new("bad_args", "resuming an agent needs its workspace id")`.
3. Run `ws` with `["restore", "--json", "--", id]` (insert `--json` at index 1
   of `resume_args`, as `ws_items` does) and parse stdout as
   `{"workspaces":[{"id","session","state","restored","error"}],"warnings":[]}`.
   Unparseable stdout → `runner::ws_error(&outcome.stderr)`.
4. The first item with `error` → `AppError { code: error.code (default "ws_failed"), message: "<id>: <error.message>" }`, as `ws_items` does.
5. No item → `AppError::new("ws_failed", format!("ws restore reported nothing for {id}"))`.
6. Else `Ok(Resumed { id, restored, state })`.

Dispatch arm:

```rust
"resume_agent" => {
    let (workspace_id, environment) = args!(args, { workspace_id: String, environment: Option<String> });
    result(commands::resume_agent(State::new(&ctx.state), workspace_id, environment).await)
}
```

TypeScript:

```ts
/** What resume_agent did: restored is false when the agent was already running. */
export interface Resumed {
  readonly id: string;
  readonly restored: boolean;
  readonly state: string | null;
}
// in api, directly after restoreAgents:
resumeAgent: async (workspaceId: string, environment = "local"): Promise<Resumed> =>
  call<Resumed>("resume_agent", { workspaceId, environment }),
```

`fakeApi`: `resumeAgent: vi.fn(async (workspaceId: string) => ({ id: workspaceId, restored: true, state: "stopped" })),`

`tauri-mock.js`: `resume_agent: ({ workspaceId }) => ({ id: workspaceId, restored: true, state: "stopped" }),`

### Tests

Rust, `commands.rs` tests module (use `fake_programs` and `Runner::new` like
`ws_items_reports_first_item_error`):

| Test name | Must fail if… |
|---|---|
| `resume_args_put_the_id_after_dashes` (`resume_args("-x") == ["restore","--","-x"]`) | `--` is dropped |
| `resume_reports_a_restored_agent` (fake ws echoes `{"workspaces":[{"id":"x","session":"s","state":"stopped","restored":true,"error":null}],"warnings":[]}`) | parse or field mapping breaks |
| `resume_of_a_running_agent_is_not_an_error` (`restored:false`, `state:"idle"`) | restored=false is turned into an error |
| `resume_reports_the_item_error` (`error:{code:"workspace_not_found",message:"not found"}`, exit 3) | the item error is ignored or its code lost; message is `x: not found` |
| `resume_with_no_item_fails` (`{"workspaces":[],"warnings":[]}`) | an empty list is treated as success |

Rust, `online/dispatch.rs` tests (use `ctx_with` / `app_error`):

| Test name | Must fail if… |
|---|---|
| `resume_agent_runs_ws_restore_for_one_workspace` (fake ws `echo "$@" >&2; exit 1` → message `restore --json -- fix-1`) | args or `--json` placement change |
| `resume_agent_refuses_a_remote_environment` (`environment: "linux-server"` → code `local_only`, and the fake ws did not run: use `logging_ctx`) | `refuse_remote` is removed |
| `resume_agent_with_a_blank_workspace_id_is_bad_args` | the blank check is removed |

`commands_match_generate_handler` and `every_command_is_handled` must pass.

`api.test.ts`: `resumeAgent invokes resume_agent with the workspace and environment`
(assert `invoke` called once with `("resume_agent", { workspaceId: "fix-1", environment: "local" })`;
must fail if the command name or argument names change).

### Acceptance

- Single resume (attach) and `restore_agents`/`remove_entry` unchanged
  (`git diff` shows no edits to them).
- Both feature sets compile; clippy clean; fmt clean.

### Verify

```bash
cd desktop/src-tauri
cargo fmt --check
cargo test -j 4 --no-default-features --features online -- resume commands_match_generate_handler every_command_is_handled
cargo test -j 4 -- resume
cargo clippy -j 4 --no-default-features --features online --all-targets -- -D warnings
cargo clippy -j 4 --all-targets -- -D warnings
cd .. && export PATH=$(ls -d $CLAUDE_JOB_DIR/tmp/node22/node-*/bin):$PATH && npm ci && npm run typecheck
npx vitest run --maxWorkers=2 --testTimeout=60000 src/api.test.ts
npx vitest run --maxWorkers=2 --testTimeout=60000
```

---

## T3. Tree: multi-select and modifier clicks

- Depends on: —
- Size: small
- Parallel with: T1, T2, T4

### Files

Modify: `desktop/src/ui/Tree.tsx`, `desktop/src/ui/Tree.test.tsx`,
`desktop/src/ui/List.module.css` (add `.check` and `.checkOn` only).
Must not touch: `useRovingFocus.ts`, `List.tsx`, any feature file, the
"Never touch" list.

### API (additions only; existing props unchanged)

```ts
export interface TreeMultiSelect {
  readonly checkedKeys: ReadonlySet<string>;
  /** A click, Ctrl/⌘-click, Space or Enter on a row. */
  readonly onToggle: (key: string) => void;
  /** Shift-click: every visible key from the anchor to the clicked key, inclusive, in screen order. */
  readonly onRange: (keys: readonly string[]) => void;
}

export interface TreeProps<T> {
  // … existing …
  /** Turns rows into checkable items (aria-multiselectable); rows no longer call onSelect. */
  readonly multiSelect?: TreeMultiSelect;
  /** Without multiSelect: Ctrl/⌘-click ("toggle", [key]) or Shift-click ("range", keys from selectedKey to key). */
  readonly onModifierSelect?: (kind: "toggle" | "range", keys: readonly string[]) => void;
}

/** Visible keys from `from` to `to` inclusive, in screen order; [to] when from is null or not visible. */
export const rangeBetween: (visible: readonly string[], from: string | null, to: string) => readonly string[];
```

Behaviour with `multiSelect`:
- `role="tree"` gets `aria-multiselectable="true"`; each `treeitem` gets
  `aria-selected={checkedKeys.has(key)}`.
- Before the chevron, each row renders
  `<span aria-hidden="true" className={checked ? `${styles.check} ${styles.checkOn}` : styles.check}>{checked ? <CheckIcon size={16} /> : null}</span>`.
  CSS: `.check` 16px box (`width/height: var(--space-4)`), `border: 1px solid var(--color-border-strong)`, `border-radius: var(--radius-sm)`, flex centred, `flex: none`;
  `.checkOn` `background: var(--color-accent-solid)`, `border-color: var(--color-accent-solid)`, `color: var(--color-text-on-accent)`.
  Use only tokens that exist in `docs/ui/tokens.css` (check; substitute the nearest existing token if a name differs).
- Roving focus uses a local `focusKey` state (initially `selectedKey`), not
  `selectedKey`: ↑ ↓ Home End move focus and set `focusKey`, never call
  `onSelect`; ← → keep expand/collapse/parent/child, moving focus only.
- Space or Enter on a focused row → `onToggle(key)`; anchor = key.
- Click: plain or Ctrl/⌘ → `onToggle(key)`, anchor = key. Shift →
  `onRange(rangeBetween(visible, anchor ?? selectedKey, key))`.
- The chevron click still only expands or collapses.

Without `multiSelect`:
- Plain click and keys: exactly as today.
- Ctrl/⌘-click with `onModifierSelect` → `onModifierSelect("toggle", [key])`,
  no `onSelect`. Shift-click → `onModifierSelect("range", rangeBetween(visible, selectedKey, key))`, no `onSelect`.
  Without `onModifierSelect`, modifier clicks behave as plain clicks (today).

### Tests (`Tree.test.tsx`, add a `describe("multi-select")`)

| Test name | Must fail if… |
|---|---|
| `marks the tree multiselectable and each checked row selected` | `aria-multiselectable` or per-row `aria-selected` is wrong |
| `a click toggles the row and does not open it` | `onSelect` is still called, or `onToggle` not |
| `Space and Enter toggle the focused row` | the key handler calls `onSelect` |
| `arrows move focus without selecting` (focus moves: `toHaveFocus`) | arrows call `onSelect` or `onToggle` |
| `Shift-click selects the visible range from the last toggled row` | range is wrong or includes collapsed children |
| `Ctrl-click and ⌘-click toggle` | modifier handling dropped |
| `outside multi-select, Ctrl-click and Shift-click call onModifierSelect, not onSelect` | modifier clicks fall through to `onSelect` |
| `outside multi-select without onModifierSelect, a Ctrl-click still selects` | backward compatibility broken |
| `rangeBetween works both ways and falls back to the clicked key` | reverse ranges or null anchor break |

All existing Tree tests pass unchanged.

### Verify

```bash
npx vitest run --maxWorkers=2 --testTimeout=60000 src/ui/Tree.test.tsx src/features/agents/Sidebar.test.tsx src/features/wiki
npx vitest run --maxWorkers=2 --testTimeout=60000
grep -nE '#[0-9a-fA-F]{3,6}\b|z-index: *[0-9]|[0-9]+ms' src/ui/List.module.css   # no new hits
```

---

## T4. Docs and living mockups

- Depends on: — (written from design.md; no code)
- Size: normal (docs only; may run beside any heavy task)
- Parallel with: T1, T2, T3

### Files

Modify:
- `docs/ui/mockups/agents.html`: append **five** screens after the last
  screen (`agents-toasts`), before `</main>`, each a
  `<section class="screen" id="…">` with `screen__head` (h2, `screen__audit`
  "Audit: ADR 0090", `screen__notes`) and a `.frame` showing desktop and
  phone (`desk-only` / `phone-only` as the existing screens do). Copy the
  app shell markup of `agents-list` (rail, list column, statusbar,
  bottom-nav) and change only what the screen shows.
- `docs/ui/mockups/index.html`: five rows in the agents table, after the
  `agents-toasts` row, format `<tr><td><a href="agents.html#<id>"><code><id></code></a></td><td><description></td></tr>`.
- `docs/ui/mockups/shoot.mjs`: add to `EXTRA` exactly
  `"agents-select-dark-desktop.png"`, `"agents-select-dark-phone.png"`,
  `"agents-bulk-remove-light-desktop.png"`, `"agents-bulk-failed-dark-phone.png"`
  (keep the comment above it accurate).
- `docs/ui/mockups/img/`: the four new PNGs (rendered, see Verify). The
  re-render of `agents.html` must leave the existing four `agents-list-*`
  PNGs byte-identical (git shows them unchanged).
- `docs/ui/mockups/README.md`: "150 screens in 15 pages" → "155 screens in
  15 pages"; "66 PNGs" → "70 PNGs" and "three more screens" → "seven more
  screens"; in the agents gallery table add rows `agents-select`,
  `agents-bulk-remove` and `agents-bulk-failed` with only the committed
  cells filled, in the same format as `conversation-needs-input`.
- `docs/ui/components.md`: in "List and Tree" add a row `Multi-select`:
  Tree only; `aria-multiselectable` on the tree, `aria-selected` per row, a
  decorative check box, the row is the control; and a new section
  `## BulkBar` (after Tree) describing the bar from design.md §5.
- `docs/ui/navigation.md`: a subsection `### Selection mode` under "Where an
  action goes": the entry points, the in-mode click/keys, Select all,
  Clear, Done/Esc, only rows on screen, Needs input hidden, phone; note that
  no shortcut row is added (Esc's row already covers it).
- `docs/ui/feedback.md`: a subsection `### Bulk actions` under Loading:
  progress in the bar (determinate, `{verb}… n of N`), per-row spinner and
  tags, one result toast with the table from design.md §4, Retry, Stop;
  and in "When to confirm" add `Remove several agents (one dialog for the
  whole selection)` to the "Deletes data…" row and `Resume several agents`
  to the "Bulk and harmless" row. (`When to confirm` lives in
  `docs/ui/disclosure.md`: edit it there.)
- `docs/ui/disclosure.md`: as above, the two "When to confirm" rows only.
- `desktop/README.md`: in the **Manage** bullet, add one sentence:
  `Select in the All agents heading picks several agents (Ctrl/⌘- or Shift-click also work) to resume or remove at once; remove asks once and lists everything it deletes ([ADR 0090](../docs/adrs/0090-bulk-agent-actions.md)).`
- `docs/online.md`: after the Screenshots tables, one sentence:
  `The Agents list's Select mode resumes or removes several agents at once, on a phone too ([ADR 0090](adrs/0090-bulk-agent-actions.md)).`

Must not touch: `kit.css`, `kit.js`, `tokens.css`, `contrast.md`,
`dialogs.html`, other mockup pages, `docs/ui/screenshots/**`, any code.
Style new bits with existing kit classes (`.check`, `.check__box`,
`.disclosure--row`, `.disclosure__header`, `.disclosure__body`,
`.disabled-reason`, `.progress`, `.progress__bar`, `.spinner`,
`.spinner--16`, `.tag--danger`, `.toast`, `.toast--error`,
`.toast__actions`, `.dialog`, `.dialog__actions`, `.btn`, `.btn--danger`,
`.btn--outlined`, `.mono`, `.meta`) or inline `style` with `var(--…)` only.

### The five screens (use the mock names from `agents-list`)

| id | h2 | Shows |
|---|---|---|
| `agents-select` | `Agents: selection mode` | Heading `3 selected` · `Select all` · `Clear` · `Done`; Needs input hidden; tree rows with check boxes, three checked (one parent with children); bar `Resume 1` and `Remove 5…`, and one closed disclosure `Can't be resumed (2)` (an empty `Can't be removed` is not shown). Phone: same, bar above the bottom nav |
| `agents-select-reasons` | `Agents: selection with disabled reasons` | All checked rows running or on offline `win-rig`; `Resume` disabled with the DisabledReason `None of the selected agents can be resumed.`; disclosure `Can't be resumed (3)` open listing `fix-login — Already running`, `ip-win — Resuming several agents on win-rig isn't supported yet; open it and use Resume`, `scratch — A shell can't be resumed` |
| `agents-bulk-remove` | `Agents: remove the selection` | ConfirmDialog `Remove 2 agents and 3 they started?`; the `Removed` tree; the warning sentence and bold `This can't be undone.`; the `Workspaces deleted (5)` disclosure **open** with five mono paths; `1 selected agent won't be removed:` `ip-win — win-rig is offline`; buttons `Cancel` / `Remove 5 agents` |
| `agents-bulk-progress` | `Agents: removing, with progress` | Bar `Removing… 2 of 5` with a determinate progress bar at 40 % and `Stop`; rows: two gone, one with a 16px spinner, two queued |
| `agents-bulk-failed` | `Agents: partial failure` | Error toast `Couldn't remove 2 of 5 agents: docs-sweep, api-bump` with `Retry` and an open Details listing `docs-sweep: session_mismatch: …` and `api-bump: workspace_busy: …`; the two rows with the `failed` danger tag and still selected (`2 selected`); bar back to `Resume 0`/`Remove 2…` |

Each `screen__notes` cites design.md for the strings and says which task
builds it (T5–T8).

### Verify

```bash
export PATH=$(ls -d $CLAUDE_JOB_DIR/tmp/node22/node-*/bin):$PATH
P=$CLAUDE_JOB_DIR/tmp/pw; [ -d $P/node_modules/playwright ] || (mkdir -p $P && cd $P && npm init -y >/dev/null && npm i playwright && npx playwright install chromium-headless-shell)
PW_DIR=$P node docs/ui/mockups/shoot.mjs agents.html
node docs/ui/mockups/shoot.mjs --check     # must print: 155 screens in 15 pages … 70 committed screenshots present
node docs/ui/contrast.mjs --check
git status --short docs/ui/mockups/img     # only the four new PNGs are added; no existing PNG modified
```

Look at each new PNG (open the file) and check: nothing clipped or
overlapping, no horizontal scroll on phone, tap targets look ≥44px on phone.

---

## T5. Bulk runner, bulk slice and Retry

- Depends on: T1, T2
- Size: normal
- Parallel with: T6, T7

### Files

Create: `desktop/src/features/agents/bulk.ts`, `bulk.test.ts`,
`bulkSlice.ts`, `bulkSlice.test.ts`.

Modify:
- `desktop/src/store.ts`: add `bulk: bulkReducer,` (alphabetical: after
  `artifacts`). Nothing else.
- `desktop/src/notice.ts`: add `| "retryBulk"` to `UndoKind` (last).
- `desktop/src/features/undoHandlers.ts`: import `undoRetryBulk` from
  `./agents/bulkSlice`; add `retryBulk: undoRetryBulk,` to the Record.
- `desktop/src/features/undoHandlers.test.ts`: add `"retryBulk"` to `allKinds`.

Must not touch: `api.ts`, `agentsSlice.ts`, `selection.ts` (import only),
`selectionSlice.ts` (import only), any component, the "Never touch" list.

### `bulk.ts` (pure)

```ts
import { toAppError, type AppError } from "../../api";
import type { BulkAction } from "./selection";

export const BULK_CONCURRENCY: Readonly<Record<BulkAction, number>> = { resume: 1, remove: 3 };

export interface BulkTask { readonly key: string; readonly run: () => Promise<unknown> }
export type BulkOutcome =
  | { readonly key: string; readonly status: "done" }
  | { readonly key: string; readonly status: "failed"; readonly error: AppError }
  | { readonly key: string; readonly status: "cancelled" };
export interface BulkRunOptions {
  /** At least 1; lower values count as 1. */
  readonly concurrency: number;
  /** Checked before each task starts; true settles the rest as cancelled. */
  readonly shouldStop?: () => boolean;
  readonly onStart?: (key: string) => void;
  readonly onSettle?: (outcome: BulkOutcome) => void;
}
/** Runs at most `concurrency` tasks at once; never rejects; outcomes in task order. */
export const runBounded: (tasks: readonly BulkTask[], options: BulkRunOptions) => Promise<readonly BulkOutcome[]>;

export interface BulkSummary {
  readonly severity: "success" | "warning" | "error";
  readonly message: string;
  readonly detail?: string;
  /** True when Retry applies (failed or cancelled items). */
  readonly retry: boolean;
}
/** The result toast, exactly as design.md §4. names maps key → display name. */
export const summarize: (
  action: BulkAction,
  outcomes: readonly BulkOutcome[],
  names: Readonly<Record<string, string>>,
  extra: { readonly included: number; readonly skipped: number },
) => BulkSummary;
```

`summarize` strings (with `plural` from `selection.ts`; names cut so the
whole message is ≤100 characters, appending ` and {k} more`):
- resume all done: `` `Resumed ${plural(n, "agent")}` `` + `` `; skipped ${s}` `` if s>0.
- remove all done: `` `Removed ${plural(n, "agent")}` `` + `` ` and ${m} ${n === 1 ? "it" : "they"} started` `` if m>0, + `; skipped ${s}` if s>0.
- cancelled, none failed (warning): `` `Stopped after resuming ${done} of ${n} agents` `` / `` `Stopped after removing ${done} of ${n} agents` ``.
- any failed (error): `` `Couldn't resume ${f} of ${n} agents: ${names}` `` / `` `Couldn't remove ${f} of ${n} agents: ${names}` ``; `detail` = failures as `` `${name}: ${error.message}` `` joined with `"\n"`.

### `bulkSlice.ts` (store key `bulk`)

```ts
export type BulkItemStatus = "queued" | "running" | "done" | "failed" | "cancelled";
export interface BulkItem {
  readonly key: string;
  readonly name: string;
  readonly status: BulkItemStatus;
  readonly error: AppError | null;
  /** Keys removed with it (remove only). */
  readonly included: readonly string[];
}
export interface BulkRun {
  readonly id: string;                 // "bulk-1", "bulk-2", … from a module counter
  readonly action: BulkAction;
  readonly items: readonly BulkItem[];
  readonly skipped: number;
  readonly stopping: boolean;
  readonly finished: boolean;
}
export interface BulkState {
  readonly run: BulkRun | null;
  /** The remove confirmation is open for these keys (screen order). */
  readonly confirmKeys: readonly string[] | null;
}
export const bulkReducer: Reducer<BulkState>;
export const { stopRequested, removeConfirmOpened, removeConfirmClosed } = slice.actions;
// internal actions (exported for tests): runStarted, itemStarted, itemSettled, runFinished

/** The pieces eligibility needs, selected separately so components can memoise them. */
export interface EligibilityInputs {
  readonly busy: readonly string[];                       // state.agents.busy
  readonly environments: readonly RemoteEnvironment[];   // state.environments.items
  readonly run: BulkRun | null;                          // state.bulk.run
  readonly now: number;                                  // Date.now()
}
/** environment = environments.find((e) => e.name === entry.environment) for a remote entry, undefined for local;
 *  busy = key in inputs.busy, or a queued/running item of an unfinished run. */
export const eligibilityContext: (inputs: EligibilityInputs) => (entry: Entry) => EligibilityContext;
/** eligibilityContext over the store's state; for thunks only (components use eligibilityContext + useMemo). */
export const eligibilityContextFor: (state: RootState) => (entry: Entry) => EligibilityContext;

/** Runs a plan: refuses (condition) while a run is unfinished or the plan has no items. */
export const runBulk: AsyncThunk<void, { readonly plan: BulkPlan }, …>; // createAppThunk("bulk/run", …)

/** Toast Retry for run id `target`. */
export const undoRetryBulk: UndoHandler;
```

`runBulk` steps (design.md §4): `runStarted` (items queued); tasks via
`runBounded` with `BULK_CONCURRENCY[plan.action]`, `shouldStop: () => getState().bulk.run?.stopping === true`;
resume task = `extra.api.resumeAgent(entry.workspaceId as string, entry.environment)`;
remove task = `if (entry.sessionId !== null) await dispatch(closeTerminal(`attach:${entry.sessionId}`));`
then `extra.api.removeEntry(entry.workspaceId, entry.sessionId, false, entry.environment)`;
after: if remove and `ui.selectedKey` is a done item or one of its
`included` → `dispatch(selected(null))`; `runFinished`;
`dispatch(noticeShown({ severity, message, detail, action: retry ? { label: "Retry", command: { kind: "retryBulk", target: run.id } } : undefined }))`
(omit `action`/`detail` keys when absent);
`void dispatch(fetchEntries())`; then failed+cancelled keys non-empty →
`dispatch(allSelected(keys))` else `dispatch(selectionEnded())`.

`undoRetryBulk({ target })`: if `bulk.run?.id !== target` →
`noticeShown({ severity: "info", message: "Nothing to retry" })`. Else keys =
failed and cancelled items' keys; resume → `dispatch(runBulk({ plan: planBulk("resume", entries, keys, eligibilityContextFor(state)) }))`;
remove → `dispatch(sectionChosen("agents"))`, `dispatch(selectionStarted(keys))`, `dispatch(removeConfirmOpened(keys))`.

### Tests

`bulk.test.ts` (deferred promises you resolve by hand; no timers needed):

| Test name | Must fail if… |
|---|---|
| `never runs more than the limit at once` (6 tasks, limit 3: count in-flight; max is exactly 3) | the limit is ignored or off by one |
| `limit 1 runs one at a time in order` | resume concurrency is not serial |
| `a failure does not stop the others; outcomes keep task order` | a rejection aborts the run or order changes |
| `a thrown non-Error becomes an AppError` | `toAppError` is not applied |
| `stop: queued tasks are cancelled, running ones finish` | stop aborts running tasks or starts queued ones |
| `concurrency below 1 counts as 1` | 0 hangs |
| `onStart and onSettle fire once per task` | callbacks missing or doubled |
| `BULK_CONCURRENCY is resume 1, remove 3` | constants change |
| `summarize: success messages for resume and remove, with included and skipped` | wording or counts change |
| `summarize: failures name the agents, cut to 100 characters, with detail lines` | names not truncated or detail missing |
| `summarize: stopped without failures is a warning with retry` | severity or retry flag wrong |

`bulkSlice.test.ts` (`testStore({ api: fakeApi({...}) , state })`):

| Test name | Must fail if… |
|---|---|
| `resume calls resumeAgent once per item, one at a time` | wrong API or concurrency |
| `remove closes the attach terminal, then removes with keepChildren false` | `keepChildren` true, or terminal not closed |
| `partial failure: an error toast with Retry and Details, failed keys stay selected` | wrong notice or selection |
| `success: one success toast, one refresh, selection mode ends` | per-item toasts, no refresh, or mode stays |
| `removing the open agent or one included under a removed parent selects nothing` | `selected(null)` not dispatched |
| `a second run is refused while one is unfinished` | the condition is missing |
| `Stop: stopRequested cancels the queued items` | `shouldStop` not wired |
| `Retry of a resume re-runs only the failed ones` | retries all |
| `Retry of a remove reopens the confirmation for the failed ones instead of removing` | remove retried without confirmation |
| `Retry of an old run says Nothing to retry` | stale run retried |
| `eligibilityContext marks keys of a running item busy and finds a remote entry's environment` | busy ignores the bulk run, or the environment lookup is missing |

`undoHandlers.test.ts` passes with `retryBulk`.

### Verify

```bash
npx vitest run --maxWorkers=2 --testTimeout=60000 src/features/agents/bulk.test.ts src/features/agents/bulkSlice.test.ts src/features/undoHandlers.test.ts
npx vitest run --maxWorkers=2 --testTimeout=60000
```

---

## T6. The bulk remove confirmation

- Depends on: T1
- Size: small
- Parallel with: T5, T7

### Files

Create: `desktop/src/features/agents/BulkRemoveDialog.tsx`,
`BulkRemoveDialog.module.css`, `BulkRemoveDialog.test.tsx`.
Must not touch: `RemoveDialog.tsx` (read it as the model), `ConfirmDialog.tsx`,
the "Never touch" list, any other file.

### Component

```tsx
export interface BulkRemoveDialogProps {
  readonly plan: BulkPlan;          // action "remove"
  readonly entries: readonly Entry[]; // for descendant depths (descendantsOf)
  readonly open: boolean;
  readonly onClose: () => void;
  /** Starts the run; must not throw. The dialog closes right after. */
  readonly onConfirm: () => void;
}
export const BulkRemoveDialog: (props: BulkRemoveDialogProps) => JSX.Element;
```

A `ConfirmDialog` with `tone="danger"`; title, confirm label and body in the
order and with the exact strings of design.md §5 "Remove confirmation"
(n = `plan.items.length`, m = `plan.total - n`, total = `plan.total`):
- titles: `` `Remove agent ${name}?` `` · `` `Remove ${name} and ${plural(m, "agent")} it started?` `` ·
  `` `Remove ${n} agents?` `` · `` `Remove ${n} agents and ${m} they started?` ``
- confirm: `Remove` (total 1) or `` `Remove ${total} agents` ``.
- list `aria-label="Removed"`: item `<b>{name}</b>` + muted describe
  (copy `describe` from `RemoveDialog.tsx`: repos and lowercase status, or
  `review · its findings are kept`); included entries indented by depth
  (`descendantsOf(entries, item.entry)` gives depth) with `ArrowReturnIcon`,
  indent via CSS `padding-left: calc(var(--space-4) * depth)` (inline style
  using the token).
- warning: `Their agents are stopped and deleted, and their workspaces removed with anything not pushed: uncommitted changes, unpushed commits and stashes.` then `<strong>This can't be undone.</strong>`
- sessions sentence when any item/included entry has `workspaceId === null`:
  `Sessions outside a workspace are deleted; their transcripts stay available to resume in Claude Code.`
- `Disclosure` `id="bulk-remove-paths"` `level="row"` `title="Workspaces deleted"` `count={w}`
  (closed), body `<ul aria-label="Workspaces deleted">` with each path in a
  `mono` class; remote ones as `` `${environment}: ${path}` ``.
- other environments sentence (only if an included entry's environment
  differs from its item's):
  `` `Workspaces on other environments (${envs.join(", ")}) are removed by the controller about a minute after their parent, once their environment is online.` `` (envs sorted, unique).
- skipped (only if any): `` `${plural(s, "selected agent")} won't be removed:` `` and
  `<ul aria-label="Not removed">` of `` `${name} — ${reason}` ``.
- `onConfirm` of ConfirmDialog = `() => { onConfirm(); }` (synchronous, so it closes).

### Tests (`BulkRemoveDialog.test.tsx`, plans built with `planBulk` from `treeEntries()`)

| Test name | Must fail if… |
|---|---|
| `titles: one agent, one with children, several, several with children` | any title template changes |
| `the confirm button counts every agent removed` | label uses items instead of total |
| `lists each removed agent with its children under it` (`within(getByRole("list", { name: "Removed" }))`) | descendants missing |
| `a covered child appears once, under its parent` | covered child listed twice |
| `says it can't be undone and lists the deleted paths in a closed disclosure` (expand with the button, then `getByRole("list", { name: "Workspaces deleted" })`) | warning or paths missing, or the disclosure starts open |
| `lists skipped agents with their reasons` | skipped list missing |
| `focus starts on Cancel; Confirm calls onConfirm once and closes` | wrong initial focus or double call |
| `shows the sessions sentence only when a bare session is removed` | sentence always/never shown |

### Verify

```bash
npx vitest run --maxWorkers=2 --testTimeout=60000 src/features/agents/BulkRemoveDialog.test.tsx
npx vitest run --maxWorkers=2 --testTimeout=60000
```

---

## T7. Selection mode in the Agents list

- Depends on: T1, T3
- Size: normal
- Parallel with: T5, T6

### Files

Create: `desktop/src/features/agents/SelectionHeader.tsx`,
`SelectionHeader.test.tsx`.
Modify: `desktop/src/features/agents/Sidebar.tsx`, `Sidebar.test.tsx`,
`Sidebar.module.css`.
Must not touch: `EntryRow.tsx`, `ui/Tree.tsx` (use it), `AgentsActions.tsx`,
the "Never touch" list. No bulk bar here (T8).

### `SelectionHeader`

```tsx
export interface SelectionHeaderProps {
  readonly active: boolean;
  readonly count: number;          // selected keys
  readonly allSelected: boolean;   // every matching row on screen is selected
  readonly onStart: () => void;
  readonly onSelectAll: () => void;
  readonly onClear: () => void;
  readonly onDone: () => void;
}
```

Rendered inside the All agents `<h2>` row, after the count, pushed right.
- Off: MUI `Button size="small"` text `Select`, `aria-label="Select agents"`.
- On: `<span role="status">{`${count} selected`}</span>`; `Select all`
  (not rendered when `allSelected`); `Clear` (not rendered when `count === 0`);
  `Done`. Buttons `size="small"`.
- On a phone (`PHONE_QUERY` from `styles/breakpoints`) each button has
  `min-height: var(--hit-target-min)` (44px, `docs/ui/tokens.css`) via a
  class in `Sidebar.module.css`.

### Sidebar changes

- Read `s.selection`. `visibleRowKeys` = the All agents rows on screen:
  flatten `uiForest` following `expandedKeys` (same rule as Tree's
  `visibleKeys`). `selectableAllKeys` = those whose `item.match` is true.
- While `active`: do not render the Needs input section; pass
  `multiSelect={{ checkedKeys, onToggle: (k) => dispatch(keyToggled(k)), onRange: (ks) => dispatch(rangeSelected(ks)) }}`
  to the All agents `Tree` (`checkedKeys` memoised `new Set(keys)`).
- While not active: pass `onModifierSelect={(kind, keys) => dispatch(selectionStarted(keys))}` to the All agents Tree only.
- `useEffect`: when `active`, `dispatch(selectionPruned(visibleRowKeys))`
  whenever the joined `visibleRowKeys` string changes.
- `useShortcut("Escape", handler, { enabled: active })` (from
  `ui/shortcuts`): ignore when `document.querySelector('[role="dialog"], [role="menu"]')`
  is not null; else `dispatch(selectionEnded())`.
- Header callbacks: `onStart` → `selectionStarted([])`; `onSelectAll` →
  `allSelected(selectableAllKeys)`; `onClear` → `selectionCleared()`;
  `onDone` → `selectionEnded()`.

### Tests

`SelectionHeader.test.tsx`:

| Test name | Must fail if… |
|---|---|
| `off: shows Select with the name Select agents` | label or name changes |
| `on: shows the count as a status, Select all, Clear and Done` | role or labels wrong |
| `hides Select all when all are selected and Clear when none are` | buttons rendered with nothing to do |

`Sidebar.test.tsx` (add a `describe("selection mode")`; use `treeEntries()`):

| Test name | Must fail if… |
|---|---|
| `Select enters the mode, hides Needs input and makes the tree multiselectable` | Needs input still shown or no `aria-multiselectable` |
| `clicking rows toggles them and does not open the agent` (`ui.selectedKey` unchanged) | rows still call `selected` |
| `Select all picks matching rows on screen only` (hidden `lint-sweep` not selected without Show hidden; a dimmed context row not selected) | hidden or context rows selected |
| `a filter change drops selected rows it hides` (type in Search) | prune not wired |
| `collapsing a parent drops its selected children` | prune ignores expansion |
| `Esc leaves the mode; not while a dialog is open` | Esc ignored, or fires under a dialog |
| `Ctrl-click a row outside the mode enters it with that row` | `onModifierSelect` not wired |
| existing Sidebar tests | unchanged |

### Verify

```bash
npx vitest run --maxWorkers=2 --testTimeout=60000 src/features/agents/SelectionHeader.test.tsx src/features/agents/Sidebar.test.tsx
npx vitest run --maxWorkers=2 --testTimeout=60000
```

---

## T8. Bulk bar, row progress and wiring

- Depends on: T5, T6, T7
- Size: normal
- Parallel with: —

### Files

Create: `desktop/src/features/agents/BulkBar.tsx`, `BulkBar.module.css`,
`BulkBar.test.tsx`.
Modify: `desktop/src/features/agents/EntryRow.tsx`, `EntryRow.test.tsx`,
`EntryRow.module.css` (only if a style is needed), `Sidebar.tsx`,
`Sidebar.test.tsx`.
Must not touch: `bulk.ts`, `bulkSlice.ts`, `selection*.ts`,
`BulkRemoveDialog.tsx` (use them), `SelectionHeader.tsx`, the "Never touch" list.

### `BulkBar`

```tsx
export interface BulkBarProps {
  readonly selectedCount: number;
  readonly resumePlan: BulkPlan;
  readonly removePlan: BulkPlan;
  readonly run: BulkRun | null;     // shows progress while !run.finished
  readonly onResume: () => void;
  readonly onRemove: () => void;    // opens the confirmation
  readonly onStop: () => void;
}
```

`<section aria-label="Bulk actions" className={styles.bar}>`, sticky at the
bottom of the list column (`position: sticky; bottom: 0`, background
`var(--color-surface-raised)`, top border `var(--color-border)`, padding
`var(--space-2) var(--space-3)`); on a phone it sits above the bottom nav
(the list column already ends above it; check in the T8 screenshot list).

- Running (`run !== null && !run.finished`): text
  `` `Resuming… ${settled} of ${n}` `` / `` `Removing… ${settled} of ${n}` ``
  (settled = done+failed+cancelled), MUI `LinearProgress variant="determinate"`
  `value={settled / n * 100}` `aria-label="Bulk progress"`, and `Button` `Stop`
  with `loading={run.stopping}` and `disabled={run.stopping}` (the label stays
  `Stop`). No action buttons.
- Otherwise: `Button` text `Resume ${r}` (r = `resumePlan.items.length`;
  label `Resume` when r is 0) and `Button variant="outlined" color="error"`
  `Remove ${t}…` (t = `removePlan.total`; `Remove…` when 0).
  - `selectedCount === 0`: both disabled, `aria-describedby` → a
    `DisabledReason` `Select agents to resume or remove them.`
  - r = 0 (and selected): Resume disabled, DisabledReason
    `None of the selected agents can be resumed.`; same for remove with
    `None of the selected agents can be removed.` (two lines when both).
  - `Disclosure` `id="bulk-skipped-resume"` `level="row"` `title="Can't be resumed"`
    `count` = resume skipped, when non-empty; `id="bulk-skipped-remove"`
    `title="Can't be removed"` likewise. Body: `<ul>` of
    `` `${entry.name} — ${reason}` ``.

### `EntryRow`

Add `readonly bulkStatus?: BulkItemStatus | undefined;` and
`readonly bulkAction?: BulkAction | undefined;`. In `trailing` (before the
step progress): `running` → `<Spinner size={16} label={`${bulkAction === "remove" ? "Removing" : "Resuming"} ${entry.name}`} />`;
`failed` → `<Tag tone="danger">failed</Tag>`; `cancelled` →
`<Tag>not started</Tag>`; anything else → nothing. Without the prop,
unchanged.

### Sidebar wiring

- Read `s.bulk`. `orderedSelected` = `visibleRowKeys` filtered to selected
  keys (screen order). Select `s.agents.busy`, `s.environments.items` and
  `s.bulk.run` separately and build `ctxFor = useMemo(() => eligibilityContext({ busy, environments, run, now: Date.now() }), [busy, environments, run])`.
  Never pass `eligibilityContextFor` to `useAppSelector` (it returns a new
  function every call).
- `resumePlan` / `removePlan` = `planBulk(…, allEntries, orderedSelected, ctxFor)`
  (memoised; `allEntries`, not the environment-filtered list, so children on
  other environments are included).
- Render `BulkBar` after the All agents section when `selection.active || (bulk.run !== null && !bulk.run.finished)`.
  `onResume` → `dispatch(runBulk({ plan: resumePlan }))`; `onRemove` →
  `dispatch(removeConfirmOpened(orderedSelected))`; `onStop` → `dispatch(stopRequested())`.
- Render `BulkRemoveDialog` with `open={bulk.confirmKeys !== null}` and
  `plan = planBulk("remove", allEntries, bulk.confirmKeys ?? [], ctxFor)` (memoised);
  `onClose` → `removeConfirmClosed()`; `onConfirm` →
  `dispatch(removeConfirmClosed()); void dispatch(runBulk({ plan }))`.
- `renderItem` passes `bulkStatus` / `bulkAction` from `bulk.run` items by key.

### Tests

`BulkBar.test.tsx`:

| Test name | Must fail if… |
|---|---|
| `counts eligible agents in the button labels` | labels use the selection count |
| `nothing selected: both disabled with a visible reason linked by aria-describedby` | reason missing or not linked |
| `none eligible: the action is disabled with its reason and the skipped list` | button enabled or list missing |
| `lists skipped agents with reasons in a disclosure` | disclosure missing |
| `running: progress, count and Stop; no action buttons` | buttons still shown or progress missing |
| `Stop calls onStop; stopping disables it` | Stop not wired |

`EntryRow.test.tsx`: `shows a spinner while its bulk item runs, and failed / not started tags`
(must fail if any status maps wrong); `without bulkStatus nothing changes`.

`Sidebar.test.tsx` (`describe("bulk actions")`, `fakeApi` with
`resumeAgent`/`removeEntry` mocks):

| Test name | Must fail if… |
|---|---|
| `Resume runs for eligible selected agents only` (one stopped, one running) | ineligible one is called |
| `Remove opens one confirmation listing the selection; Cancel removes nothing` | removes without confirming |
| `confirming removes each root once, children included, not twice` (select `orch` and `t1`) | `removeEntry` called for `t1` |
| `a failure shows an error toast with Retry and keeps the failed row selected` | wrong toast or selection |
| `the bar shows progress while the run is going` | progress missing |

### Verify

```bash
npx vitest run --maxWorkers=2 --testTimeout=60000 src/features/agents/BulkBar.test.tsx src/features/agents/EntryRow.test.tsx src/features/agents/Sidebar.test.tsx
npx vitest run --maxWorkers=2 --testTimeout=60000
cd .. && node docs/ui/mockups/shoot.mjs --check
grep -nE '#[0-9a-fA-F]{3,6}\b|z-index: *[0-9]|[0-9]+ms' desktop/src/features/agents/*.module.css   # no new hits
```

App screenshots (for the orchestrator's screenshot child, not this task):
with `docs/ui/screenshots/shoot-app.mjs` and the committed mock, open
Agents, press `Select`, click three rows, then `Remove 3…`; check at
1440×900 and 390×844 (dark and light): no clipped buttons in the heading or
bar, no horizontal scroll, bar above the bottom nav, tap targets ≥44px.

---

## T9. Fixes from the screenshot pass

- Depends on: T8
- Size: normal
- Parallel with: —

A screenshot pass of the real app (Vite + `desktop/test/tauri-mock.js` +
Playwright) found five defects the jsdom tests could not see, and mockup
mismatches. Branch `feat/bulk-agent-actions-t9`. Each fix is test-first.

### Files

Create: `desktop/src/features/agents/openOverlay.ts`, `openOverlay.test.ts`.
Modify: `Sidebar.tsx`, `Sidebar.test.tsx`, `SelectionHeader.tsx`,
`SelectionHeader.test.tsx`, `Sidebar.module.css`, `BulkBar.tsx`,
`BulkBar.module.css`, `BulkBar.test.tsx` (all in `desktop/src/features/agents/`),
`desktop/src/ui/ToastHost.module.css` (phone offset only), `desktop/src/index.css` (the `:root` default) and
`desktop/src/ui/ToastHost.test.tsx`; `BulkRemoveDialog` only if its initial
focus is wrong and the fix is local.
Docs: `docs/ui/mockups/agents.html`, the bulk PNGs from `shoot.mjs`,
`docs/ui/screenshots/bulk-agent-actions/*.png` (re-taken, plus
`web-select-light-desktop.png`).
Must not touch: `ConfirmDialog.tsx`, `kit.css`, `kit.js`, `tokens.css`, the
"Never touch" list, toast behaviour other than the phone offset.

### The fixes

1. **Esc leaves the mode.** `Sidebar.tsx` bailed when any
   `[role="dialog"], [role="menu"]` existed; the app always mounts a closed,
   docked, `visibility: hidden` MUI Drawer with `role="dialog"`. New
   `hasOpenOverlay()` (`openOverlay.ts`) counts only such elements that are
   rendered and visible: not `aria-hidden="true"` (self or ancestor), no
   ancestor-or-self with `display: none`, computed `visibility` not `hidden`.
   Sidebar uses it.
2. **Bar height.** The two "Can't be …" disclosures go in one
   `.skipped` wrapper with `max-height` and `overflow: auto` (tokens only for
   spacing; the cap is a viewport fraction, so the bar never covers the
   heading buttons). The disclosure buttons stay focusable inside it, so it
   scrolls from the keyboard.
3. **Toast above the bar on phone.** `BulkBar` publishes its height as the CSS
   variable `--bulk-bar-height` on `document.documentElement` (ResizeObserver
   when available) and removes it on unmount. `ToastHost.module.css` adds
   `var(--bulk-bar-height)` (default `0px` on `:root` in `index.css`; the guard bans var() fallbacks) to the phone `.stack` bottom only. Desktop
   rule unchanged.
4. **Heading fits 300 px.** In the mode the heading wraps
   (`flex-wrap: wrap`) and the selection controls take their own full-width
   line (`.selectionBarOn`), wrapping themselves if still too wide. Phone
   tap targets stay `var(--hit-target-min)` (44 px on phone).
5. **Focus.** Entering the mode through the `Select agents` button moves focus
   to the first mode-on button; leaving the mode (Done, Esc, run finished)
   moves focus back to `Select agents` when focus was lost (body) or inside
   the Agents nav. Ctrl-click entry does not move focus.
6. **Dialog initial focus.** Checked in the browser: the bulk remove dialog
   opens with focus on the dialog container, not on Cancel (MUI's Fade keeps
   the dialog `visibility: hidden` when React's `autoFocus` runs, so it is
   lost). The cause is in `ConfirmDialog` (shared by every confirmation), so
   it is left alone and noted in the report; Cancel is still the first Tab stop.
   No jsdom test asserts Cancel focus, because jsdom would pass where the
   browser does not.

### Tests (each must fail if its fix is reverted)

| Test | Must fail if… |
|---|---|
| `openOverlay.test.ts` `ignores a hidden docked drawer`, `counts an open dialog / menu`, `ignores aria-hidden and display none` | the visibility filter is removed |
| `Sidebar.test.tsx` `Esc leaves the mode although a hidden docked drawer is mounted`; existing dialog/menu tests stay | the filter is removed, or a real open dialog stops blocking |
| `BulkBar.test.tsx` `publishes its height as --bulk-bar-height and removes it on unmount` | the variable is not set or not removed |
| `BulkBar.test.tsx` `the skipped lists sit in a capped scroll area` (class present; CSS file has `max-height` and `overflow: auto` on `.skipped`) | the cap is removed |
| `ToastHost.test.tsx` `the phone stack is raised by --bulk-bar-height` (reads the CSS) | the offset is removed |
| `SelectionHeader.test.tsx` / `Sidebar.test.tsx` `focus moves to the first control on Select and back to Select agents on Done and on Esc` (user-event, `toHaveFocus`) | either move is removed |

Layout fixes (2, 4) and the real offset (3) are CSS: they are measured in the
browser (step 4 of the task) and reported with numbers.

### Mockups

Update `agents-select`, `agents-select-reasons`, `agents-bulk-remove`,
`agents-bulk-progress`, `agents-bulk-failed` to match the app: controls inline
in the All agents heading (own line) as text buttons, `Done` not filled;
disclosure count a muted number without parentheses; `Resume` label when
nothing is resumable; Details lines `name: message`. Re-shoot with `shoot.mjs
agents.html`; only the bulk PNGs may change.

### Verify

```bash
npx vitest run --maxWorkers=2 --testTimeout=60000 src/features/agents src/ui/ToastHost.test.tsx
npx vitest run --maxWorkers=2 --testTimeout=60000
npm run typecheck
cd .. && node docs/ui/mockups/shoot.mjs --check && node docs/ui/contrast.mjs --check
grep -nE '#[0-9a-fA-F]{3,6}\b|z-index: *[0-9]|[0-9]+ms' desktop/src/features/agents/*.module.css desktop/src/ui/ToastHost.module.css   # no new hits
```

## T10. ws review fixes

- Depends on: T9
- Size: normal
- Parallel with: —

Branch `feat/bulk-agent-actions-t10`. Findings of the
whole-branch `ws review`; the Tree two-selection-modes refactor, history
rewrites and ADR status changes are out of scope (follow-ups).

### Files

`desktop/src/features/agents/bulkSlice.ts`, `bulkSlice.test.ts`, `bulk.ts`,
`selection.ts`, `selection.test.ts`, `Sidebar.tsx`, `Sidebar.test.tsx`,
`RemoveDialog.tsx` (only the `plural` import), `desktop/src/ui/Tree.tsx`,
`Tree.test.tsx`, `desktop/src-tauri/src/online/dispatch.rs`.

### The fixes

- **A. Unfinished run.** In `runBulk`, everything after `runStarted` runs in
  `try/finally` so `runFinished` is always dispatched. Items still queued or
  running when an internal error escapes are settled as failed with
  `Internal error: <message>`; the result toast is an error toast saying so.
- **B. One range anchor.** `TreeMultiSelect` gets an optional `anchorKey`;
  Tree drops its local anchor state in multi-select mode and Sidebar passes the
  selection slice's anchor. Fallback when the slice has no anchor: `selectedKey`
  (as today). Shift-clicks also set `focusKey`; `focusKey` re-syncs when its
  row leaves the visible list. `onModifierSelect` (non multi-select) unchanged.
- **C. Run id from state.** The module `runCounter` is removed; `BulkState`
  holds `nextRunId`. Ids keep the `bulk-<n>` format; the Retry toast target is
  unchanged.
- **D. No `workspaceId as string`.** A null `workspaceId` makes that item fail
  with a descriptive error (hand-built plan).
- **E. Prune effect** depends on a memoised `visibleKeys` array; an empty list
  prunes with `[]`.
- **F. Eligibility.** The pure `eligibilityContext(inputs)` moves to
  `selection.ts` next to `planBulk`; `bulkSlice.ts` keeps only
  `eligibilityContextFor(state)`. No behaviour change.
- **G. Rust wiring tests.** `dispatch.rs`: a success-path `resume_agent` test
  (fake `ws` prints a restored result; the serialized result reaches the caller
  as `{id, restored, state}`), and a `resume_one` test with an error item after
  a successful one.
- **H. Deslop.** Replace "exactly as design.md §4" / "Resume rows of design.md
  §2" comments with a one-line statement of the rule; drop "used by T5, T6 and
  T8"; export `plural` from `selection.ts` and import it in `RemoveDialog.tsx`
  (output unchanged).

### Tests (each must fail if its fix is reverted)

| Test | Must fail if… |
|---|---|
| `bulkSlice.test.ts` run finishes and a later run is accepted when `summarize` throws; stuck items are failed with `Internal error` | the `finally` is removed |
| `bulkSlice.test.ts` run ids restart per store | the id comes from a module counter |
| `bulkSlice.test.ts` hand-built plan with null `workspaceId` fails that item | the cast returns |
| `Tree.test.tsx` two Shift-clicks share the anchor; fallback to `selectedKey`; anchor after clear / select all / prune; Shift-click moves focus; collapsing the focused row's parent keeps a tab stop | the `anchorKey` prop is ignored, the fallback is dropped, or the focus re-sync is removed |
| `Sidebar.test.tsx` empty visible list prunes with `[]`; Shift-click uses the slice anchor | the joined-string dependency returns |
| `dispatch.rs` `resume_agent` success shape; `resume_one` error after success | the arg name, mapping or first-error pick changes |

### Verify

```bash
export PATH=$(ls -d $CLAUDE_JOB_DIR/tmp/node22/node-*/bin):$PATH
cd desktop && npm run typecheck
npx vitest run --maxWorkers=2 --testTimeout=60000 src/features/agents src/ui/Tree.test.tsx
npx vitest run --maxWorkers=2 --testTimeout=60000
cd src-tauri
cargo test -j 4 --no-default-features --features online resume
cargo test -j 4 resume -- --test-threads=1
cargo fmt --check
cargo clippy -j 4 --all-targets -- -D warnings
cargo clippy -j 4 --no-default-features --features online --all-targets -- -D warnings
```

---

# Follow-up: children in the selection (T11–T13)

The user asked for three changes to the PR. They **reverse decision 4**
("only rows on screen are selectable") for the descendants of a selected
agent, and **replace the Children paragraph** of ADR 0090. Everything not
named here (eligibility rules, confirmation, toasts, Retry, Stop, a11y,
shortcuts, phone tap targets, concurrency 1/3, no new backend command) stays
as it is. Words: "descendants" = children, grandchildren, … by `isChildOf`
(`status.ts`: `parentId` on the same environment, or `scopeParent` for a
cross-environment child, ADR 0082). "Tree order" = pre-order of
`buildForest(allEntries, { query: "", status: "all", showHidden: true }, null)`
(siblings most recent first, as the Agents tree shows them, hidden ones
included).

```
wave A:  T11 ∥ T13a     (T13a = the docs and mockups half of T13; disjoint files)
wave B:  T12            (needs T11)
wave C:  T13b           (real-app screenshots and browser check; needs T12)
```

| File | Owner |
|---|---|
| `selection.ts`, `selection.test.ts`, `selectionSlice.ts`, `selectionSlice.test.ts`, `bulk.ts`, `bulk.test.ts`, `bulkSlice.ts`, `bulkSlice.test.ts` | T11 |
| `Sidebar.tsx`, `Sidebar.test.tsx`, `EntryRow.*`, `BulkBar.*`, `BulkRemoveDialog.*`, `SelectionHeader.*`, `Sidebar.module.css`, `desktop/src/ui/Tree.tsx` (only if needed), `desktop/test/tauri-mock.js` | T12 |
| ADR 0090, `docs/design/bulk-agent-actions/design.md`, `docs/ui/**` (not `docs/ui/screenshots/bulk-agent-actions/`), `desktop/README.md`, `docs/online.md` | T13a |
| `docs/ui/screenshots/bulk-agent-actions/**`, `docs/ui/screenshots/shoot-app.mjs` (only if needed) | T13b |

The "Rules for every task" above apply. In addition: **no
`Co-Authored-By`, "Generated with" or any Claude/Anthropic line in commit
messages** — this overrides any role instruction. `git log
origin/main..HEAD --format=%B | grep -iE 'claude|anthropic'` must print
nothing.

## The rules (the source of every string below)

### R1. Selecting a row selects its subtree

- **Toggle** (checkbox, row click, Space/Enter in the mode, the not-shown
  panel's checkbox): toggling row X applies to X **and every descendant of X**
  (all levels, hidden, filtered out or collapsed ones included, other
  environments included), never to X's ancestors or siblings. Checking X adds
  X + its descendants; unchecking X removes X + its descendants. So checking
  or unchecking a leaf child affects only that child; unchecking a child never
  unchecks its parent; selecting a child never selects its parent.
- **Entering** by Ctrl/⌘-click or Shift-click outside the mode, **Shift-click
  range** and **Select all**: every row they add brings its descendants.
  Select all = every matching row on screen (as today) plus all their
  descendants.
- **Retry** (`undoRetryBulk`, the keep-failed selection after a run) does
  **not** expand: it selects exactly the failed/cancelled keys.
- A parent row stays **checked** (never indeterminate) when some of its
  descendants are unchecked: the person selected it.
- Expansion is done by the caller (Sidebar) with a pure helper; reducers stay
  free of entries: `keyToggled` takes `{ key, subtree }` (subtree = the
  descendant keys) — when `key` is selected it removes key + subtree, else adds
  key + subtree (no duplicates, existing order kept, new keys appended in tree
  order); anchor = key. `selectionStarted`, `rangeSelected`, `allSelected`
  keep their `readonly string[]` payloads; callers pass expanded lists.
- New descendants that appear in a later refresh are **not** added (the
  selection is what the person saw when they clicked).

### R2. What stays selected when rows leave the screen

A selected key is **kept** when its row is on screen, **or** when one of its
ancestors is selected and itself kept (recursively). Every other selected key
is dropped, as today. So: a hidden child selected through its parent stays
selected with Show hidden off; a child filtered out or collapsed stays; an
agent that was selected on its own and then filtered out is dropped (old
behaviour); a hidden child whose selected parent is filtered out is dropped
with it. `fetchEntries.fulfilled` still drops keys that are no longer listed.
Implement as a pure helper `retainedKeys(entries, keys, visibleKeys)`; the
Sidebar effect dispatches `selectionPruned(retained)` (the reducer keeps its
"keep only these keys; same state when nothing changes" contract).

### R3. Showing what is selected

- Count: `{N} selected` as today; when M > 0 selected keys are not on screen:
  `{N} selected ({M} not shown)`.
- **Not-shown panel**: in the bulk bar, when N > 0, a `Disclosure`
  (`docs/ui/disclosure.md`, not a modal) titled `Selected agents` with count
  N, collapsed by default. It lists every selected agent in tree order: a
  checkbox (checked) whose accessible name is the agent's name; muted
  `under {parent name}` when it has a parent; muted `not shown` when its row is
  not on screen. Unchecking applies R1 (removes it and its descendants). Each
  item is at least 44px tall on phone (`--tap-target` or the tokens the bar
  already uses); the list scrolls inside the bar's max height.
- **Row hint**: a checked row with m ≥ 1 descendants shows muted text:
  k = m → `{m} children selected` (`1 child selected`); k < m → `{k} of {m}
  children selected`. "children" counts all descendants (documented). The
  same text is part of the row checkbox's accessible description, so a
  screen reader says e.g. "Select fix-login, checkbox, checked, 3 children
  selected".

### R4. Resume order: children first

- The resume plan's items are the selected, eligible agents in **post-order
  of the tree order**: every selected descendant before its selected
  ancestor, deepest first; siblings keep tree order; unrelated roots keep tree
  order. Ineligible ones are skipped with their reason, as today (a skipped
  child doesn't block its parent).
- Run one at a time, continue past failures (a failed child doesn't stop
  its parent). The run's items are in plan order; Retry re-plans the failed
  and cancelled keys with the same rule.
- Summary: when a child failed and its selected ancestor in the same run
  was then resumed, the toast detail gets one line per such child:
  `{child} failed before its parent {parent} was resumed`.
- Progress: the bar shows `Resuming… {settled} of {n}` as today plus the
  current item: `Resuming… 2 of 5 · {name}`; rows keep their per-row status.

### R5. Remove with a partly deselected subtree

Let S = the selected keys (eligible or not). For each selected, **eligible**
agent X, top-down in tree order:

1. If X has a selected, eligible ancestor A whose plan item has
   `keepChildren: false`, X is **covered** by the top-most such A (removed
   with it), as today — whatever X's own eligibility (it is not also listed
   as skipped).
2. Else X is a plan item. `keepChildren = false` when **every descendant of X
   is in S** (today's behaviour: `included` = all descendants); else
   `keepChildren = true`.
3. For a `keepChildren: true` item: `included` = X's descendants that the
   controller sweeps anyway (`sweptWithRemoval` over X's **unselected**
   descendants: cross-environment children can't be kept, ADR 0082 — listed
   as today's single dialog does); `kept` = X's direct children that are not
   planned items, not covered, and not swept (they become top-level agents;
   their own subtrees stay under them). Grandchildren are never reparented:
   `ws rm --keep-children` only makes the **direct** children top-level
   (`internal/lifetime/tree.go` `removeKeepingChildren`, `docs/tools/ws-rm.md`).
4. `dependsOn` = the keys of every plan item that is a descendant of X. The
   plan's items are in post-order (deepest first).

Running: still at most 3 removes at once, but an item **starts only after
every item in its `dependsOn` has settled** (done, failed or cancelled); among
ready items, plan order. A failed descendant does not stop its parent: the
parent is still removed with `keepChildren: true`, so the failed child stays
as a top-level agent; the toast detail adds
`{child} could not be removed and is now a top-level agent` when its parent
was removed. Stop cancels every queued item as today. Retry reopens the
confirmation with the failed and cancelled keys (planned again with R5, so
the order and `keepChildren` follow the same rule; note a parent already
removed is no longer listed, so its kept children are simply top-level).
`removeEntry(workspaceId, sessionId, keepChildren, environment)` gets the
item's `keepChildren`.

Confirmation (`BulkRemoveDialog`): lists every agent that goes (items, their
`included`, covered ones) as today, then, when any item has `kept` children,
a line per such item: `Kept as top-level: {names, comma separated}`
(under that item) and the summary sentence
`{n} unselected children are kept and become top-level agents.` (singular:
`1 unselected child is kept and becomes a top-level agent.`). The confirm
button count is the number of agents that go.

## T11. Selection, plans and the dependency-ordered runner (logic only)

- Depends on: — · Size: normal · Parallel with: T13a
- Branch `feat/bulk-agent-actions-t11`.
- Files: `selection.ts`, `selectionSlice.ts`, `bulk.ts`, `bulkSlice.ts` and
  their tests (all under `desktop/src/features/agents/`). No component
  changes (T12 wires them; keep every existing export working so the app
  still typechecks and the current UI tests pass).
- Add to `selection.ts` (pure): `treeOrder(entries): string[]`,
  `subtreeKeys(entries, key): string[]` (descendant keys, tree order),
  `withDescendants(entries, keys): string[]` (keys + their descendants, no
  duplicates, tree order), `retainedKeys(entries, keys, visibleKeys)` (R2).
  `planBulk` implements R4 and R5; `PlannedItem` gains
  `keepChildren: boolean`, `kept: readonly Entry[]`,
  `dependsOn: readonly string[]` (resume: `[]`; it is serial). Its key list
  argument is now ordered by `treeOrder` by the caller; `planBulk` must not
  depend on the caller's order for R4/R5 (it orders by tree itself).
- `selectionSlice.ts`: `keyToggled({ key, subtree })` (R1).
- `bulk.ts`: `BulkTask` gains optional `dependsOn?: readonly string[]`;
  `runBounded` starts a task only when all its deps (that are tasks in the
  list) have settled; limit unchanged; outcomes in task order; never
  rejects; no deadlock when a dep key is unknown (ignore it). `summarize`
  accepts the extra detail lines of R4/R5 (pass them in; keep its existing
  strings).
- `bulkSlice.ts`: `runBulk` passes `keepChildren` and `dependsOn`; adds the
  R4/R5 detail lines; `BulkItem` gains `keepChildren` and `kept` keys;
  `undoRetryBulk` keeps the R4 order for resume.
- Tests (each must fail when its guard is removed — mutate and report
  survivors): toggling a parent adds/removes the subtree incl. hidden;
  toggling a child leaves the parent; `retainedKeys` cases of R2 (hidden
  child kept, filtered-out lone agent dropped, child of a dropped parent
  dropped, grandchild through a kept chain); `withDescendants` for Select all;
  resume post-order (deep chain, siblings in tree order, two roots, a skipped
  middle node); remove: full subtree → one item `keepChildren:false` and
  covered children (never twice); partial → children first, parent
  `keepChildren:true`, `kept` lists the unselected direct child,
  grandchild under an unselected child removed on its own, swept
  cross-environment child in `included` not `kept`; `runBounded`: a parent
  never starts before its deps settle with concurrency 3 (use deferred
  promises and assert start order), a failed dep still lets the parent run,
  Stop cancels, unknown dep ignored; runBulk passes `keepChildren` to
  `removeEntry` and the detail lines; Retry keeps order.
- Verify: Node 22 prefix; `cd desktop && npm ci && npm run typecheck`;
  `npx vitest run --maxWorkers=2 --testTimeout=60000 src/features/agents`;
  then the full suite once.

## T12. UI: rows, bar, not-shown panel, confirmation, mock

- Depends on: T11 · Size: normal
- Branch `feat/bulk-agent-actions-t12` from the feature branch after T11.
- Sidebar: toggles/range/Select all/entering through `withDescendants` /
  `subtreeKeys` over **all entries** (R1); prune with `retainedKeys` (R2);
  plans over `treeOrder`-ordered selected keys (not only visible rows);
  count with `(M not shown)`.
- EntryRow: R3 row hint and accessible description. BulkBar: R3 panel and
  R4 progress text. BulkRemoveDialog: R5 confirmation lines.
- `desktop/test/tauri-mock.js`: make sure the default data has a parent
  with ≥ 2 visible children and 1 **hidden** child (and a grandchild if
  cheap), and that `resume_agent` / `remove_entry` calls are recorded in
  call order (e.g. `window.__mockCalls`) so a browser check can read the
  order. Keep every existing mock behaviour.
- Tests (RTL, by role and name): checking a parent checks visible children;
  the count says `(1 not shown)` with Show hidden off; the panel lists the
  hidden child with `not shown` and unchecking it drops it; row hint text and
  accessible description; Space/Enter/Esc unchanged; Select all includes a
  hidden descendant; confirmation shows `Kept as top-level: …`; progress
  text shows the current name. Mutate the guards and report survivors.
- Verify as T11, plus `npm run lint` if the repo has it.

## T13. Docs, living mockups, screenshots

**T13a (wave A, docs only):** ADR 0090 (still Proposed): rewrite the
**Children** paragraph and add a **Resume order** paragraph (R1–R5), say
decision 4 is reversed for descendants of a selected agent (and why: the
person asked for the subtree), update Consequences (bulk remove can now keep
children: partly deselected subtrees). `design.md`: the selection rules,
strings and orders of R1–R5. `docs/ui` pages that describe selection
(components.md, navigation.md, feedback.md, disclosure.md, checklist.md if it
lists selection checks), `desktop/README.md`, `docs/online.md` where they
describe bulk selection. **Mockups** (`docs/ui/mockups/agents.html`): add
screens `agents-select-children` (parent checked selects its children,
`{k} of {m} children selected` hint on a parent with one child unchecked),
`agents-select-not-shown` (count `(1 not shown)`, the `Selected agents`
panel open with a hidden child marked `not shown`),
`agents-bulk-remove-kept` (confirmation with `Kept as top-level: …`),
`agents-bulk-resume-order` (progress `Resuming… 2 of 4 · {name}` with the
children-first order visible on rows); add them to `index.html` and to
`EXTRA` in `shoot.mjs`, render with Playwright outside the repo
(constraints.md), update the counts in `docs/ui/mockups/README.md`, run
`node docs/ui/mockups/shoot.mjs --check` and `node docs/ui/contrast.mjs
--check`. Never edit `kit.css`/`kit.js`.

**T13b (wave C):** real app in Chromium (Vite + `desktop/test/tauri-mock.js`
+ `web-mock.js`, Playwright outside the repo), desktop 1280×800 and phone
390×844, light and dark: parent with visible and hidden children selected,
one child deselected, the not-shown panel, resume order read from the mock's
call log (children before parents), remove with a kept child (the
`remove_entry` calls: children first, parent with `keepChildren: true`).
Measure: no horizontal scroll, no overlaps (bar, toast, bottom nav), tap
targets ≥ 40px on phone, contrast of new text ≥ 4.5:1. Add/replace PNGs in
`docs/ui/screenshots/bulk-agent-actions/` for the changed screens
(`children-selected-*`, `not-shown-panel-*`, `remove-kept-*`,
`resume-order-*`), and list every PNG with what it shows in the report.
