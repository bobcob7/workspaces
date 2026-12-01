# Wiki: desktop screenshots and layout checks (after state, second pass)

Taken with Playwright 1.65.1 (chromium-headless-shell) against Vite (port 1431, because 1420 was held by another workspace), on commit a101a3c, using the committed mock `desktop/test/tauri-mock.js`. Desktop is 1280x800, phone is 390x844. Files are in `img/` as `wiki-<view>-<desktop|phone>.png`. No product code or committed mock was changed. No unhandled `invoke` command was logged.

Two views needed in-browser patches of the mock's handlers (done in the test script, not committed): `wiki_show` was patched to return two conversations (the committed mock returns `conversations: []`), and `wiki_scopes`/`wiki_list` were patched to report global as `unreachable` with a warning (the committed mock only has `stale`). The conflict dialog uses the mock's own `window.__wikiMock.conflictNext()`; move and delete dialogs need no mock support.

## Shots

| View | Files |
| --- | --- |
| Tree per scope (repo, project, local, global with `stale` chip) | `wiki-tree-repo-*`, `wiki-tree-project-*`, `wiki-tree-local-*`, `wiki-tree-global-*` |
| Global offline (chip `unreachable`, warning banner, cached tree) - new | `wiki-tree-global-offline-*` |
| Page with Markdown and Mermaid ("Deploy runbook") | `wiki-page-*` |
| Backlinks panel (3 backlinks) | `wiki-backlinks-*` |
| Conversations panel on a page (read; read+cite, removed) - new | `wiki-conversations-*` |
| Move dialog, delete dialog - new | `wiki-move-dialog-*`, `wiki-delete-dialog-*` |
| Editor with live preview | `wiki-editor-desktop`, `wiki-editor-phone` (Edit tab), `wiki-editor-preview-phone` (Preview tab) |
| Editor conflict dialog (Reload / Overwrite) - new | `wiki-conflict-dialog-*` |
| New page | `wiki-new-page-*` |
| Page graph and whole-wiki graph | `wiki-graph-page-*`, `wiki-graph-*` |
| Check (broken, orphans) | `wiki-check-*` |
| Search ("deploy") and with a scope filter | `wiki-search-*`, `wiki-search-filtered-*` |
| Project tagging (tag, then the "Wiki project" dialog) | `wiki-project-tag-*`, `wiki-project-tag-edit-*` |
| Conversation links (pages read/cited strip) | `wiki-conversation-links-*`, `wiki-conversation-links-expanded-phone` |

Everything asked for was captured. Limits: the conversations panel and the unreachable state rely on the in-browser patches above because the committed mock lacks them.

## Fixed since first pass

| # | First-pass finding | Now |
| --- | --- | --- |
| 1 | Phone: Search, Graph, Check, New page did nothing visible | **Fixed for opening.** On the list pane all four buttons are visible, and each now switches to the detail pane (phone shots of graph, check, search and new page show those views, not the tree). **Still present:** once a view is open, the top bar shows only Back, so the four actions are not reachable from the detail pane (only the page's own Graph action is visible there); the user must go Back to switch views. |
| 2 | Mermaid scaled to full column width (358x885 at 390px, 876x2165 at 1280px) | **Fixed.** The img is now 112x278 at both widths, inside a frame with `overflow-x: auto` (358 wide at 390px, 876 at 1280px). No page overflow. Minor: the 61x150 natural SVG is still upscaled about 1.8x. |
| 3 | Graph too small on phone (labels about 6px, nodes 7px high) | **Size fixed, layout still wrong.** The SVG now renders at 800x600 inside a scroller (`overflow: auto`, 356x600 at phone; `scrollWidth` 800 > 356), labels are 11px and node targets are 40px high (widths 59-110). **Still present:** nodes are placed on the viewBox edge with no padding, so at the initial scroll position 10 of 10 nodes at phone (7 of 10 at desktop: Architecture, Data flow, Release, Hosts, Ideas, Glossary, Go testing) cross the container edge and are cut in half (`wiki-graph-desktop.png`, `wiki-graph-phone.png`). Phone panning works, but the first view shows only a corner. |
| 4 | Tree toggle 22x40 and folder 28x40 below 40px wide | **Fixed.** At 390px: toggle 40x40, folder `inventory` 71x40, page rows 313-343x40. No tree offenders in the audit. (Desktop rows are 28px high, which is not subject to the phone rule.) |
| 5 | Editor preview showed `[[runbooks/rollback]]` as literal text | **Fixed.** `wiki-editor-preview-phone.png` shows "Rollback" as a link, matching the page view. |
| 6 | Check/Backlinks link rows ragged; search snippets show raw Markdown | **Still present.** Check at 390px: the page-name button left edges are at about x=21 (Architecture, Rollback, Runbooks, Glossary), 24 (Release, Hosts), 30-32 (Hosts, Ideas); Backlinks: Runbooks and Rollback start at 37, Hosts at 46. Snippets still show fragments such as `deploy]].`, `[Go testing](wiki:global/go/testing)` and `flowchart TD Build -->`. |
| 7 | Desktop: tag pills larger than scope chip | **Still present.** Scope chip 81x24, tag pill 44x30 at 1280px (40 high both at 390px). The page's last backlink row (Hosts) draws over the status bar text ("Open Stats") at 1280x800: backlinks bottom y=812 vs status bar top y=772. |
| 8 | `pageerror` `unregisterListener` on load | **Still present** (not wiki-specific): `Cannot read properties of undefined (reading 'unregisterListener')`, 3 times per desktop session and 3 per phone session. No visible effect. |

## Checks at 390px

Method: `getBoundingClientRect` and `getComputedStyle` in the real browser for every visible button, link, tab, input, select, textarea, summary and graph node, in every phone shot.

- No horizontal scroll: PASS on every one of the 23 phone views (`documentElement.scrollWidth` is 390 in all).
- No clipped or overlapping inputs: PASS (no inputs overlap, none outside the viewport, none with content wider than the box) in every phone view, including the dialogs.
- Tap targets (>= 40px high and wide), wiki views. Offenders:
  - Inline wikilink `a[Rollback]` in the page body (and Backlinks, Conversations, Move/Delete dialog shots and the editor preview): 61x17 (inline text link, height 17).
  - `input.MuiSelect-nativeInput` 358x21 in New page and Search: this is MUI's hidden input behind the Scope and Sort selects, not a tap target; the visible selects pass.
  - Everything else passes: tree toggle/folder/page rows, scope chips (40 high), top-bar actions, Edit/Preview tabs, page actions, graph nodes (40 high), zoom buttons, search chips and Sort, check links, dialog buttons, the Project name input.
- Conversation and project views (not wiki code, same shots): inline artifact links 15-18px high (widths 60-173), the tool-output `summary` row 370x24, the Message `textarea` 292x23 (its field is taller). The wiki chips and "Edit project" pass.
- Mermaid: the `img` is inside a frame with `overflow-x: auto` (358 wide at 390px) and does not overflow the page.
- Graph at phone width: scrolls inside its own container (see finding 3); labels 11px; node edge clipping remains.
- Conversations panel at phone: "Open" buttons pass; the entry for a removed workspace shows a disabled "Open".

## Reproduce

```
cd desktop && npm ci && npx vite --port 1431 --strictPort
# playwright 1.65.1 outside the repo; page.addInitScript({ path: "desktop/test/tauri-mock.js" })
```
No tests were added in this pass (screenshots only), so there is nothing to mutate.
