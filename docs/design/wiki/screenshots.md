# Wiki: desktop screenshots and layout checks

Taken with Playwright 1.65.1 (chromium-headless-shell) against `npx vite --port 1420`, using the committed mock `desktop/test/tauri-mock.js`. Desktop is 1280x800, phone is 390x844. Files are in `img/` as `wiki-<view>-<desktop|phone>.png`. No product code was changed. The mock handled every command the app called (no unhandled `invoke` was logged).

## Shots

| View | Files |
| --- | --- |
| Tree per scope (repo, project, local, global with `stale` label) | `wiki-tree-repo-*`, `wiki-tree-project-*`, `wiki-tree-local-*`, `wiki-tree-global-*` |
| Page with Markdown and Mermaid ("Deploy runbook") | `wiki-page-*` |
| Backlinks panel (3 backlinks) | `wiki-backlinks-*` |
| Editor with live preview | `wiki-editor-desktop`, `wiki-editor-phone` (Edit tab), `wiki-editor-preview-phone` (Preview tab) |
| New page | `wiki-new-page-*` |
| Page graph and whole-wiki graph | `wiki-graph-page-*`, `wiki-graph-*` |
| Check (broken, orphans) | `wiki-check-*` |
| Search ("deploy") and with a scope filter | `wiki-search-*`, `wiki-search-filtered-*` |
| Project tagging (tag, then the "Wiki project" dialog) | `wiki-project-tag-*`, `wiki-project-tag-edit-*` |
| Conversation links (pages read/cited strip) | `wiki-conversation-links-*`, `wiki-conversation-links-expanded-phone` |

Not captured: the "Conversations" panel on a page (the mock's `wiki_show` returns `conversations: []`); the global offline state beyond the `stale` chip and tree (the mock has no unreachable-sync state); the editor conflict dialog; move and delete dialogs.

## Checks at 390px

Method: `getBoundingClientRect` and `getComputedStyle` in the browser for every visible button, link, tab, input, select, textarea and tree row.

- No horizontal scroll: PASS on every phone view (`documentElement.scrollWidth` is 390 in all 17 phone shots). No element extends past the viewport outside a clipping scroller.
- No clipped or overlapping inputs: PASS (none overlap, none extend past the viewport, no input content wider than its box).
- Tap targets (>= 40px high and wide), wiki views. Offenders:
  - Tree: expand toggle `button._toggle` is 22x40 (repo "Toggle architecture", project "Toggle runbooks"): width 22. Folder row `button._folder` "go" in the global tree is 28x40: width 28.
  - Page and backlinks: inline wikilink `a[Rollback]` in the body is 61x17 (inline text link, height 17).
  - Graph (page and whole): all 10 node groups `g[...]` are 7px high and 21-44px wide (nodes drawn at about 0.45 scale); page graph also `select[Depth]` 29x40: width 29.
  - Everything else passes at 40px or more: rail items 44x40, top-bar actions, Edit/Preview tabs, page actions, search chips and Sort, check links, and the new-page fields.
- Tap targets, conversation and project views: wiki chips "Deploy runbook" 106x40 and "Rollback" 68x40 pass. "Edit project" and the project dialog pass (the Project name input is 260x38, 2px short of 40). Offenders outside the wiki code but in the same shots: inline artifact links 15-18px high, the `summary` row of tool output 370x24, and the Message textarea 292x23 (its field is taller).
- Mermaid: the diagram is an `<img>` (data URI SVG) with `max-width:100%`. It does not overflow the page and has no scroller of its own (`overflow-x: visible`). The problem is the opposite: the SVG has no intrinsic size (natural 61x150), so it is upscaled to fill the column: 358x885 at 390px and 876x2165 at 1280px. A 3-node diagram takes more than a screen and the text is enormous.
- Graph at phone width: the 800x600 viewBox is shrunk to 358x269, so node labels are about 6px and nodes sit on the edges (some are cut off by the frame). It is not usable by touch at that size; Zoom in/out/Reset buttons exist.

## Findings (for the orchestrator)

1. **Phone: Search, Graph, Check and New page do nothing visible.** `wikiModeChosen` (and the Wiki list actions) never set `ui.narrowPane = "detail"`; `uiSlice` only does that for page selection and `wiki/wikiLinkOpened`. On a phone the top bar buttons are on the list pane, so tapping them changes `wiki.mode` but the list stays on screen (see the first run: the "graph" and "new page" phone shots showed the tree). The phone shots of those views were taken by setting `data-narrow-pane="detail"` on the two elements after the click; that is a test workaround, not a fix. Fix: make `wikiModeChosen` (new, search, graph, check) and `wikiPageGraphChosen` set `narrowPane` to `"detail"` in `uiSlice` extraReducers, as `wiki/wikiLinkOpened` does. The top bar actions are also unreachable from the detail pane (only Back shows), so after a mode is open the user must go Back to switch.
2. **Mermaid diagram scales up to the full column width** (see above). Give the SVG an explicit width/height from its viewBox (or `max-width` in px, `width: auto`) and wrap the img in an `overflow-x: auto` container so the diagram keeps natural size and scrolls inside its own box.
3. **Graph is too small on phone** (labels about 6px, nodes 7px high). Needs a larger minimum scale with pan/scroll in its own container, or a list fallback on phones.
4. **Tree toggle and folder rows are narrower than 40px** (22x40, 28x40).
5. **Editor preview on phone shows `[[runbooks/rollback]]` as literal text** while the page view renders it as a link ("Rollback"). The preview has no `outgoing` links, so wikilinks are not resolved there.
6. Cosmetic: in Check and Backlinks the page-name link buttons are centred in different widths, so the left edges of the rows are ragged (see `wiki-check-phone.png`, `wiki-backlinks-phone.png`). Search snippets show raw Markdown (`[[...]]`, fences).
7. Desktop only: the page header's tags are larger pills than the scope chip (visual size mismatch in `wiki-page-desktop.png`); the mock page "Attach" button in the agent view overlaps the bottom edge at 1280x800 (not wiki code).
8. `pageerror` seen once on load: `Cannot read properties of undefined (reading 'unregisterListener')` (the mock's `plugin:event|unlisten` path); no effect on the views.

## Reproduce

```
cd desktop && npm ci && npx vite --port 1420
# playwright 1.65.1 outside the repo; page.addInitScript({ path: "desktop/test/tauri-mock.js" })
```
