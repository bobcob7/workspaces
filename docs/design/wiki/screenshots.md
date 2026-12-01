# Wiki: desktop screenshots and layout checks (after state, third pass)

Taken with Playwright 1.65.1 (chromium-headless-shell) against Vite (port 1431), Node 24.12.0, on commit d38a3a9, using the committed mock `desktop/test/tauri-mock.js`. Desktop is 1280x800, phone is 390x844. Files are in `img/` as `wiki-<view>-<desktop|phone>.png`. No product code or committed mock was changed. No unhandled `invoke` command was logged.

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

All shots were retaken (same names, overwritten). Everything asked for was captured. Limits: the conversations panel and the unreachable state rely on the in-browser patches above because the committed mock lacks them.

## Findings: all first- and second-pass items, third pass (commit d38a3a9)

Measured with `getBoundingClientRect` / `getComputedStyle` in the browser.

| # | Finding (pass) | Status now | Measured |
| --- | --- | --- | --- |
| 1 | Phone: Search/Graph/Check/New page did nothing visible (1st); once open, top bar showed only Back so views were unreachable from the detail pane (2nd) | **Fixed** | Phone detail pane shows the "New page / Search / Graph / Check" switcher under Back (`wiki-graph-phone`, `wiki-search-phone`, `wiki-check-phone`) |
| 2 | Mermaid scaled to full width (358x885 at 390, 876x2165 at 1280) | **Fixed** | img 112x278 at both widths; frame `overflow-x:auto`, 358 wide at 390 and 876 at 1280; page `scrollWidth` 390 |
| 3 | Graph too small on phone (labels 6px, nodes 7px) (1st); nodes on the viewBox edge, 10 of 10 cut in half (2nd) | **Fixed** | SVG 800x600 in a 358x602 scroller (`scrollW` 800); nodes 59-109 x 40; straddling the container edge 0 of 10 at phone and desktop; at phone's first scroll position 4 of 10 are visible and 6 fully outside (reachable by panning); desktop 0 outside |
| 4 | Tree toggle 22x40, folder 28x40 | **Fixed** | Phone: toggle 40x40, folder `inventory` 71x40, page rows 313x40 |
| 5 | Editor preview showed `[[runbooks/rollback]]` literally | **Fixed** | Preview shows "Rollback" as a link |
| 6a | Search snippets showed raw Markdown (`deploy]].`, `[Go testing](wiki:...)`, `flowchart TD Build -->`) | **Fixed** | 0 of 4 result snippets contain `]]`, `](`, `-->`, `[[`, a leading `#` or a code fence |
| 6b | Check/Backlinks link rows ragged | **Partly fixed** | Button boxes share one left edge (Check 16px phone, 388 desktop; Backlinks 32 / 404). The label inside is still centred in a minimum-width button: Backlinks text starts at 37, 37, 46 (phone) and 409, 409, 418 (desktop), so "Hosts" is 9px right of the others. Check text starts at 21-23, but Hosts 30 and Ideas 31 (phone); 393-395, but Hosts 402 and Ideas 403 (desktop). Spread was about 25px in pass 2, now 9-10px |
| 7a | Desktop: backlinks drew over the status bar | **Fixed** | Last backlink bottom y=756, status bar top y=772 at 1280x800 |
| 7b | Desktop: tag pills larger than the scope chip | **Partly fixed** | Heights equal: scope chip 81x24, tag pill 44x24 at 1280; 81x40 and 44x40 at 390. Font still differs: tag pill 16px, scope chip and path 12px |
| 8 | `pageerror` `unregisterListener` on load | **Not fixed** (not wiki code) | `Cannot read properties of undefined (reading 'unregisterListener')`, once per page load; no visible effect |
| 9 | Inline wikilink tap target (found in pass 2) | **Not fixed** | `a[Rollback]` 61x17 in the page body, Backlinks/Conversations/dialog shots and the editor preview |

## Checks at 390px

Method: `getBoundingClientRect` and `getComputedStyle` in the real browser for every visible button, link, tab, input, select, textarea and summary in every phone shot; graph nodes measured against their scroller.

- No horizontal scroll: PASS on all 23 phone views (`documentElement.scrollWidth` 390 in all).
- No clipped or overlapping inputs: PASS in every phone view, including the dialogs.
- Tap targets (>= 40px high and wide), wiki views. Only offender: inline wikilink `a[Rollback]` 61x17 (finding 9). `input.MuiSelect-nativeInput` (358x21, Scope/Sort selects) is MUI's hidden input, not a tap target; the visible selects pass. Everything else passes: tree toggle/folder/page rows, scope chips (40 high), view buttons, Edit/Preview tabs, page actions, graph nodes (40 high), zoom buttons, search chips and Sort, check links, dialog buttons, the Project name input.
- Conversation and project views (not wiki code, same shots): inline artifact links 15-18px high (widths 60-173), the tool-output `summary` row 370x24, the Message `textarea` 292x23.
- Mermaid: img 112x278 inside a frame with `overflow-x: auto` (358 wide at 390px); does not overflow the page.
- Graph at phone width: scrolls inside its own container; labels 11px; no node straddles the edge.
- Conversations panel at phone: "Open" buttons pass; the removed workspace's "Open" is disabled.
- `wiki-conversation-links-expanded-phone` shows the wiki page opened by tapping a chip in the strip (the mock has only two pages, so there is no "+N more" to expand).

## Reproduce

```
cd desktop && npm ci && npx vite --port 1431 --strictPort
# playwright 1.65.1 outside the repo; page.addInitScript({ path: "desktop/test/tauri-mock.js" })
```
No tests were added in this pass (screenshots only), so there is nothing to mutate. No unhandled `invoke` command was logged.

## Workspace picker (#156)

`wiki-workspace-repo-scope-desktop.png` (1280x800) and `wiki-workspace-repo-scope-phone.png` (390x844) show a workspace chosen in the picker with its repo scope listed. Playwright 1.65.1, Node 24.12.0, Vite port 1431, the committed mock (its `wiki_scopes` now lists the repo scope only when a workspace is passed). Measured on the phone: select 40px tall, scope chips 40px, `scrollWidth` 390 of 390.
