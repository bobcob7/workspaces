# Repo scopes in the desktop wiki pane (#156)

Repo scopes (`repo:<host>/<owner>/<name>`) are a workspace checkout's `docs/wiki`. The hub resolves them only for a caller that has a workspace, and keeps refusing others with `not_in_workspace` (W8). The desktop asked as a person with no workspace, so the sidebar never listed them and agent-written pages (uncommitted, in the checkout) stayed invisible.

## Chosen design: a workspace selector

- The Go side already supports a person plus a workspace (`ws wiki ... --workspace`, Tauri `workspace` argument). No hub change: the guard stays, and `hub_test.go` now pins both sides (person with workspace reads uncommitted repo pages; person without gets no repo scope and `not_in_workspace`).
- `wiki.workspace` in `wikiSlice` is the workspace the pane reads as. Every wiki call (scopes, list, show, links, search, graph, check, put, move, remove) passes it.
- `WorkspacePicker` sits above the scope chips. Its options come from the Agents list (`liveWorkspaces`): local workspaces with at least one repo. "None" keeps today's view with no repo scopes.
- Switching workspace drops scopes, page lists, pages and links, because the same repo id in two workspaces is two checkouts with different pages. Answers that arrive for a workspace that is no longer chosen are ignored.
- Conversations link wiki pages with a chip that now carries its `workspaceId`; opening one switches the pane to that workspace, then selects the page.

## Why not group all workspaces at once

Listing every live workspace's repo scopes in one sidebar needs N scope reads per refresh, and the same scope name would repeat per workspace, so page ids and caches would need a workspace key everywhere. A selector keeps one workspace's data in state at a time and reuses the `--workspace` path unchanged. Grouping can be added later on top of the same state.

## Phone

The select is 40px tall under 720px wide and the page does not scroll sideways. Screenshots: `img/wiki-workspace-repo-scope-{desktop,phone}.png`.
