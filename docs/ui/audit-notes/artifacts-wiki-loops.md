# Audit D: features/artifacts, features/wiki, features/loops

All paths relative to `desktop/src`. Every non-test .tsx and .module.css in the three folders was read. Slice .ts files were read only for notices and errors. `A/`, `W/`, `L/` below abbreviate `features/artifacts/`, `features/wiki/`, `features/loops/`.

Global facts: the three sections mount through App.tsx:132-134 as `{actions, list, pane}` triples (top-bar actions, sidebar list, detail pane). None of the three folders contains an `isWeb()`, `isTauri()`, platform or transport check (grep returned nothing). The only web/desktop-relevant call is `api.openExternal` (A/MarkdownViewer.tsx:38, W/WikiMarkdown.tsx:45). The three folders contain no `transition`, `animation`, `@keyframes` or `prefers-reduced-motion`, no `outline: none`, and no `@mui/icons-material` import. No hard-coded colours except the fallbacks listed in section 4.

---
## 1. Inventory

### 1.1 Screens / panes / lists / cards

#### Artifacts
| Name | File:line | Kind | Trigger | Dismiss |
|---|---|---|---|---|
| ArtifactsList (sidebar) | A/ArtifactsList.tsx:62 | list with kind chips, search input, drop zone, upload progress rows | section "artifacts" selected; polls `loadArtifacts` every 10 s (:17, :77) | n/a |
| Kind filter chips | A/ArtifactsList.tsx:116-128 | hand-rolled `<button aria-pressed>` group labelled "Kind": All, Images, Documents, Text | click | n/a |
| Search input | A/ArtifactsList.tsx:129-136 | native `<input type="search">` placeholder "Search…" | typing | n/a |
| Artifact row | A/ArtifactsList.tsx:157-166 | `<button>` with name, meta line, creator line | click selects (`artifactSelected`) | n/a |
| Drop zone overlay | A/ArtifactsList.tsx:138 | inline block "Drop files here, or paste an image" | file drag over the list (:106) | drag leave or drop (:108-113) |
| ArtifactsPane | A/ArtifactsPane.tsx:267 | `<section role="region" aria-label="Artifact">` | selected artifact | n/a |
| ArtifactDetail | A/ArtifactsPane.tsx:155 | header (title, file name, actions, revision select, thread counts), viewer, thread margin | selection, remounted per id (:271 key) | n/a |
| Header meta: title + file | A/ArtifactsPane.tsx:193-196 | h2 plus muted file name | n/a | n/a |
| ConversationsSection | A/ConversationsSection.tsx:62 | native `<details>`, "Conversations (n)", open when 5 or fewer rows (:67, :9) | artifact has conversations | toggle summary |
| Conversation row | A/ConversationsSection.tsx:21-54 | li with link button or plain name, env tag, action chips, "workspace removed", age | click name to open the agent conversation (:26-32) | n/a |
| ArtifactBody (markdown) | A/ArtifactsPane.tsx:105-127 | 2-column grid: MarkdownViewer plus `<aside>` margin (300px) | markdown artifact | n/a |
| ArtifactBody (image/text) | A/ArtifactsPane.tsx:129-147 | ImageViewer or TextViewer, then whole-comment button, ThreadList | non-markdown | n/a |
| MarkdownViewer | A/MarkdownViewer.tsx:118 | `<article aria-label="Document" tabIndex=-1>` rendered with react-markdown, highlights, focus outline | n/a | n/a |
| ImageViewer | A/ImageViewer.tsx:22 | `<figure>` with Fit / 100% buttons, `<img>`, figcaption | image artifact | n/a |
| TextViewer | A/TextViewer.tsx:9 | `<pre>` | text artifact | n/a |
| ThreadList | A/ThreadList.tsx:151 | open threads list, "Detached (n)" section (:178), "Resolved (n)" native `<details>` collapsed (:185) | n/a | toggle |
| ThreadItem | A/ThreadList.tsx:49 | li card: headline button, comments, reply form, Resolve/Reopen | n/a | n/a |
| Thread margin (aside) | A/ArtifactsPane.tsx:119 | holds wholeComment button plus ThreadList | n/a | n/a |
| AttachmentBar | A/AttachButton.tsx:73 | Attach button, "Uploading…" status, reference chips. Used outside these folders (prompt composer) | n/a | n/a |
| AttachmentChips | A/AttachButton.tsx:38 | hand-rolled chips with a "✕" remove button | n/a | click ✕ |
| ArtifactRef | A/ArtifactRef.tsx:89 | inline link, dotted underline; `unresolved` = dashed grey | rendered in comments and conversation text via LinkedText | n/a |
| LinkedText | A/LinkedText.tsx:34 | text with ArtifactRef and WikiRef pieces | n/a | n/a |

#### Wiki
| Name | File:line | Kind | Trigger | Dismiss |
|---|---|---|---|---|
| WikiList (sidebar) | W/WikiList.tsx:24 | WorkspacePicker, scope chips, WikiTree | section "wiki" | n/a |
| WorkspacePicker | W/WorkspacePicker.tsx:14 | native `<select>` labelled "Workspace", first option "None (no repo scopes)" (:27) | n/a | n/a |
| Scope chips | W/WikiList.tsx:41-63 | hand-rolled `<button aria-pressed>` with glyph icon (◆ ▣ ⌂ ◎, :16-21), name, kind label, status text if not "ok" | click `wikiScopeChosen` | n/a |
| WikiTree | W/WikiTree.tsx:69 | `<nav aria-label="Pages">` collapsible tree, ▾/▸ toggle (:29), folder or page buttons | click | n/a |
| WikiPane | W/WikiPane.tsx:39 | switch by `wiki.mode`: new, graph, check, search, read, edit | n/a | n/a |
| ModeSwitcher | W/WikiPane.tsx:18 | `<nav aria-label="Wiki views">` of MUI Buttons, `display:none` above 720px (W/WikiPane.module.css:9) | phone only | n/a |
| Page view | W/WikiPageView.tsx:22 | `<article>` header (title, scope pill, path, "Updated …", "stale" pill, tag pills), actions Edit, Graph, Move, Delete, markdown, backlinks, conversations | page selected | n/a |
| WikiEditor | W/WikiEditor.tsx:101 | form of Title, (new only: Path, Scope select), Tags, Body, live preview (300 ms debounce, :10), Cancel and Save | mode edit or new | Cancel (`window.confirm` if dirty, :171) |
| Editor phone tabs | W/WikiEditor.tsx:198-207 | Edit / Preview MUI Buttons with `aria-pressed`, shown by `useMediaQuery("(max-width: 720px)")` (:11, :106) | phone | n/a |
| WikiSearch | W/WikiSearch.tsx:165 | query field, Search button, Syntax button, scope chips, Sort select, results list with highlighted snippets | mode search | n/a |
| Search result row | W/WikiSearch.tsx:232-237 | `<button>` card: title, scope, path, snippet | click opens page | n/a |
| WikiGraph | W/WikiGraph.tsx:34 | SVG graph 800x600 viewBox, nodes as `<g role=button tabIndex=0>`, Depth select (1-3), Zoom in / Zoom out / Reset zoom, truncated note | mode graph | n/a |
| WikiCheck | W/WikiCheck.tsx:34 | two sections "Broken links" and "Orphans", each row has a page button | mode check | n/a |
| BacklinksPanel | W/BacklinksPanel.tsx:24 | h2 "Backlinks", grouped by scope, plus "Broken links" subsection | under page | n/a |
| WikiConversations | W/WikiConversations.tsx:13 | h2 "Conversations" list with name, actions, "Open" button | page has conversations | n/a |
| ConversationWiki strip | W/ConversationWiki.tsx:22 | `<nav>` "Wiki pages in this conversation" with chip buttons; 8 chips, 2 on phone (:12-13), "+n more" button; polls every 15 s (:9). Used in the agent conversation view | n/a | n/a |
| ProjectTag | W/ProjectTag.tsx:25 | MUI Chip ("No project" or "Project: name (source)") plus "Edit project" button; used in an agent view | n/a | n/a |
| WikiMarkdown | W/WikiMarkdown.tsx:80 | react-markdown; wiki links in-app, others via `api.openExternal`; images replaced by text `[image: alt](src)` (:61) | n/a | n/a |
| MermaidDiagram | W/MermaidDiagram.tsx:45 | lazy-loaded mermaid, rendered as `<img>` from a data URI (alt "Diagram"); falls back to source `<pre>` if over 50 000 chars or on failure | code fence `mermaid` | n/a |
| WikiRef | W/WikiRef.tsx:12 | mono chip button for `@wiki:` references, `title={reference}` | click `openReference` | n/a |

#### Loops
| Name | File:line | Kind | Trigger | Dismiss |
|---|---|---|---|---|
| LoopsList (sidebar) | L/LoopsList.tsx:15 | list; polls `fetchLoops` every 10 s (:10, :28); EnvFilter when more than one group (:42); per-environment error lines (:43-47) | section "loops" | n/a |
| LoopGroup | L/LoopGroup.tsx:24 | per-environment section with h2 heading "● env" / "○ env", offline notes, `<ul>` of loop buttons (name, "every X", "· Paused", "next …") | n/a | n/a |
| LoopsPane | L/LoopsPane.tsx:263 | creating, editing, detail, or empty | n/a | n/a |
| LoopDetail | L/LoopsPane.tsx:184 | header (h1 title, name, Paused/Active Chip, EnvBadge, stale badge, Edit/Pause/Run now/Delete) plus 8 cards | n/a | n/a |
| Cards | L/LoopsPane.tsx:71-181, L/Card.tsx:5 | Schedule, Prompt, Repos, Agent, Gate script, Variables, then Memory, History (or one "History and memory" fallback, :235) | n/a | n/a |
| LoopForm | L/LoopForm.tsx:67 | form with fieldsets Schedule, Prompt, Repos, Agent, Gate script, Variables; environment picker for new loops | New loop / Edit | Cancel |
| MemoryCard | L/MemoryCard.tsx:35 | toolbar (Add, Clear memory), table Key/Value/Updated/actions (becomes stacked rows on phone, L/MemoryCard.module.css:81-117), usage line "x of 256 KiB · n keys of 100" (:99) | n/a | n/a |
| HistoryCard | L/HistoryCard.tsx:58 | toolbar (Refresh, Clear history), run rows (10 per page, :16), pager Previous/Next | n/a | n/a |
| EmptyPane | L/LoopsPane.tsx:297-301 | "Select a loop, or add one." | no selection | n/a |

### 1.2 Dialogs
| Name | File:line | Kind | Trigger | Dismiss |
|---|---|---|---|---|
| Delete artifact | A/ArtifactsPane.tsx:248-261 | MUI Dialog (default size) "Delete {name}?" / "This removes the artifact with all its revisions and comments." Buttons Cancel, Delete (color=error, text variant). Label changes to "Deleting..." | header Delete | Cancel, backdrop and Esc (blocked while deleting, :248) |
| New-comment popover | A/CommentPopover.tsx:158-168 | CUSTOM `role="dialog"` `aria-label="New comment"`, `position: fixed`, z-index 1000. Anchored beside selection (max width 360) or docked bottom on phone or when the anchor is gone (A/CommentPopover.module.css:18-24). No backdrop, no focus trap | "Comment" floating button on a selection (A/MarkdownViewer.tsx:229-242) or "Comment on the whole artifact" | Escape (document keydown, :142-156), Cancel, Post. Focus returns to opener, anchor, or article (:134-140) |
| Delete page | W/DeletePageDialog.tsx:32 | MUI Dialog sm, "Delete page?" with body `"{title}" ({scope}/{path}) will be removed.`, inline Alert on error. Buttons Cancel, Delete (contained error) | page Delete | Cancel, backdrop, Esc (not blocked while deleting) |
| Move page | W/MovePageDialog.tsx:39 | MUI Dialog sm "Move page": New path field, Checkbox "Rewrite links to the old path", Alert on error. Buttons Cancel, Move | page Move | Cancel, backdrop, Esc |
| Wiki conflict | W/WikiEditor.tsx:85-98 | MUI Dialog "Changed since you opened it"; Buttons Reload, Overwrite (contained error). No `onClose`, so it is NOT dismissible by Esc or backdrop | save returns `wiki_conflict` (:142) | Reload or Overwrite only |
| Wiki project | W/ProjectTag.tsx:60-83 | MUI Dialog xs "Wiki project": freeSolo Autocomplete "Project name" (autoFocus), error `<p role=alert>`. Buttons Clear, Inherit, Set (contained). Closes only on success or backdrop or Esc | "Edit project" | backdrop, Esc, success |
| Search syntax | W/WikiSearch.tsx:146-159 | MUI Popover `aria-label="Search syntax"` with a table | "Syntax" button | click away, Esc |
| Delete loop | L/LoopsPane.tsx:240-257 | MUI Dialog "Delete loop {label}?" / "Its runs' workspaces stay." Buttons Cancel, Delete (color=error text) | header Delete | Cancel, backdrop, Esc |
| Confirm remote code | L/ConfirmRemoteCodeDialog.tsx:26-45 | MUI Dialog sm "Run code on {env}?", explanatory text, script `<pre>`. Buttons Cancel (`autoFocus`), "Run on {env}" (contained error) | save of a remote loop with a new or changed script, or newly `bypassPermissions` (L/LoopForm.tsx:112-116) | Cancel, backdrop, Esc |
| Run details | L/RunDialog.tsx:59-75 | MUI Dialog md "Run {seq} · {status}", details `<dl>`, "Report" or "Question" heading, markdown report. Close button | run row click | Close, backdrop, Esc |
| Memory add/edit | L/MemoryDialog.tsx:64-108 | MUI Dialog sm "Add memory" / "Edit {key}": Key (disabled when editing), Value (multiline), byte counter. Alerts for conflict (with Reload action) and error. Buttons Cancel, Save | Add or Edit | Cancel, backdrop, Esc |
| Clear history | L/HistoryCard.tsx:141-158 | MUI Dialog "Clear the history of {label}?" / "Saved reports are deleted too." Cancel, "Clear history" (error text) | toolbar | Cancel, backdrop, Esc |
| Clear memory | L/MemoryCard.tsx:111-128 | MUI Dialog "Clear the memory of {label}?" / "Every remembered key is deleted." Cancel, "Clear memory" | toolbar | same |
| Discard changes | W/WikiEditor.tsx:171 | NATIVE `window.confirm("Discard unsaved changes?")` | Cancel in editor when dirty | native |

### 1.3 Menus, popovers, tooltips, drawers, accordions
- MUI Menu / custom dropdown: NONE in these folders. MUI `MenuItem` is used only inside `TextField select`: W/WikiEditor.tsx:188 (Scope), W/WikiSearch.tsx:212 (Sort), L/AmountInput.tsx:45 (unit). Native `<select>` is used for Revision (A/ArtifactsPane.tsx:201), Workspace (W/WorkspacePicker.tsx:26), Depth (W/WikiGraph.tsx:62).
- MUI Popover: W/WikiSearch.tsx:146 only. The comment popover (A/CommentPopover.tsx) is hand-rolled.
- MUI Tooltip: NONE. Native `title=` attributes: A/ArtifactRef.tsx:100 ("not in the store yet" or raw ref), A/ConversationsSection.tsx:36 and :40, W/ConversationWiki.tsx:49 (`item.actions.join(", ")`), W/WikiConversations.tsx:36 ("This workspace isn't listed in the Agents section"), W/WikiRef.tsx:15.
- Drawer: none. Accordions are all native `<details>`: A/ConversationsSection.tsx:67, A/ThreadList.tsx:185. Tree collapse is custom (W/WikiTree.tsx).
- Snackbar/toast: no local Snackbar. All toasts go through `noticeShown` (global Snackbar). `noticeShown` payload supports `action: { label, agent }` (L/loopsSlice.ts:151).
- Alert: MUI Alert at W/DeletePageDialog.tsx:36, W/MovePageDialog.tsx:55, W/WikiEditor.tsx:217, L/LoopForm.tsx:246 (warning) and :247 (error), L/MemoryDialog.tsx:68 (warning with action) and :79 (error). Banners as plain `<p>`: see 1.5.
- Chips: MUI Chip at W/ProjectTag.tsx:47, L/LoopsPane.tsx:101 and :196, L/HistoryCard.tsx:46 (`component="span"`, colour from `statusColor`).

### 1.4 Loading states
| Where | File:line | Form |
|---|---|---|
| Artifact list first load | A/ArtifactsList.tsx:56 | text "Loading..." (ASCII three dots), `role="status"` |
| Artifact detail | A/ArtifactsPane.tsx:229-233 | `<p role=status>` "Loading artifact..." or "Loading r{n}..." |
| Artifact upload | A/ArtifactsList.tsx:144-148 | one `<p role=status>` per file "Uploading {name}…" (unicode ellipsis) |
| Attach upload | A/AttachButton.tsx:77 | "Uploading…" |
| Comment post / reply | A/CommentComposer.tsx:80, A/ThreadList.tsx:122 | button label "Posting..." / "Sending..." |
| Delete artifact | A/ArtifactsPane.tsx:258 | button label "Deleting..." |
| Wiki page | W/WikiPane.tsx:73 | "Loading..." div (no role=status) |
| Wiki pages | W/WikiTree.tsx:88 | "Loading pages..." |
| Wiki search | W/WikiSearch.tsx:224 | "Searching..." |
| Wiki graph | W/WikiGraph.tsx:48 | "Loading..." |
| Wiki check | W/WikiCheck.tsx:42 | "Checking..." |
| Mermaid | W/MermaidDiagram.tsx:85 | "Drawing diagram..." |
| Run dialog | L/RunDialog.tsx:64 | "Loading…" (unicode ellipsis) |
| Loops lists | none | no loading indicator at first fetch; empty state shows "No loops yet." (L/LoopsList.tsx:49) until data arrives |
| Memory, history | none | no loading indicator; nothing renders until data arrives (L/MemoryCard.tsx:70-73, L/HistoryCard.tsx:108) |

No `CircularProgress`, `LinearProgress` or `Skeleton` anywhere in these folders. Ellipsis style is mixed: "..." vs "…".

### 1.5 Error states and banners
| Where | File:line | Form |
|---|---|---|
| Artifact list error | A/ArtifactsList.tsx:139-143 | `<p role="status">` in danger colour (an error with `role=status`, not `alert`) |
| Artifact detail error | A/ArtifactsPane.tsx:221-228 | sticky `<div role="alert">` with message and Retry |
| Old revision notice | A/ArtifactsPane.tsx:96-103 | `<p role="status">` "Viewing r{n}, not the latest. Comments are read-only." + "Go to latest" button |
| Image broken | A/ImageViewer.tsx:40 | `<p role="alert">` "Couldn't display {name}." |
| Comment compose error | A/CommentComposer.tsx:72 | `<p role="alert">` inline |
| Wiki detail load error | W/WikiPane.tsx:73, W/WikiGraph.tsx:48, W/WikiCheck.tsx:42 | div `role="alert"` with message. No retry |
| Wiki search error | W/WikiSearch.tsx:218-223 | `<p role=alert>` with the column, plus `aria-describedby` on the input |
| Mermaid failure | W/MermaidDiagram.tsx:76-83 | `role=alert` "Diagram failed: …" plus source |
| Editor validation | W/WikiEditor.tsx:216 | `<p class=problem>`, muted colour, shown only when `dirty && problem` |
| Editor save error | W/WikiEditor.tsx:217 | MUI Alert error |
| Project error | W/ProjectTag.tsx:55-59 and :70-74 | inline red text, `role=alert` (outside and inside the dialog) |
| Loops list errors | L/LoopsList.tsx:43-47 | `<p role="status">` danger colour per environment |
| Loop offline | L/LoopsPane.tsx:217-221, L/LoopGroup.tsx:58-65 | muted `<p role=status>` text |
| Loop form error | L/LoopForm.tsx:246-247 | Alert warning / error |
| Memory/history load error | L/MemoryCard.tsx:60-69, L/HistoryCard.tsx:98-107 | `<p role=alert class=muted>` (muted colour, not danger) with Retry |
| Run last error | L/LoopsPane.tsx:42-47 | plain text after the age in the "Last run" row |

### 1.6 Empty states
- A/ArtifactsList.tsx:58 "No artifacts yet. Upload a file, drop one here, or paste an image." / "No artifacts match."
- A/ArtifactsPane.tsx:271 "Select an artifact" (`.empty`, margin:auto)
- A/ThreadList.tsx:174 "No comments yet."
- W/WikiPane.tsx:70 "Select a page."; W/WikiTree.tsx:90 "No pages in this scope yet."; W/WikiSearch.tsx:228 "No pages match." (together with the "0 results" line, :227); W/WikiGraph.tsx:82 "No pages to graph."; W/WikiCheck.tsx:47 "No broken links." and :54 "No orphan pages."; W/BacklinksPanel.tsx:31 "No pages link here."
- L/LoopsPane.tsx:299 "Select a loop, or add one."; L/LoopsList.tsx:49 and L/LoopGroup.tsx:65 "No loops yet."; L/LoopsPane.tsx:97 "No repos: each run gets an empty workspace"; :140 "No gate script: every due run starts."; :160 "No variables"; L/HistoryCard.tsx:108 "No runs yet."; L/MemoryCard.tsx:71 "Nothing remembered yet. Runs write here with ws machine memory set."; L/RunDialog.tsx:65 "No report was recorded."
- None has an illustration, icon or call-to-action button. The only guidance text is in the artifacts list and loop memory.

---
## 2. Action feedback

Legend: T = global `noticeShown` toast, I = inline, N = nothing visible.

### Artifacts
| Action | Success | Failure | Notes |
|---|---|---|---|
| Upload button / drop / paste (A/ArtifactsActions.tsx:24, A/ArtifactsList.tsx:94 and :82-92) | per-file "Uploading {name}…" rows while running; NO success toast. New row appears after list reload | T error (A/artifactsSlice.ts:84, :89), message "name: error; name: error" | Over 10 MiB rejected per file with "{name} is over the 10 MiB limit" (A/upload.ts:22) |
| Attach (A/AttachButton.tsx:24) | "Uploading…" status, reference text inserted in the prompt | T error (A/useAttachments.ts:83, :86) | none on success |
| Copy reference (A/ArtifactsPane.tsx:198) | T info "Copied {reference}" (:172) | T error "Couldn't copy the reference" (:174) | info toast |
| Revision select (:201) | content swaps; loading text | `contentError` shows the sticky alert and reverts the revision (A/useArtifactDetail.ts:74-77) | no toast |
| Delete artifact (:214, :257) | T success "Deleted {name}" and pane returns (`narrowBack`) (:182-183) | T error (A/artifactsSlice.ts:105); dialog just closes, no inline error (:186) | Delete button label "Deleting..." (:258) |
| Post comment (A/CommentComposer.tsx:33-50) | T success "Comment posted" | inline `role=alert` text in the popover | Post disabled when empty or posting; the reason (empty) is not displayed |
| Reply (A/ThreadList.tsx:86-96) | NONE (the field clears; no toast; the thread refreshes) | T error | `perform` is called without a success message, unlike resolve |
| Resolve / Reopen (:125-133) | T success "Thread resolved - see Resolved (n)" / "Thread reopened" | T error | |
| Thread click with missing anchor (A/MarkdownViewer.tsx:162-166) | T info "The text this comment was on has changed" or "This comment's text isn't in r{n}" | n/a | information is conveyed by toast only |
| Open external link (A/MarkdownViewer.tsx:38) | external | T error "Couldn't open the link" | |
| Filter chips, search | immediate | n/a | |
| Open conversation (A/ConversationsSection.tsx:26) | switches section | n/a | if `entryKey===null` the row silently becomes plain text with no explanation (:35) |

### Wiki
| Action | Success | Failure | Notes |
|---|---|---|---|
| New page / Save (W/WikiEditor.tsx:222) | mode switches to read (reducer, W/wikiSlice.ts:339-346); NO toast | inline Alert (:217); conflict opens ConflictDialog (:142-144) | Save disabled when `problem !== null || saving`; the reason is shown only if `dirty` (:216) and in muted text. A new empty page is not dirty, so Save is disabled with no reason |
| Wiki write warnings (`state.warnings`, W/wikiSlice.ts:343, :526) | stored | n/a | NOT rendered by any .tsx in features/wiki (grep) |
| Move (W/MovePageDialog.tsx:59) | dialog closes, page shown, no toast | inline Alert | Move is disabled when `!valid || unchanged || moving`; the invalid reason shows as helperText but "unchanged" is silent |
| Delete page (W/DeletePageDialog.tsx:40) | dialog closes, mode read, no toast | inline Alert | the Delete button is disabled while deleting but its label does not change |
| Edit project set/clear/inherit (W/ProjectTag.tsx:35-43) | dialog closes, chip updates; stale-view T error if the re-read failed (W/wikiSlice.ts:232) | inline error text | Set is disabled when the draft is empty (no reason) |
| Sync (global) (W/WikiActions.tsx:20) | T success "Synced {n} global pages" (W/wikiSlice.ts:273) | T error (:278) | no busy state on the button; double click possible |
| Open `@wiki:` reference (W/WikiRef.tsx:15) | opens page | T error "Could not open {reference}" (W/wikiSlice.ts:169) | |
| Search | results | inline role=alert | Search button is not disabled for an empty query |
| Graph / Check | data | inline alert, no retry | |
| Open conversation (W/WikiConversations.tsx:32-46) | switches to Agents | n/a | Open is disabled when the workspace is not listed, reason only in `title` (:36) (invisible on touch) |
| Cancel in editor (W/WikiEditor.tsx:170-175) | native confirm if dirty | n/a | |
| Conflict dialog reload/overwrite (:149-168) | reload replaces the draft silently | inline Alert on reload failure | |

### Loops
| Action | Success | Failure | Notes |
|---|---|---|---|
| Pause / Resume (L/LoopsPane.tsx:203-209) | chip flips Active/Paused; NO toast | T error (L/loopsSlice.ts:123) | |
| Run now (:210) | T success "Started {workspace}" with an Open action (L/loopsSlice.ts:151) | T error (:156) | |
| Delete loop (:247-253) | list updates; NO toast | T error (:139) | the dialog closes before the result is known |
| Edit / Add loop (L/LoopForm.tsx:250) | returns to detail, no toast | inline Alert `error.message` (:247) from `formError` | Save/Add disabled only while `submitting` |
| Remote loop save with script/bypass change | confirm dialog first (L/LoopForm.tsx:112-116) | | |
| Field validation | `messageFor` shows errors after touch or submit (:91-92) | | form is `noValidate` |
| Unavailable environment (:246) | n/a | inline Alert warning | |
| Add / Edit memory (L/MemoryDialog.tsx:45-50) | dialog closes, no toast | inline Alert in the dialog; conflict Alert with Reload | Save disabled when `saving || !keyValid || tooLarge || redacted`: key and size reasons are shown as helper text; the `redacted` reason is shown as helper text; no text explains saving state |
| Delete memory key (L/MemoryCard.tsx:27, :91) | row disappears; NO confirm dialog; NO toast | T error (L/loopDataSlice.ts:128) | immediate destructive action without a confirm |
| Clear memory / Clear history | no toast | T error (loopDataSlice.ts:90, :144) | |
| Refresh history (L/HistoryCard.tsx:91) | list reloads, nothing indicates it ran | inline alert + Retry | |
| Open run workspace (L/LoopsPane.tsx:56-66, L/HistoryCard.tsx:28-38) | switches to Agents | n/a | button is `disabled={busy}` with no stated reason |
| Disabled loop actions | | | `busy = unavailable || !online` (L/LoopsPane.tsx:189) disables Edit, Pause, Run now, Delete; the reason is shown only via a muted status line when offline (:217-221); when merely `unavailable` (an action in flight) no reason is shown |

---
## 3. MUI vs hand-rolled

### MUI components used per file
- A/ArtifactsPane.tsx: Button, Dialog, DialogActions, DialogContent, DialogContentText, DialogTitle
- A/ArtifactsActions.tsx: Button (variant contained)
- A/AttachButton.tsx: Button (outlined)
- A/CommentComposer.tsx: Button, TextField (multiline)
- A/ThreadList.tsx: Button, TextField
- A/ImageViewer.tsx: Button
- A/MarkdownViewer.tsx: Button (contained, absolute-positioned)
- W/WikiPane.tsx: Button; W/WikiActions.tsx: Button; W/WikiPageView.tsx: Button; W/WikiCheck.tsx, W/BacklinksPanel.tsx: Button; W/WikiConversations.tsx: Button; W/ConversationWiki.tsx: Button, `useMediaQuery`
- W/DeletePageDialog.tsx: Alert, Button, Dialog*; W/MovePageDialog.tsx: Alert, Button, Checkbox, Dialog*, FormControlLabel, TextField
- W/WikiEditor.tsx: Alert, Button, Dialog*, MenuItem, TextField, `useMediaQuery`
- W/WikiSearch.tsx: Button, MenuItem, Popover, TextField
- W/ProjectTag.tsx: Autocomplete, Button, Chip, Dialog*, TextField
- L/LoopsPane.tsx: Button, Chip, Dialog*; L/LoopForm.tsx: Alert, Button, FormControlLabel, FormHelperText, Switch, TextField
- L/MemoryDialog.tsx: Alert, Button, Dialog*, TextField; L/MemoryCard.tsx, L/HistoryCard.tsx: Button, Chip (History), Dialog*
- L/RunDialog.tsx, L/ConfirmRemoteCodeDialog.tsx: Button, Dialog*
- L/AmountInput.tsx: FormHelperText, MenuItem, TextField (select); L/VarsEditor.tsx: Button, IconButton, TextField; L/LoopsActions.tsx: Button
- No MUI in: A/ConversationsSection.tsx, A/ArtifactRef.tsx, A/LinkedText.tsx, A/TextViewer.tsx, W/WikiList.tsx, W/WikiTree.tsx, W/WorkspacePicker.tsx, W/WikiGraph.tsx (apart from Button), W/WikiRef.tsx, W/MermaidDiagram.tsx, L/LoopsList.tsx, L/LoopGroup.tsx, L/Card.tsx.
- Not used anywhere in these folders: Tabs, Menu, Tooltip, Snackbar, Drawer, Accordion, CircularProgress, LinearProgress, Skeleton, List, Paper, Card, Typography, Stack, ToggleButton.

### Hand-rolled elements
| Pattern | Where | Notes |
|---|---|---|
| Filter/scope chips (`<button aria-pressed>`) | A/ArtifactsList.tsx:118 (.chip, 28px, radius 14, selected = `--selected` fill); W/WikiList.tsx:43 (28px, radius 14, selected fill `--selected`); W/WikiSearch.tsx:199 (28px, radius 14, bg `--panel-raised`, selected = accent border and text) | THREE implementations of the same chip with different selected styles. Not MUI Chip or ToggleButton. A fourth, ConversationWiki chip (W/ConversationWiki.module.css:17), is a link-style chip with radius 14 |
| Selectable list-row buttons | A/ArtifactsList.module.css:68 (.item), L/LoopsList.module.css:16 (.item), W/WikiTree.module.css (.page) | A/ and L/ rows are near-identical CSS (padding 8px 10px, radius 8, hover `--panel-raised`, selected `--selected`, focus-visible outline). Wiki tree rows differ (28px, radius 6, no hover, no focus-visible) |
| Mode tabs | W/WikiPane.tsx:22-34, W/WikiEditor.tsx:198-207 | MUI Buttons with `aria-pressed` used as tabs; not MUI Tabs, no `role=tab` |
| Segmented toggle | A/ImageViewer.tsx:31-38 (Fit / 100%) | MUI Buttons with `aria-pressed`, no visual selected style (no CSS targets `[aria-pressed]` on MUI buttons) |
| Reference chips | A/AttachButton.tsx:49 (.chip with ✕), W/WikiRef.tsx (.link), A/ConversationsSection.module.css (.chip, .env) | custom, differing radii (14 / 10 / 10 / 4) |
| Pills/badges | W/WikiPageView.module.css:29-39 (.scope, .stale, .tag, height 24, radius 10); A/ConversationsSection.module.css:54-76 (.env radius 4, .chip radius 10) | EnvBadge (from features/agents) is used for loops; MUI Chip for Active/Paused and statuses |
| Link-style buttons | A/ThreadList.module.css:34 (.headline), A/ConversationsSection.module.css:32 (.link), L/LoopsPane.module.css:125 (.link), L/HistoryCard.module.css:80 (.link), W/WikiTree.module.css | same "reset button, accent colour" pattern, 4 copies |
| Cards/sections | L/LoopsPane.module.css:60 (.card: panel bg, border, radius 8, padding 12px 14px, 11px uppercase title) and :150 (.section fieldset, same look) | local, not MUI Card |
| Thread item | A/ThreadList.module.css:18 (radius 6, border, padding 8) | different radius from the card (8) |
| Native `<select>` | A/ArtifactsPane.tsx:201, W/WorkspacePicker.tsx:26, W/WikiGraph.tsx:62 | mix with MUI `TextField select` (W/WikiEditor.tsx:187, W/WikiSearch.tsx:210, L/AmountInput.tsx:36) |
| Native `<input type=search>` | A/ArtifactsList.tsx:129 | while all other inputs are MUI TextField |
| Native `<details>` | A/ConversationsSection.tsx:67, A/ThreadList.tsx:185 | accordion |
| Custom popover/dialog | A/CommentPopover.tsx | |
| Custom tree | W/WikiTree.tsx | |
| Custom SVG graph | W/WikiGraph.tsx | |
| Custom table | L/MemoryCard.tsx:74, L/LoopsPane.tsx:162, W/WikiSearch.tsx:147 | `<table>`, not MUI Table |
| `window.confirm` | W/WikiEditor.tsx:171 | native modal alongside MUI dialogs |

Duplicated "action button" CSS: `.action { text-transform: none }` plus phone `min-height:40px` is redefined in W/BacklinksPanel, W/WikiCheck, W/WikiConversations, W/WikiDialog, W/WikiGraph, W/WikiSearch, W/ProjectTag, W/WikiActions (all redundant, since theme.ts sets textTransform none).

---
## 4. Visual values

### 4.1 Hard-coded colours (hex / rgb / named)
All are fallbacks or in-component values; all other colours use `var(--…)`.
- A/MarkdownViewer.module.css:12 `var(--highlight, #fde68a)` (mark background, undefined token, light yellow on a dark theme)
- A/MarkdownViewer.module.css:18 `var(--highlight, #f59e0b)` (anchored block border)
- A/MarkdownViewer.module.css:26 `var(--surface-muted, rgba(127, 127, 127, 0.1))` (code block)
- A/MarkdownViewer.module.css:42 `var(--accent, #2563eb)` (focus outline; blue differs from the real `--accent`, which is defined, so the fallback is unused)
- A/ThreadList.module.css:30-31 `var(--accent, #2563eb)` x2; :82 `var(--highlight, #f59e0b)`; :108 `var(--danger, #c0392b)`
- A/ArtifactsPane.module.css:95 `var(--danger, #c0392b)`; :94 `var(--background, Canvas)` (`--background` is undefined; the real token is `--bg`)
- A/CommentPopover.module.css:11 `rgba(0, 0, 0, 0.18)` (shadow); :9 `var(--surface, Canvas)` (`--surface` undefined, so the popover falls back to the CSS system colour `Canvas`, which is white in a light colour-scheme, otherwise dark)
- A/ImageViewer.module.css:24 `var(--surface-muted, transparent)`
- W/WikiSearch.module.css:148 `var(--accent-soft, rgba(255, 210, 0, 0.35))` (search highlight)
- W/WikiGraph.module.css:75 `var(--status-idle, var(--text-muted))`
- L/LoopsList.module.css:69 `var(--danger, inherit)`
- W/MermaidDiagram.tsx:57 mermaid `theme: "default"` (light theme diagrams on dark UI)
- Tokens referenced but possibly undefined (not in the known token list): `--muted` (A/ArtifactsPane.module.css:41, 63, 80, 100, 119; A/ImageViewer.module.css:49; A/ThreadList.module.css:40, 64, 70, 83), `--highlight`, `--surface`, `--surface-muted`, `--background`, `--accent-soft`, `--font-mono` (used in W/ and L/; presumably defined). The `--muted, inherit` fallback means the artifact pane's secondary text is NOT muted if `--muted` is undefined, whereas wiki/loops use `--text-muted`.
- Named colours: `transparent` (A/ArtifactsList.module.css:28, 78; W/WikiGraph.module.css:55 `fill: transparent`), `currentColor` (W/WikiGraph.module.css:86), `inherit`, `Canvas`.

### 4.2 color-mix
- A/ConversationsSection.module.css:57 `color-mix(in srgb, var(--status-running) 20%, var(--panel))` (env tag). Only occurrence.

### 4.3 Font sizes (px unless noted)
- 10: A/ConversationsSection.module.css:59 (.env)
- 11: A/ConversationsSection.module.css:68, 74; W/WikiList.module.css:49; W/WikiGraph.module.css:87 (SVG label); L/HistoryCard.module.css:116, L/LoopsPane.module.css:70, 166 (uppercase headings)
- 12: A/ArtifactsList.module.css:31, 106; A/ConversationsSection.module.css:81; W/BacklinksPanel.module.css:24, 52, 58; W/ConversationWiki.module.css:15, 26, 40; W/MermaidDiagram.module.css:13, 28; W/WikiCheck.module.css:38, 44; W/WikiConversations.module.css:38; W/WikiGraph.module.css:25, 93; W/WikiList.module.css:29; W/WikiPageView.module.css:26; W/WikiRef.module.css:11; W/WikiSearch.module.css:46, 81, 94, 137; W/WorkspacePicker.module.css:5; L/LoopGroup.module.css:16, 24, 37; L/LoopsList.module.css:54; L/LoopsPane.module.css:94 (code); L/ConfirmRemoteCodeDialog.module.css:10
- 13: A/ArtifactsList.module.css:115; A/ConversationsSection.module.css:8; W/WikiEditor.module.css:36; W/WikiSearch.module.css:68, 86, 143; W/WikiTree.module.css:24, 55; L/HistoryCard.module.css:26, 86, 100; L/LoopsPane.module.css:38, 87, 108, 175; L/MemoryCard.module.css:19, 25, 72
- 14: L/HistoryCard.module.css:129
- 16: W/BacklinksPanel.module.css:11, W/WikiCheck.module.css:10, W/WikiConversations.module.css:10
- 18: W/WikiGraph.module.css:11, L/LoopsPane.module.css:20, 207
- 22: W/WikiPageView.module.css:17 (page title)
- Relative (em): A/ArtifactsPane.module.css:59 `1.1em` (artifact title, an h2 smaller than a typical h2), :64 `0.85em`, :81 `0.85em`; A/ImageViewer.module.css:50 `0.85em`; A/ThreadList.module.css:26 `0.92em`, 59 `0.9em`, 65 `0.92em`, 84 `0.9em`; A/AttachButton.module.css:11 `0.9em`, 27 `0.85em`; A/TextViewer.module.css:12 `0.9em`
- The artifacts folder uses em; wiki/loops use px. The artifacts/wiki/loops detail titles differ: 1.1em (artifact h2), 22px (wiki h1), 18px (loop h1, loop form h2, wiki graph h2) and 16px (wiki section h2).

### 4.4 Font weights
- 600: A/ArtifactsList.module.css:98; A/ConversationsSection.module.css:9; A/ThreadList.module.css:48; W/WikiTree.module.css:37 (folder); W/WikiSearch.module.css:129; W/WikiConversations.module.css:32; L/LoopsList.module.css:45; L/HistoryCard.module.css:72, 117; L/LoopsPane.module.css:69, 168
- 650 (non-standard value): L/LoopGroup.module.css:17; L/LoopsPane.module.css:21, 208
- 500: L/LoopsPane.module.css:122, L/MemoryCard.module.css:39 (table headers)
- italic: A/ConversationsSection.module.css:75
- letter-spacing 0.06em with uppercase: L/LoopsPane.module.css:72-73, 168-169; L/HistoryCard.module.css:118-119 (the only uppercase text styling; the card titles and fieldset legends are uppercase while all else is sentence case)

### 4.5 Line heights
- 1.55: A/MarkdownViewer.module.css:7, W/WikiMarkdown.module.css:2
- 1.5: L/LoopsPane.module.css:94
- everything else inherits (no other `line-height`)

### 4.6 Padding / margin / gap (distinct values seen)
- gap: 3 (A/ArtifactsList .item, L/LoopsList .item), 4, 6, 8, 10, 12, 16, 18 (L), `6px 10px`, `8px 18px`, `10px 18px`, `4px 10px` (L/MemoryCard phone)
- padding: card `12px 14px` (L); section pane padding 16px (A pane, W pages), 18px (L header/body/form: `14px 18px 12px`, `16px 18px`, 18px), `8px 22px` (W/ConversationWiki, W/ProjectTag; phone `8px 12px`), `8px 10px` (rows), `0 10px` / `3px 10px` / `2px 4px 2px 10px` (chips), `1px 8px`, `1px 5px`, `0 6px`, `10px 12px`, `12px 14px`, 24px 16px (W/WikiPane .empty), 16px (list empties)
- Page/pane padding is inconsistent: 16 (artifacts, wiki), 18 (loops), 22 (wiki conversation strip), 12/16 on the wiki search phone (W/WikiSearch.module.css:154).
- margins: mostly 0 on headings; `0 8px 8px` (drop zone).

### 4.7 Border radius
- 4 (A/ConversationsSection .env), 6 (row, thread item, pre, tree row, frame, history run, code), 8 (cards, list rows, search, drop zone, result card, popover, dialog script), 10 (pills, W/WikiRef, A/ConversationsSection .chip, .scope/.stale/.tag), 14 (chips)
- Border width 1px, with `2px dashed` for the drop zone (A/ArtifactsList.module.css:54) and `3px solid` for quote and anchored block.

### 4.8 Box shadows
- Only A/CommentPopover.module.css:11 `0 8px 24px rgba(0,0,0,0.18)`. Cards use borders only.

### 4.9 z-index
- A/CommentPopover.module.css:3 `1000`; A/ArtifactsPane.module.css:87 `1` (sticky error); A/MarkdownViewer.module.css:50 `1` (floating Comment button). MUI Dialog z-index is 1300, so the 1000 popover is under MUI dialogs and Snackbar (1400) by design (see `isInOtherDialog`, A/CommentPopover.tsx:72-78). The nearest known app chrome z-indexes are not visible from this slice.

### 4.10 Transitions / animations / reduced motion
- None in CSS or JS in these folders (no `transition`, `animation`, `@keyframes`). `prefers-reduced-motion` is not referenced. `scrollIntoView({block:"center"})` (A/MarkdownViewer.tsx:147, :65 `nearest`) is not smooth-scroll. MUI components bring their own ripple and dialog transitions, which are not suppressed here.
- Hover/focus states change instantly. There is no interaction animation.

### 4.11 Media queries / breakpoints
- `max-width: 720px` (phone) is used by every .module.css in these folders except A/ImageViewer, A/MarkdownViewer (yes it has one, :53), A/TextViewer, A/ArtifactRef, W/MermaidDiagram, W/WikiMarkdown, W/WikiConversations (has), L/LoopGroup, L/LoopsList, L/ConfirmRemoteCodeDialog.
- `max-width: 899px` (ONLY A/ArtifactsPane.module.css:33): the artifact two-column split collapses to one column. This is an extra breakpoint distinct from 720. Between 721 and 899px the phone tap-target rules are not applied, but the layout is already single column.
- JS: `useMediaQuery("(max-width: 720px)")` at W/WikiEditor.tsx:11 and `"(max-width:720px)"` (no space) at W/ConversationWiki.tsx:24.
- No min-width queries, no `hover:` / `pointer: coarse` queries; no container queries.

### 4.12 Fixed widths / heights
- A/ArtifactsPane.module.css:21 `grid-template-columns: minmax(0,1fr) 300px` (thread margin)
- A/CommentPopover.module.css:15 `min(360px, 100vw - 16px)`, :22 `max-height: 60vh`; JS 360 (A/CommentPopover.tsx:31)
- W/WikiPageView.module.css:36 `height: 24px` pills (below 40px, with a 40px min on phone)
- W/WikiGraph: SVG 800x600 viewBox, width/height scaled by zoom 1x-4x (:84), node r 8 and hit r 20
- W/WikiSearch.module.css:57 `.sort min-width: 160px`, :66 `.help max-width: 520px`; :18 `flex: 1 1 240px`
- W/ConversationWiki.module.css:19 `.chip max-width: 260px` (200px on phone)
- L/LoopsPane.module.css:97 `.code max-height 320px`; :145 `.form max-width 900px`; :192 `.amountNumber 120px`, :196 `.amountUnit 140px`; L/ConfirmRemoteCodeDialog.module.css:4 `max-height: 240px`; L/HistoryCard.module.css:123 `.report max-height: 50vh`
- A/ArtifactsList heights: chip min-height 28px, search 32px, row 40px.
- Dialog widths: MUI `maxWidth` sm/md/xs. The delete artifact, delete loop, clear history and clear memory dialogs use the MUI default (`maxWidth` sm, not fullWidth), whereas the wiki dialogs use `fullWidth maxWidth="sm"`.

---
## 5. Buttons & icons

### 5.1 MUI Button variants / sizes
- `size="small"` is used almost everywhere. Exceptions: W/DeletePageDialog.tsx:39-41, W/MovePageDialog.tsx:58-60 (default medium, but with a `.action` class), W/ProjectTag.tsx:77-81 (medium), W/WikiEditor.tsx:92-94, 219-224 (medium), W/WikiEditor.tsx:200-205 (medium tabs), L/LoopForm.tsx:249-251 (medium), and all Dialog action buttons in A/, L/ (medium).
- Contained: A/ArtifactsActions.tsx:26 (Upload), A/MarkdownViewer.tsx:231 (Comment), A/CommentComposer.tsx:79 (Post), W/WikiActions.tsx:20 (Sync), W/WikiSearch.tsx:191 (Search), W/DeletePageDialog.tsx:40 (error), W/MovePageDialog.tsx:59 (Move), W/WikiEditor.tsx:93 (Overwrite, error) and :222 (Save), W/ProjectTag.tsx:79 (Set), L/LoopsActions.tsx:10 (New loop), L/LoopForm.tsx:250, L/MemoryDialog.tsx:104, L/ConfirmRemoteCodeDialog.tsx:41 (error).
- Outlined: A/AttachButton.tsx:24 (Attach), W/WikiEditor.tsx:219 (Cancel). Only 2 uses.
- Text (default): everything else, including all destructive buttons in header toolbars (`color="error"` text: A/ArtifactsPane.tsx:214, L/LoopsPane.tsx:213, L/HistoryCard.tsx:94, L/MemoryCard.tsx:27, :56) and confirm-dialog confirm buttons for artifact, loop, history, memory (text error), but contained error for the wiki Delete (W/DeletePageDialog.tsx:40) and remote-code Run (L/ConfirmRemoteCodeDialog.tsx:41). Inconsistent destructive-confirm emphasis.
- Cancel is a text button in dialogs but `variant="outlined"` in W/WikiEditor.tsx:219 and plain text in L/LoopForm.tsx:249.
- Top-bar actions: Artifacts has one contained primary (Upload); Wiki has four text buttons (New page, Search, Graph, Check) plus a contained Sync (global scope only) as the single contained button; Loops has one contained (New loop). So the wiki's primary action "New page" is a plain text button while Sync is promoted.
- `aria-pressed` Buttons (toggle semantic) without a selected style: A/ImageViewer.tsx:32-37, W/WikiPane.tsx:28, W/WikiEditor.tsx:200-205. No CSS rule targets MUI `[aria-pressed]` in these folders, so the active state is not visible. (Verify against global overrides in theme.ts; none of the module CSS in this slice styles it.)

### 5.2 IconButtons and glyphs
- MUI IconButton: only L/VarsEditor.tsx:36-42 with text glyph `×` (U+00D7), `aria-label="Remove variable {n}"`, size small (about 30px; no phone min-size rule... `.vars button` has `min-height:40px` at L/LoopsPane.module.css:228-232, but not min-width).
- Text glyphs as icons: `✕` (A/AttachButton.tsx:57, a hand-rolled button), `×` (L/VarsEditor.tsx:41), `▾`/`▸` (W/WikiTree.tsx:29), `◆ ▣ ⌂ ◎` (W/WikiList.tsx:17-20, `aria-hidden`), `●`/`○` (L/LoopGroup.tsx:54, `aria-hidden`; online/offline indicated by glyph shape only plus the heading text), `·` separators everywhere, `×` in "Skipped ×n" (L/history.ts), `–` dash for empty (L/RunDialog.tsx:11, L/history.ts), `—` (L/LoopGroup.tsx:12), `…` ellipsis. Remove glyph differs: `✕` vs `×`.
- Inline SVG: only W/WikiGraph.tsx:84 (the graph itself). No icon SVGs. No `@mui/icons-material`.
- Icon-only buttons: A/AttachButton.tsx:51-58 (aria-label set), L/VarsEditor.tsx:36 (aria-label set), W/WikiTree.tsx:28 (aria-label "Toggle {name}", with aria-expanded). All have aria-labels; none has a tooltip. Missing aria-label: none found.
- Buttons with misleading aria-labels: L/MemoryCard.tsx:24, :27 `aria-label="Edit {key}"` overrides visible text "Edit" (fine; label contains the visible text).
- Tooltip-only information (native `title`): A/ArtifactRef.tsx:100 (unresolved reason "not in the store yet" is a developer term), A/ConversationsSection.tsx:36, :40, W/ConversationWiki.tsx:49 (actions read/cited per chip), W/WikiConversations.tsx:36 (reason a button is disabled), W/WikiRef.tsx:15. None of these is reachable on touch.

---
## 6. Tap targets & touch

Phone rules (<=720px) set `min-height: 40px` in most places. Computation from CSS (without 720px rule = desktop; with = phone):

| Element | File:line | Desktop | Phone | Verdict |
|---|---|---|---|---|
| Artifact filter chip | A/ArtifactsList.module.css:23 / :123-131 | 28px tall | 40 min-h, 40 min-w | ok |
| Artifact search | :40 / :124 | 32 | 40 | ok |
| Artifact row | :73 | 40 | (same) | ok |
| Header buttons (Copy reference, Delete), revision select | A/ArtifactsPane.module.css:103-111 | MUI small ~30px / 32px | 40 min-h | height ok; width of "Delete" about 56px ok |
| `wholeComment`, Go to latest, Retry | same rule | | 40 | ok; NOTE `.wholeComment` and `.notice`/`.error` rules apply only to `button`, but `.notice` is applied to `<p>`; `.notice button` descendant is ok |
| Floating "Comment" button | A/MarkdownViewer.module.css:53 | ~30 | 40x40 | ok |
| Upload button | A/ArtifactsActions.module.css | ~30 | 40x40 | ok |
| Attach button / ✕ chip remove | A/AttachButton.module.css:32-47 | remove 24x24 | 40x40 | ok on phone; the chip becomes tall (max 40 + borders) |
| Thread headline button | A/ThreadList.module.css:94-104 | text only | 40 | ok |
| Thread Reply / Resolve / popover buttons | same | | 40 | ok |
| Thread `<summary>` | same | | 40 | ok |
| ImageViewer Fit / 100% buttons | A/ImageViewer.module.css | MUI small ~30 | NO phone rule | **below 40** |
| Conversation row, link | A/ConversationsSection.module.css:84-96 | 32 | 40 | ok. `<summary>` "Conversations (n)" (:6) is about 20px with no phone rule | **below 40** |
| ArtifactRef inline link | A/ArtifactRef.module.css | inline text, 1 line | no rule | **below 40** (inline) |
| Wiki scope chip | W/WikiList.module.css:22, :52-57 | 28 | 40 / 40 | ok |
| Workspace select | W/WorkspacePicker.module.css:15, :24 | 32 | 40 | ok |
| Wiki tree toggle/folder/page | W/WikiTree.module.css:11,18, :58-73 | 28 | 40; toggle width 22 -> min-width 40 | ok |
| WikiPageView action buttons / pills | W/WikiPageView.module.css:64-73 | 24-30 | `.action,.tag,.scope` min 40x40 (the `.stale` pill and the `.path` are untouched) | pills (non-interactive) forced 40 tall: pills become oversized |
| Wiki mode switcher | W/WikiPane.module.css:29 | hidden | 40x40 | ok |
| Wiki top-bar buttons | W/WikiActions.module.css | ~30 | 40 | ok |
| Wiki editor tabs and Cancel/Save | W/WikiEditor.module.css:55-58 | medium 36.5 | 40 | ok |
| Wiki editor Title/Path/Tags/Body fields | MUI TextField medium (56px) | | | ok |
| Wiki search chip | W/WikiSearch.module.css:37, :157 | 28 | 40 | ok |
| Wiki search result | :106 | about 70 | 40 | ok |
| Wiki search Sort field | small TextField (40px) | | width 100% | ok |
| Backlinks / check / conversations Button | each `.action` | ~30 | 40 min-h and min-w (Backlinks: min-h only) | ok |
| ConversationWiki chip | W/ConversationWiki.module.css:18 / :49 | 28 | 40 | ok |
| `+n more` | | 28 | 40 | ok |
| WikiRef chip | W/WikiRef.module.css:22 | about 20 | 40 | ok but inline in text, becomes tall, can break line height |
| WikiGraph node hit area | W/WikiGraph.tsx:13 | r=20 in a 800-wide viewBox, scaled by the SVG zoom (1x natural width 800px) | same, no shrink, scrolls | ok (40px at zoom 1) |
| Graph Depth select | W/WikiGraph.module.css:28 | 40 | | ok |
| Graph zoom buttons | :108 | ~30 | 40x40 | ok |
| Loop list row | L/LoopsList.module.css:16 | 8+3 lines~66 | | ok |
| Loop detail header buttons (Edit, Pause, Run now, Delete) | L/LoopsPane.tsx:200-215 | MUI small ~30 | NO phone rule | **below 40** |
| Loop form buttons / vars buttons | L/LoopsPane.module.css:228-233 | | 40 min-h | ok. IconButton "×" min-width not set (about 30x30) **below 40 wide** |
| Switch row | :216-220 | | 40 | ok |
| Loop LastRun workspace link | L/LoopsPane.module.css:125 | inline text | no rule | **below 40** |
| History toolbar, pager, run button, workspace link | L/HistoryCard.module.css:132-138 | | 40 | ok |
| Memory toolbar / row actions | L/MemoryCard.module.css:75-79 | | 40 (min-height only) | ok |
| Dialog buttons in Run dialog / loop delete / remote code | `.dialog button` only on dialogs given className (History, Memory); `RunDialog` has `className={styles.dialog}`; Delete loop dialog (L/LoopsPane.tsx:240), remote code dialog and artifact delete dialog have none | | | **below 40** for those three |
| Amount inputs | L/LoopsPane.module.css:191-197 | small TextField 40 | | ok |
| EnvFilter / EnvBadge | other feature | | | not audited |

Hover-only affordances: `:hover` only changes background or border colour (A/ArtifactsList.module.css:84, A/ConversationsSection.module.css:28, A/ArtifactRef.module.css:7 and :17, W/ConversationWiki.module.css:33, W/WikiRef.module.css:17, W/WikiSearch.module.css:123, L/LoopsList.module.css:31); nothing is revealed on hover. `title` tooltips are hover-only (list in 5.2). `cursor: default` is used on non-clickable graph nodes (W/WikiGraph.module.css:96-101).

Selection-based commenting on phone: `onMouseUp` / `onKeyUp` capture the selection (A/MarkdownViewer.tsx:215-216); on touch devices, long-press selection fires no mouseup, so the Comment button may not appear (no `onTouchEnd` / `selectionchange` handler). The only touch route is the "Comment on the whole artifact" button.

Phone-specific behaviours (720px): popover docks to the bottom (A/CommentPopover.tsx:42-44 when width is small, via `placePopover`, and `.docked` with safe-area padding, A/CommentPopover.module.css:23); the wiki mode switcher shows (W/WikiPane.module.css:25); the editor swaps to edit/preview tabs (W/WikiEditor.tsx:177-178); the ConversationWiki strip shows 2 chips instead of 8 (W/ConversationWiki.tsx:12-13, :38); the memory table becomes stacked rows (L/MemoryCard.module.css:81-117); the search sort takes full width; the artifacts split collapses at 899 (not 720).

---
## 7. Keyboard & focus

- Key handlers: A/CommentPopover.tsx:142-156 (document-level Escape closes the popover, ignoring Escape inside another `[role=dialog]`); W/WikiGraph.tsx:100-105 (Enter and Space on a node `<g role=button>`); A/MarkdownViewer.tsx:216 `onKeyUp={captureSelection}` (keyboard selection with shift+arrows shows the Comment button); A/ArtifactsList.tsx:82-92 window-level `paste` handler (images only; installed on window while the list is mounted, so pasting an image anywhere in the app, even in a text field when the list is mounted, is intercepted via `preventDefault`... only when images exist). No global shortcuts, no Cmd+S / Ctrl+Enter submit in editor or comment textarea (comments submit only by clicking Post or pressing Enter in the single-line Reply field via `<form>`).
- Focus-visible styles (custom): A/ArtifactsList.module.css:92 `.item:focus-visible` (2px accent, -2px offset), L/LoopsList.module.css:39 same; W/ConversationWiki.module.css:33, W/WikiRef.module.css:17, W/WikiSearch.module.css:123 (border-colour change only on `:hover, :focus-visible`: a 1px colour change is a weak focus indicator). MISSING focus-visible styling on: chips (A/ArtifactsList .chip, W/WikiList .chip, W/WikiSearch .chip uses browser default), W/WikiTree buttons (`border:0; background transparent`, browser default outline remains, no `outline:none` anywhere), A/ThreadList .headline, A/AttachButton .remove, .link buttons. No `outline: none` in the slice, so the browser default focus ring applies on native buttons; MUI buttons keep their own.
- `:focus` of the selected-thread highlight: A/MarkdownViewer.module.css:41 `[data-focused]` outline 2px accent.
- autofocus: A/CommentPopover.tsx:126-128 focuses the first textarea on mount (programmatic); W/ProjectTag.tsx:68 `autoFocus` on the project name field; L/ConfirmRemoteCodeDialog.tsx:38 `autoFocus` on Cancel (deliberate, safe default). No autofocus on W/MovePageDialog's field (MUI focuses the dialog container), W/WikiEditor Title, L/MemoryDialog Key, or the artifact search.
- Focus return: A/CommentPopover.tsx:130-140 manually returns focus to the opener/anchor/article. MUI dialogs restore focus on close by default. Conflict dialog has no `onClose` so there is no Esc path out (W/WikiEditor.tsx:86).
- Focus trap: MUI Dialog traps; the custom popover (`role=dialog`) does not trap and is non-modal (no `aria-modal`).
- Roving tabindex: none. Tree (W/WikiTree.tsx) is plain buttons in `<ul>`, not `role=tree`; each row is a tab stop; no arrow-key navigation. Graph nodes are each `tabIndex=0` (up to 100s of stops).
- `tabIndex`: `-1` on article (A/MarkdownViewer.tsx:214, for focus return); `0` on code blocks (L/Card.tsx:19, L/ConfirmRemoteCodeDialog.tsx:32, L/RunDialog.tsx:67 for scroll regions).
- ARIA used: `role=status` (many), `role=alert`, `role=region`, `role=group` with `aria-label` (Kind, Scope, Search scopes, Zoom, View, Variables, `{env} loops`), `aria-pressed` (chips, toggles), `aria-current="true"` (artifact and loop rows) vs `aria-current="page"` (wiki tree), `aria-expanded` (tree), `aria-label` on lists (Artifacts, Comment threads, Detached threads, Results, Run history, Tags, Pages, Wiki views, History pages), `aria-labelledby` (Card, ConflictDialog), `aria-describedby` (search error), `aria-hidden` on glyphs, `<th scope>`.
- Inconsistent `role=status` vs `role=alert` for errors (A/ArtifactsList.tsx:140 error is `status`; L/LoopsList.tsx:44 error is `status`; A/ArtifactsPane.tsx:222 `alert`). `role=status` on a "Loading" paragraph that is conditionally mounted announces correctly, but the wiki loading divs (W/WikiPane.tsx:73, W/WikiGraph.tsx:48, W/WikiCheck.tsx:42, W/WikiSearch.tsx:224, W/WikiTree.tsx:88) have no `role=status`.
- `aria-live` is not used explicitly (only role=status/alert).
- `<select>` with `aria-label` "Revision", "Depth"; the Workspace select is wrapped in a label.
- Labelling: the Reply field label is `Reply to ${thread.id}` (A/ThreadList.tsx:119), which exposes an internal id to screen readers (e.g. "Reply to th-1a2b"). The comment popover has `aria-label="New comment"`. The ThreadItem headline button has no aria text beyond the quote.
- The `<ul aria-label="Comment threads">` is only for open threads (A/ThreadList.tsx:175), while detached/resolved lists have no label.
- W/WikiGraph.tsx:96-98 missing nodes have no role, so they are not focusable or announced; they are visually distinct only by dashed outline (colour-only, no text cue).
- Graph node colours by scope kind rely on colour alone (W/WikiGraph.module.css:62-76); `data-kind` attribute exists but isn't exposed as text.

---
## 8. Terminology

| Concept | Variants (exact strings, file:line) |
|---|---|
| Remove vs delete | Artifacts: "Delete" button, dialog "Delete {name}?" "This removes the artifact…", toast "Deleted …" (A/ArtifactsPane.tsx:215, 249, 251, 182). Wiki: "Delete" / "Delete page?" / "will be removed." (W/DeletePageDialog.tsx:33, 35); comment "ws wiki rm". Loops: "Delete" / "Delete loop {x}?" (L/LoopsPane.tsx:241). Loop memory: "Delete" per key and "Clear memory" for all (L/MemoryCard.tsx:27, 57); history "Clear history" (L/HistoryCard.tsx:94). Workspace: "removed" (A/ConversationsSection.tsx:50 "workspace removed"; L/HistoryCard.tsx:25 "(removed)"; L/history.ts "Workspace removed"; W/WikiConversations.tsx:30 ", removed"). Delete / Clear / Remove are three verbs for destruction; the dialog bodies mix "removes", "removed", "deleted", "deleted too" |
| Workspace / agent / conversation / session / run | "Open {workspace}" (L/HistoryCard.tsx:37); "Open {workspace}'s conversation" title (A/ConversationsSection.tsx:40); "Open" button (W/WikiConversations.tsx:45) which opens "the Agents section" (:36); "Started {workspace}" toast (L/loopsSlice.ts:151); "Hide runs in Agents" / "Shown in Agents" (L/LoopForm.tsx:201, L/LoopsPane.tsx:131); "Keep runs" and "{n} runs' workspaces" (L/LoopForm.tsx:156, L/LoopsPane.tsx:83); "Its runs' workspaces stay." (L/LoopsPane.tsx:243); dt "Workspace" and "Session" in run details (L/RunDialog.tsx:23-26); "Conversations (n)" heading in artifacts and "Conversations" in wiki; "Wiki pages in this conversation"; WorkspacePicker "Workspace" label (W/WorkspacePicker.tsx:25). The same entity is called workspace, agent, conversation and "run" depending on screen |
| Environment / env / host | "Environment: {env}" (L/LoopForm.tsx:132), "Loops on {env}" (L/LoopGroup.tsx:60), `EnvBadge`/`EnvFilter` components, `.env` CSS class showing `row.environment` (A/ConversationsSection.tsx:44). "Run on {env}", "Run code on {env}?" |
| Run / tick / trigger | "Run now" (L/LoopsPane.tsx:211), "Next run", "Last run", "Run {seq}", "Runs", "Trigger" (RunDialog), "Keep runs", "due run" (gate text "every due run starts", L/LoopsPane.tsx:140), "Start" (toast "Started …"), "missed runs are skipped". No "tick" in this slice |
| Page vs artifact vs document | "Documents" filter chip maps to kind "markdown" (A/ArtifactsList.tsx:22); aria-label "Document" on the viewer; the pane is "Artifact"; "Wiki pages"; filter "Text" vs kind "text"; "Images" |
| Comment / thread / reply | "Comment on the whole artifact" (A/ArtifactsPane.tsx:82), "Comment" floating (A/MarkdownViewer.tsx:240), "Post", "Comment posted", "Reply", "Thread resolved - see Resolved (n)" (hyphen with spaces, not a dash), "Detached" (jargon), "det." abbreviation in the list meta (A/ArtifactsList.tsx:42). "Comments on the whole paragraph" quote for whole-block (A/CommentComposer.tsx:56) while the other path says "whole artifact" |
| "r2" revision notation | "r{n}", "(latest)", "Revision" select label |
| Scope | wiki "scope" (repo, project, local, global) with "Repo"/"Project"/"Local"/"Global" kind labels (W/WikiList.tsx:9-14). `Project:` chip in ProjectTag |
| Store | "not in the store yet" (A/ArtifactRef.tsx:100) |
| Gate | "Gate script", "Last check", "Gate" (RunDialog), "Gate script: every due run starts" |
| Hidden | "Hide runs in Agents" (form) vs "Hidden unless blocked" (detail) |
| Active/Paused | "Paused" chip vs `Pause`/`Resume` buttons: Chip says "Active" for the not-paused state |

### Button label casing and verbs
- Sentence case throughout (e.g. "New page", "Comment on the whole artifact", "Clear history", "Add variable", "Save changes", "Run now"). Title Case: none found. Dialog titles: "Wiki project", "Move page", "Delete page?", "Changed since you opened it" (sentence case; no question mark, no verb). "Add loop"/"New loop" both appear; "Add memory" (dialog) and "Add" (button).
- Verb patterns: Save / Save changes / Add loop (L/LoopForm.tsx:251) vs Save (W/WikiEditor.tsx:223) vs Post (A/CommentComposer.tsx:80). Cancel everywhere; Close only in the run dialog; "Reload"/"Retry"/"Refresh" are three different re-fetch words (A/ArtifactsPane.tsx:225 Retry, W/WikiEditor.tsx:92 Reload, L/HistoryCard.tsx:92 Refresh, L/MemoryDialog.tsx:72 Reload).
- Confirm dialogs: all use a question title and a one-line consequence, but the confirm button text varies: "Delete", "Delete", "Delete", "Clear history", "Clear memory", "Run on {env}", "Overwrite", "Move", "Set".
- Ellipsis: "Loading..." vs "Loading…" vs "Uploading…" vs "Posting..." vs "Add a comment…" vs "Search…". Dashes: "–" and "—" and "-" used for empties and separators.

---
## 9. Web vs desktop differences

- No `isWeb()`, `isTauri()` or platform branching in these three folders.
- External links: `api.openExternal` (A/MarkdownViewer.tsx:38; W/WikiMarkdown.tsx:45) abstracts the platform; the failure toast "Couldn't open the link" is the same on both.
- Clipboard (A/ArtifactsPane.tsx:171): `navigator.clipboard.writeText`. This requires a secure context in the web app (HTTPS or localhost); failure toast "Couldn't copy the reference". Pasting images (A/ArtifactsList.tsx:82) relies on the browser's ClipboardEvent in both.
- File picker `<input type=file hidden>` (A/ArtifactsActions.tsx:32): same on both; drag-and-drop depends on the Tauri webview setting `dragDropEnabled` (not visible here); the drop zone text "Drop files here" assumes it works.
- Copy text and doc strings mention the CLI ("ws wiki rm", "ws machine memory set", "ws artifact add") in code comments and one user-visible string: L/MemoryCard.tsx:71 "Runs write here with ws machine memory set." This is shown in both apps.
- Environments / loops on remote hosts are shown on both (L/LoopsPane.tsx). The wiki WorkspacePicker lists only live workspaces from the agents slice (W/liveWorkspaces.ts).
- `window.confirm` (W/WikiEditor.tsx:171): behaves natively; in Tauri v2 `window.confirm` may need the dialog plugin, so behaviour can differ from the web (not verifiable from here).
- `toLocaleString()` for dates (L/LoopsPane.tsx:32, L/RunDialog.tsx:18-20, L/HistoryCard.tsx:48) uses the OS/browser locale; `toLocaleString("en-US")` for numbers (L/MemoryDialog.tsx:97) is fixed locale.
- Mermaid is loaded lazily with `import("mermaid")` (W/MermaidDiagram.tsx:13): a large chunk on web.

---
## 10. Inconsistencies and UX problems

1. A/ArtifactsPane.module.css (many lines: 41, 63, 80, 100, 119), A/ImageViewer.module.css:49, A/ThreadList.module.css:40, 64, 70, 83 use `var(--muted, inherit)`, but the app tokens are `--text-muted`; `--muted` is not a defined token. The secondary text in the artifacts pane likely renders at full text colour, unlike wiki/loops.
2. A/CommentPopover.module.css:9 `var(--surface, Canvas)`, A/ArtifactsPane.module.css:94 `var(--background, Canvas)`, A/MarkdownViewer.module.css:12 `var(--highlight, #fde68a)` and :26 `--surface-muted` use tokens not in the system. The popover background and sticky-error background can resolve to the system `Canvas` colour (light or dark depending on `color-scheme`), and the comment `mark` highlight is a light yellow with inherited light text on dark (contrast risk).
3. A/MarkdownViewer.module.css:42, A/ThreadList.module.css:30-31 and :108 hard-code `#2563eb` / `#c0392b` / `#f59e0b` fallbacks that differ from the theme's accent `#58a6ff`.
4. Three distinct hand-built "chip" toggle components (A/ArtifactsList.module.css:22, W/WikiList.module.css:17, W/WikiSearch.module.css:37) with different selected styles (fill vs border-and-text colour) and sizes; plus 28px desktop height which is under touch size on larger tablets above 720px.
5. `aria-pressed` toggles built from MUI Buttons have no visible selected style: A/ImageViewer.tsx:32-37 (Fit / 100%), W/WikiPane.tsx:24-32 (mode switcher), W/WikiEditor.tsx:200-205 (Edit / Preview). The user cannot tell which mode is active.
6. Wiki top-bar: W/WikiActions.tsx:15 shows "New page", "Search", "Graph", "Check" as four identical text buttons and no active indicator, while "Sync" (contained, global scope only, W/WikiActions.tsx:20) is the only emphasised control; the primary action "New page" has no emphasis. Artifacts and Loops each have a single contained primary.
7. Save actions are silent: wiki save/move/delete (W/wikiSlice.ts:339-346, :521), loop pause/resume/delete/edit/add, loop memory add/edit/delete/clear, history clear and reply give no success feedback, while artifact delete, comment post, resolve, copy and wiki sync use toasts. Failure feedback is also split: toast (loops, artifacts), inline Alert (wiki dialogs, loop form), inline text (comment composer).
8. Wiki write `warnings` are stored (W/wikiSlice.ts:343, :526) but no component in features/wiki renders them, so link-rewrite or other warnings after save, move and delete are invisible.
9. Destructive actions without confirmation: Delete memory key (L/MemoryCard.tsx:27, :91) executes immediately; every other delete in the slice asks. Conversely, the delete-loop dialog closes before its result is known (L/LoopsPane.tsx:250), while the artifact delete dialog stays open with "Deleting..." (A/ArtifactsPane.tsx:258), and the wiki Delete button gets no busy label (W/DeletePageDialog.tsx:40-42) and the dialog can be dismissed mid-request.
10. Inconsistent destructive styling: confirm buttons are text-error (artifact, loop, history, memory) vs contained-error (wiki delete, remote code, Overwrite). Cancel is text, outlined (W/WikiEditor.tsx:219) or default.
11. W/WikiEditor.tsx:171 uses `window.confirm` ("Discard unsaved changes?") instead of a MUI dialog like every other confirm; it is also the only unsaved-changes guard (no guard on mode switches via the sidebar, ModeSwitcher, or section change, so a dirty draft is lost silently).
12. W/WikiEditor.tsx:86 conflict dialog has no `onClose`: Esc and backdrop do nothing, which is intended but gives no Cancel option; the user must pick Reload (discards their draft) or Overwrite (destructive). A Keep editing choice is missing.
13. W/WikiEditor.tsx:216 the validation reason is shown only when `dirty`, in muted 13px text, while Save is disabled. For a fresh "New page" Save is disabled with no explanation (title empty). L/LoopForm validates on touch/submit and keeps Save enabled; A/CommentComposer disables Post when empty with no reason; W/ProjectTag "Set" likewise. Three different validation philosophies.
14. Disabled-with-reason-only-in-title: W/WikiConversations.tsx:35-36 (Open disabled; reason only in `title`, invisible on touch and to keyboard users). A/ConversationsSection.tsx:35-43 silently renders unlinked text for a workspace that is not in the Agents list with no explanation. L/LoopsPane.tsx:200-215, L/HistoryCard.tsx:94, L/MemoryCard.tsx:53 disable buttons by `busy` (in-flight action or offline) with no text when merely in-flight.
15. Loading states are only plain text, in four punctuation styles ("Loading...", "Loading…", "Posting...", "Checking...", "Drawing diagram..."); there is no spinner or skeleton anywhere. L/LoopsList.tsx, L/MemoryCard.tsx, L/HistoryCard.tsx show nothing (or "No loops yet.") while loading, so first fetch looks like an empty state. W/WikiPane.tsx:73 / W/WikiGraph.tsx:48 / W/WikiCheck.tsx:42 loading divs lack `role=status`, and their error divs have no Retry (A/ArtifactsPane and L/ cards do).
16. Error semantics differ: A/ArtifactsList.tsx:140 and L/LoopsList.tsx:44 show errors with `role="status"`, wiki and artifact detail use `role="alert"`; L/MemoryCard.tsx:62 and L/HistoryCard.tsx:100 render an error message in the muted colour (`.muted`) rather than danger; A/ArtifactsPane.module.css:84-96 sticky error; W/WikiEditor.tsx:217 MUI Alert. No shared error component.
17. W/WikiList.tsx has no loading/empty/error state for the scope chips themselves: `scopes` empty renders an empty group; `loadScopes`/`loadPages` failure shows only "Loading pages..." forever (W/WikiTree.tsx:88) since errors aren't surfaced in the sidebar (error is only used by WikiPane).
18. Native `<select>` (A/ArtifactsPane.tsx:201, W/WorkspacePicker.tsx:26, W/WikiGraph.tsx:62) next to MUI `TextField select` (W/WikiEditor.tsx:187, W/WikiSearch.tsx:210, L/AmountInput.tsx:36): different looks (CSS border radius 6 vs MUI 8), different phone sizes, different dropdown behaviour. Native `<input type=search>` (A/ArtifactsList.tsx:129) vs MUI TextField elsewhere (also `.search` uses 8px radius and `--panel` bg).
19. Detail-pane header scales are all different: artifact h2 `1.1em`, wiki page h1 22px, loop h1 18px/650 weight, wiki graph h2 18px, wiki section h2 16px, loop card titles 11px uppercase letter-spaced 600, loop fieldset legends the same, ConversationsSection summary 13px/600. The loops folder is the only one using uppercase micro-headings and the only one using weight 650 (L/LoopsPane.module.css:21, :208; L/LoopGroup.module.css:17).
20. Pane padding and widths are inconsistent: artifacts 16px, wiki 16px, wiki conversation strip and ProjectTag 8px 22px (W/ConversationWiki.module.css:6, W/ProjectTag.module.css:7), loops 14-18px; loop form max-width 900 (L/LoopsPane.module.css:145), wiki editor unbounded two equal columns.
21. Breakpoints: 720px is the phone breakpoint, but A/ArtifactsPane.module.css:33 collapses at 899px; JS `useMediaQuery` strings differ in spacing (W/WikiEditor.tsx:11 vs W/ConversationWiki.tsx:24). The CSS and JS phone detection can drift.
22. Phone tap targets missed: A/ImageViewer Fit/100% buttons, L/LoopsPane header buttons (Edit, Pause, Run now, Delete: L/LoopsPane.tsx:200-215, no phone rule), loop-delete, remote-code and artifact-delete dialog buttons, `<summary>` elements in A/ConversationsSection, the inline LastRun workspace link (L/LoopsPane.module.css:125), the L/VarsEditor IconButton width, inline ArtifactRef links. Conversely the 40px rule is applied to non-interactive pills (`.tag`, `.scope`; W/WikiPageView.module.css:65-72), making them oversized.
23. Text-selection commenting (A/MarkdownViewer.tsx:215-216) listens to `mouseup`/`keyup`; on touch devices selection via long-press does not reliably produce either, so the "Comment" button may never appear; only the whole-artifact route works.
24. A/CommentPopover.tsx is a hand-rolled `role="dialog"` with z-index 1000 under MUI's 1300, no focus trap, no `aria-modal`, no backdrop, plus manual Esc and focus-return logic. It conflicts conceptually with MUI Popover (used in W/WikiSearch.tsx:146).
25. Icon glyph inconsistency: `✕` (A/AttachButton.tsx:57) vs `×` (L/VarsEditor.tsx:41); `▾ ▸` tree toggles use text glyphs while `<details>` uses the native marker; scope kind glyphs ◆ ▣ ⌂ ◎ (W/WikiList.tsx:17-20) and `●`/`○` online dots (L/LoopGroup.tsx:54) rely on font coverage (these code points are not in many UI fonts) and have no text alternative other than neighbouring text; offline state is conveyed by glyph shape and `opacity: .55` only (L/LoopGroup.module.css:8), with the note text below.
26. Terminology inconsistencies: Delete vs Remove vs Clear vs "removed"; Retry vs Reload vs Refresh; "Documents" (filter) vs "markdown" (kind) vs "Document" (aria) vs "Artifact"; "det." abbreviation (A/ArtifactsList.tsx:42) and "Detached" jargon; "not in the store yet" (A/ArtifactRef.tsx:100); "Whole paragraph" vs "whole artifact" (A/CommentComposer.tsx:56 vs A/ArtifactsPane.tsx:82); "Active"/"Paused" chip beside the Pause/Resume button; "ws machine memory set" CLI string in the UI (L/MemoryCard.tsx:71); the dialog "Run code on {env}?" vs the button "Run on {env}" vs the loop action "Run now" (the first two mean confirm saving a remote loop, not run it now).
27. A/ThreadList.tsx:69, :129 toast text "Thread resolved - see Resolved (n)" tells the user where the thread went, but reopening has "Thread reopened" and no location; reply success has no feedback; the Resolved section is a collapsed `<details>` that is not opened or scrolled-to.
28. A/ThreadList.tsx:119 `aria-label="Reply to {thread.id}"` leaks an internal id and is not meaningful to a screen reader user; W/WikiConversations.tsx and A/ConversationsSection.tsx duplicate the "conversations of this item" idea with different markup (`h2` + list + Open button vs `<details>` + link rows), different heading levels and different open-agent mechanisms (`sectionChosen("agents") + selected(entry.key)` at W/WikiConversations.tsx:41-42 vs `agentFocused + agentViewChosen("conversation")` at A/ConversationsSection.tsx:30-31 vs `sectionChosen("agents") + selected(workspace)` in L/).
29. Colour-only cues: graph nodes by scope kind (W/WikiGraph.module.css:62-76), missing nodes (dashed outline), `.stale` pill colour, `[data-offline]` opacity, the Chip colours for run status (the label is also shown, OK).
30. Mermaid is initialised with `theme: "default"` (W/MermaidDiagram.tsx:57), a light diagram on a dark app; the diagram is an `<img>` (alt "Diagram"; the diagram's text is not accessible) on a transparent background, so the dark-on-light text can become unreadable on the dark panel.
31. A/ArtifactsList.tsx:82-92 attaches a window-level `paste` handler while the list is mounted; any pasted image (including into other fields while the Artifacts section is open) is uploaded as an artifact and the default paste is blocked. There is no on-screen hint that paste uploads except in the empty state and drag overlay text.
32. W/WikiSearch.tsx:191 Search button is not disabled for an empty query, and the "Syntax" help is in a Popover that holds a table of 14 rows at fixed `max-width: 520px` (W/WikiSearch.module.css:66), which is not constrained to the viewport on a 360px phone (no phone rule for `.help`).
33. W/WikiGraph.tsx:84 the SVG has fixed pixel width (800 x zoom) inside a scrolling viewport; on phone the graph scrolls both ways with no pinch-zoom guidance and the zoom buttons (Zoom in, Zoom out, Reset zoom) are textual; the svg has no `role="img"`/title or textual alternative (the nodes are individually focusable but their order is the layout order).
34. A/ArtifactsPane.tsx:229 `error === null && (artifact === null || content === null)` loading `<p>` plus `ArtifactBody` unmounts on error; during revision switching the old body disappears and shows "Loading r{n}..." text (layout jump); no skeleton.
35. L/LoopsList.tsx:47-62 vs L/LoopGroup.tsx:58-65: offline reasons duplicated (the same "Loops on {env} don't run while it is offline; missed runs are skipped, not made up" sentence appears in L/LoopGroup.tsx:60 and L/LoopsPane.tsx:219), and per-env error text (LoopsList :43-47) plus group notes can show several muted/danger lines stacked above the list.
36. L/LoopsPane.tsx:230-238 hides Memory and History behind a single "History and memory" card showing the offline `reason` only; no retry or last-known data.
37. L/MemoryCard.module.css:81-117 and L/HistoryCard.module.css:132-144 handle the phone layout with different strategies (stacked grid rows vs wrapped flex), and neither table has a column header on phone (`thead` hidden), leaving unlabelled "Key / Value / Updated" fields in grid slots.
38. L/LoopsPane.tsx:32 `new Date(...).toLocaleString()` plus relative `until(...)` produce long strings (e.g. "12/2/2026, 3:04:05 PM (in 2h)"), shown without a timezone; the history shows both absolute and relative (L/HistoryCard.tsx:48). Other screens (artifacts, wiki) show only relative ages ("Updated 2h ago"), so time formats are mixed.
39. L/HistoryCard.tsx:46 Chip uses MUI colour semantics (`success`, `error`, `info`, `warning`, `default`) while the app also has `--status-*` tokens used elsewhere (ConversationsSection `.env` uses `--status-running`, graph uses `--status-needs-input`). Two status colour systems coexist.
40. No `prefers-reduced-motion` handling is needed in this slice's own CSS (no animations), but MUI's default transitions/ripple remain active everywhere; the design system should decide the motion policy since the slice has none to follow.
