# Navigation

Sections, where actions live, keyboard shortcuts and focus. Fixes audit
A3, A10–A20, A76.

## Sections

There are nine sections, in this order: Inbox, then the eight of ADR 0031:
Agents, Repos, Reviews, Loops, Artifacts, Wiki, Stats, Settings (Settings
pinned to the bottom of the rail). Each section is a list column plus a
detail pane plus top-bar actions (`SectionView` in App.tsx). Inbox has no
top-bar actions: only agents add items.

| Surface | Wide / compact | Phone |
|---|---|---|
| Section switcher | Rail, 72px, icon + label, count badge (Inbox: open items that aren't quiet; Agents: needs input; Reviews: to review) | Bottom navigation: Inbox, Agents, Reviews, Loops, More ([layout](layout.md#phone-720px-and-below)) |
| Current section | `aria-current="page"` on the rail item, accent bar | Highlighted slot |
| Section actions | Top bar, right | List screen: top bar. Detail screen: pane header `⋯` |
| Item actions | Pane header | Pane header (primary) + `⋯` |

## Where an action goes

| Kind | Placement | Style | Example |
|---|---|---|---|
| The one thing most people do here | Visible, rightmost in the pane header | Contained (primary) | `Attach`, `Review`, `Run now`, `Edit` |
| Frequent, harmless | Visible, left of the primary | Text or outlined, ≤3 on wide, ≤2 on compact | `Stop`, `Open ▾`, `Fetch` |
| Rare | Overflow menu `⋯` | Menu item | `Rename`, `Hide`, `Copy reference` |
| Destructive | Overflow menu, last, after a divider | Menu item in `--color-danger` text, opens a confirm | `Remove`, `Delete` |
| Bulk or section-wide | Top bar | Text, outlined or contained | `New agent`, `Fetch all`, `Restore stopped` |

Rules:

1. At most one contained (primary) button per pane header and one in the top bar. Apple's guidance: "Keep the number of prominent buttons to one or two per view"[^apple-buttons].
2. Never give the primary style to a destructive action[^apple-buttons-destructive]; destructive confirms use the danger style inside the dialog.
3. Overflow menus hide things users may not find[^nng-menus], so anything used several times a day stays visible on wide screens.
4. When the pane header runs out of room (compact, phone), secondary actions move into `⋯` in reverse priority order; the primary never moves. Each pane declares its order in one array so wide, compact and phone always agree (audit A20: today the phone menu and desktop row disagree).
5. A menu with one item is not a menu: show the item as a button (ReportView "More filters", FindingRow "Act again").
6. Disabled actions stay in place with a visible reason ([feedback](feedback.md#disabled-states)). Actions that can never apply here (desktop-only on web) are not rendered.
7. A label that opens a dialog, menu or another view ends with `…` ("Rename…", "Review with options…", "Watched repos…")[^apple-ellipsis]. `▾` icons mark menu buttons instead of `…`.

### Selection mode

The Agents list can select several agents to resume or remove them at once (ADR 0090, design.md §3).

- **Entry points:** the `Select` text button in the All agents heading (desktop and phone); Ctrl/⌘-click a row (starts the selection with that row); Shift-click a row (starts it with the rows from the open row to the clicked one).
- **In the mode:** a click, tap, Space or Enter on a row toggles it and does not open the agent. Ctrl/⌘-click toggles; Shift-click selects every row on screen between the last toggled row (or the open row) and the clicked one. ↑ ↓ Home End ← → move focus and expand or collapse as they do today, without changing the selection.
- **A parent brings its subtree.** Toggling a row applies to it and all its descendants (children, grandchildren, …), hidden, filtered-out and collapsed ones included, never to its ancestors or siblings. Unchecking a child leaves its parent checked, and a parent stays checked, never indeterminate, when some descendants are unchecked. Ctrl/⌘-click, Shift-click, ranges and Select all bring descendants too; Retry does not.
- **Select all** selects every matching row on screen and all their descendants; dimmed context rows are left out but can be toggled one by one. **Clear** empties the selection and stays in the mode. **Done** or **Esc** leaves the mode and clears it. Esc does nothing while a dialog or menu is open, or in a text field.
- **What stays selected.** When the rows on screen change (search, filters, Show hidden, collapsing a parent, a refresh), a selected row is kept when it is on screen or when a selected ancestor that is itself kept holds it. Any other selected row is dropped. So a hidden child chosen through its parent stays; an agent chosen on its own and then filtered out is dropped.
- **Showing what is selected.** The count reads `{N} selected`, or `{N} selected ({M} not shown)`. The bulk bar has a closed `Selected agents` disclosure that lists every selected agent, with `under {parent}` and `not shown`; a checkbox in it unchecks the agent and its descendants. A checked parent row shows `{k} of {m} children selected` (`{m} children selected`, `1 child selected`).
- **Needs input** is hidden while selecting, so each agent is one row.
- **Phone:** the same controls; the whole row is the tap target, and the bar sits above the bottom navigation.
- No shortcut row is added: the Esc row in the table above already covers leaving the mode.

### Action priority per pane

Listed highest first. The first is the primary; the next ones stay visible
on wide screens until the limit; the rest are in `⋯`.

| Pane | Primary | Visible secondary | Overflow (`⋯`) |
|---|---|---|---|
| Inbox question | `Send` | the question's options; `Open session` while the answer is held | — |
| Inbox approval request | `Open agent` | — | — |
| Agent | `Attach` / `Resume` | `Open ▾` (Open in Editor, Open folder, Open terminal), `Stop` | `Detach`, `Rename…`, `Hide` / `Unhide`, `Stop runner`, divider, `Remove…` |
| Shell (orphan) | — | — | `Close` |
| Repo | `New agent…` | `New shell…`, `Fetch` | `Copy cache path`, divider, `Remove…` |
| Pull request | `Review` / `Review again` | `Ask Claude`, `Open on {forge}` | `Review with options…`, `Dismiss` / `Restore`, `Open agent` |
| Loop | `Run now` | `Pause` / `Resume`, `Edit` | divider, `Delete…` |
| Artifact | `Comment on the whole artifact` | `Copy reference` | divider, `Delete…` |
| Wiki page | `Edit` | `Graph` | `Move…`, divider, `Delete…` |
| Wiki (top bar) | `New page` | `Search`, `Sync` (global scope only) | `Graph`, `Check` |
| Reviews (top bar) | — | `Check now`, `Review a pull request…` | `Watched repos…` |

On a phone the Reviews top bar is one row: `Review a pull request…` is an icon
button with that name, `Check now` moves into `⋯`, and the watched-repos status
is read aloud but not shown. The pull request pane takes two lines for its
title, and shows the status, `Added by URL`, `Merged` or `Closed`, and the
isolation note under the header, which hides its tags there.

The view switch of an agent (Conversation, Terminal, Shell) is not an
action: it is a `Tabs` control under the pane header ([components](components.md#tabs-and-segmentedcontrol)).

## Keyboard shortcuts

`Mod` is ⌘ on macOS and Ctrl on Windows and Linux. Labels in tooltips and
the help use the platform's symbol (`Kbd` component).

| Keys | Action | Where | Status |
|---|---|---|---|
| Mod+1 … Mod+8 | Go to Agents … Settings, in rail order after Inbox | Anywhere | Existing; **fix**: today ⌘ only (Rail.tsx:105), so Ctrl does nothing on Windows and Linux |
| Mod+9 | Go to Inbox (first in the rail; Mod+1 … Mod+8 keep their sections) | Anywhere | **New** |
| Mod+B | Show or hide the list column | Wide and compact; not in inputs or the terminal | Existing |
| ↑ / ↓ | Previous / next item; selection follows | Any list or tree with focus | Existing in Reviews and Repos lists; **extended** to every list for consistency |
| Home / End | First / last item | Lists and trees | **New** (part of the listbox and tree patterns) |
| ← / → | Collapse / expand, or move to parent / first child | Trees (Agents, Wiki) | **New** (tree pattern) |
| Enter / Space | Open or toggle the focused item | Lists, disclosures | Existing |
| c / f / s | Decide Comment / Fix / Skip on the focused finding | Findings | Existing (ReportView.tsx:264) |
| 1 … 9 | Choose suggestion n | Expanded finding | Existing |
| Backspace | Clear the decision | Findings | Existing |
| Esc | Close the open menu, popover, drawer or dialog; clear a non-empty search box; clear a multi-selection | Anywhere | Existing |
| Enter / Shift+Enter | Send / new line | Reply box (desktop). On phone Enter is a new line | Existing |
| Mod+Enter | Submit | Any dialog with a multi-line field (Post a review, Fix, Memory, Profile, Role, Wiki editor) | **New**: today these have no keyboard submit (audit A17) |
| / | Focus the list's search box | Sections with a search box | **New**: one key to filter long lists |
| ? | Open the keyboard shortcuts panel | Anywhere | **New**: today the review shortcuts are undiscoverable (audit A12, A13) |
| Arrows, Shift+arrows, Home, End, Enter | Resize, collapse, restore | Focused splitter | **New** (window splitter pattern) |

Rules:

1. One hook, `useShortcut(keys, handler, options)` in `desktop/src/ui/shortcuts.ts`, registers every global shortcut, so the `?` panel lists them from one table.
2. Single-key shortcuts (`c`, `f`, `s`, digits, `/`, `?`) are ignored when focus is in an `input`, `textarea`, `select`, `[contenteditable]`, `.xterm` or an open menu, and when Ctrl, Alt or Meta is held.
3. Mod shortcuts work in inputs, but never in `.xterm` except Mod+1–9 and Mod+B.
4. In a browser tab, the browser may keep Mod+1–9 for its own tabs. The rail tooltip still shows them; the installed app (PWA) and the desktop app get them. See [open questions](../design/ui-ux/README.md#open-questions).
5. Every shortcut has a visible alternative (button, menu item). Shortcuts are never the only way.
6. The shortcuts panel is a right `Drawer` (non-modal), reachable from `?` and from Settings › About › "Keyboard shortcuts".

## Focus management

| Moment | Focus goes to |
|---|---|
| Page load | The first rail item. A "Skip to content" link is the first tab stop and is visible on focus |
| Section change | Stays on the rail item (or bottom navigation slot) |
| Selecting a list row | Stays on the row |
| Phone: list → detail | The pane title (`h1`, `tabIndex={-1}`) so screen readers announce it |
| Phone: Back | The row that was open |
| Dialog opens | Its first field (`autoFocus`). For a confirmation, the Cancel button |
| Dialog closes | The element that opened it. If that element is gone (item removed), the next row in the list, else the list itself, else the pane title |
| Menu item chosen that opens a dialog | The dialog; on close, the menu's button (not the unmounted item) |
| Drawer or popover closes | Its trigger |
| Toast appears | Nowhere: toasts never take focus. Their actions are reachable in the "Notifications" region (tab order after main content) |
| Item deleted from the detail pane | The next item in the list (selected), else the list |

Rules:

1. Lists and trees use roving `tabIndex`: one tab stop per list (audit A14). Buttons inside a row are reached with ← / → or are moved to the detail pane.
2. Every focusable element shows the focus ring from [accessibility](accessibility.md#focus).
3. Sticky headers, footers and toasts must not cover the focused element (WCAG 2.4.11): scroll containers set `scroll-padding-top` and `scroll-padding-bottom` to the heights of their sticky parts.
4. `aria-current="page"` for the current section; `aria-selected` inside `role="listbox"` / `role="tree"`; never `aria-current="true"` on list rows (audit A19).

## References

[^apple-buttons]: Apple, "Buttons," Human Interface Guidelines. <https://developer.apple.com/design/human-interface-guidelines/buttons> (accessed 2026-12-02). "Keep the number of prominent buttons to one or two per view."
[^apple-buttons-destructive]: Same source. "Don't assign the primary role to a button that performs a destructive action, even if that action is the most likely choice."
[^apple-ellipsis]: Same source. "Append a trailing ellipsis to the title when a push button opens another window, view, or app."
[^nng-menus]: Nielsen Norman Group, "Designing Effective Contextual Menus." <https://www.nngroup.com/articles/contextual-menus/> (accessed 2026-12-02). "Because the default view of a contextual menu is usually hidden, users may not know it is available, or how to access it."
