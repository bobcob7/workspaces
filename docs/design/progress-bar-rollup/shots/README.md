# progress-bar-rollup screenshots

Taken 2026-12-06 with Playwright (chromium-headless-shell) against the Vite dev
server and `desktop/test/tauri-mock.js`, which this branch extends with four
root agents (`bar-zero`, `bar-partial`, `bar-full`, `bar-failed`). File names:
`progress-<state>-<theme>-<width>.png`, theme `light|dark`, width `1280|390`.

| State | What it shows |
| --- | --- |
| `list-all` | Agents list: every row with its bar and caption (0/N, partial, full, failed, tree children) |
| `rows-states` | Same list after typing "bar-" in the search box (the mock does not filter, so it matches `list-all`) |
| `zero`, `partial`, `full`, `failed` | Detail view of the 0/4, 2/4, 4/4 and failed (FAIL verdict, danger fill) root: the `RootProgress` bar |
| `rollup-detail` | Orchestrator `fix-login`: 7 of 16 steps, "Includes 4 steps from removed agents", Forget |
| `children-card` | The same, with the "Started from this workspace" `ChildrenCard` expanded |
| `repos-pane` | Repos, `buff-bear`, Workspaces tab: `EntryRow` bars |
