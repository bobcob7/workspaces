# Disclosure: panels, drawers and dialogs

How to show more without leaving the page. Today 36 dialogs are modal
(audit A21); most block nothing. Fixes audit A21–A31.

## The rule

**Only destructive confirmations and truly blocking flows use a modal
dialog.** Everything else opens in place.

NN/g: use modal dialogs "for important warnings, as a way to prevent or
correct critical errors", but "do not use modal dialogs for nonessential
information that is not related to the current user flow", and avoid them
"for complex decision making that requires additional sources of information
unavailable in the modal"[^nng-modal].

## The patterns

| Pattern | What it is | Use when | Don't use when | Primitive |
|---|---|---|---|---|
| Disclosure | A header row with a chevron that shows or hides a block below it, in place. Accordion = several in a column | Optional facts, advanced options, long text (task, thinking, tool output), older items | The hidden part holds the only copy of something the user must act on now | `Disclosure` |
| Inline editor | The value becomes a field in place; Enter or `Save` commits, Esc or `Cancel` reverts | Editing one or two values that are already on screen: a name, a token, a table row, a memory entry | More than 3 fields | `InlineEditor` |
| Inline panel | A bordered block that opens under its trigger and pushes content down, with its own `Save`/`Cancel` | Short forms (≤3 fields) tied to one place: add a host, move a page, paste fallback | The form needs the full width or a preview | `InlinePanel` |
| Pane view | The detail pane swaps to a form with a Back link and a sticky footer (`Cancel`, primary) | Long forms that edit the selected item: loop form (exists), wiki editor (exists), reviewer profile, agent role | Creating something from another section | `PaneView` (pattern) |
| Drawer | A side sheet from the right, 480px (640px "wide"), full height under the top bar; on phone a full-screen sheet. Light scrim on compact and phone, none on wide. The draft is kept when it closes | Create flows and decisions that need the page behind them visible: New agent, New shell, Post a review, Fix findings, Start review with options, Watched repos, Run details, Terminal text, keyboard shortcuts | Confirmations | `Drawer` |
| Popover | Anchored, non-modal bubble; closes on Esc, outside click or blur | A short form or help tied to a spot: new comment on a selection, search syntax | Anything over ~8 rows; on phone use a bottom sheet | MUI `Popover` |
| Dialog (modal) | Centred, scrim, focus trapped | Blocking flows only: something must be decided before anything else makes sense | Everything else | `Dialog` |
| Confirm dialog | A small modal: question title, one-sentence consequence, `Cancel` + danger action | Irreversible or data-losing actions | Reversible actions: use a toast with `Undo` | `ConfirmDialog` |

## When to confirm

| The action | Do | Examples |
|---|---|---|
| Deletes data or work that can't be brought back | Confirm dialog | Remove agent (deletes the workspace), Remove several agents (one dialog for the whole selection; it names the unselected children that become top-level), Remove repo, Delete artifact, page, loop; Clear history, memory; Remove environment, Rotate CA, Remove token, Remove endpoint (holds a key), Reset profile or role |
| Runs code somewhere new | Confirm dialog | Run code on {env} (remote loop script) |
| Can be undone | No confirm; toast with `Undo` for 6 s | Hide, Dismiss PR, Pause loop, Resolve thread, Remove a host or owner from a list, Delete a memory key (Undo puts the value back) |
| Interrupts but can be resumed | No confirm; toast with the reverse action | Stop agent (`Resume`), Detach (`Attach`) |
| Bulk and harmless | No confirm; toast with the count | Restore stopped, Fetch all, Resume several agents |
| Lists what a bulk bar acts on | Disclosure in the bar, closed, not a modal | `Selected agents` (every selected agent, with `not shown` for rows off screen) |

## Confirm dialog anatomy

| Part | Rule |
|---|---|
| Title | A question naming the object: "Remove agent fix-login?" |
| Body | One or two sentences: what is lost, what stays. Bold the irreversible part. No CLI commands |
| Extra choices | Checkboxes only for real variants ("Keep the agents it started on this environment; they become top-level", unchecked by default) |
| Buttons | `Cancel` (text, left) and the verb (contained, danger, right): "Remove", "Delete page", "Clear history". Never "OK" or "Yes" |
| Initial focus | `Cancel` |
| Busy | The danger button shows its spinner (`loading`); both buttons disabled; Esc and backdrop do nothing |
| Result | Success: dialog closes, toast. Failure: the dialog stays open with an inline error `Alert` above the buttons and the buttons enabled again (audit A22) |
| Phone | Stays a small centred dialog, buttons 44px, stacked full width if they don't fit in one row |

## Rules for every pattern

1. **Never lose input.** A form keeps its values until it succeeds or the user discards them. A drawer or popover closed by accident reopens with the draft. Closing a dirty form asks "Discard changes?" with `Keep editing` and `Discard` in a `ConfirmDialog` (replaces `window.confirm`, audit A26).
2. **Busy forms can't be dismissed by accident.** While submitting, Esc, backdrop and Cancel do nothing (audit A23).
3. **Errors stay with the form**, inline, next to the field or above the buttons; never only in a toast.
4. **A blocking choice always has a safe way out.** The wiki conflict dialog gets a third button, `Keep editing`, which closes it and keeps the draft (audit A27).
5. **One-time secrets are blocking.** The enrolment code dialog ignores Esc and backdrop while the code is shown; only `Done` (after `Copy`) closes it (audit A28).
6. **Disclosure state is remembered** per section in `localStorage` (`ws.disclosure.<id>`) when the block is a pane section; finding and row expansions are not remembered.
7. **Disclosure header**: the whole header row is the button; chevron `ChevronRight` 16px on the left, rotated 90° when open; `aria-expanded`; `aria-controls` the body id; min height `--row-height`. One look everywhere (audit A29).
8. Phone: drawers and dialogs with forms are full screen; popovers become bottom sheets; inline editors and panels stay inline.

## Mapping every dialog

Audit ids from [audit › dialogs](audit.md#13-dialogs).

| Id | Today | Becomes | Notes |
|---|---|---|---|
| A21a | New agent dialog | Drawer | Draft kept; inline error stays (already good) |
| A21b | New shell workspace dialog | Drawer | Same drawer layout as New agent; waits for the result before closing |
| A21c | Rename workspace dialog | Inline editor on the pane title | `Rename…` in `⋯` starts it; Enter saves; on error stays in edit mode |
| A21d | Remove agent | Confirm dialog | Stays open until the result |
| A21e | Paste into the terminal | Inline panel above the terminal | Only appears when clipboard read fails |
| A21f | Terminal text | Drawer (wide) | Read-only, selectable, `Copy` |
| A21g | Add a repo to the cache | Inline panel at the top of the Repos list | Preview line and cloning progress inline |
| A21h | Remove repo | Confirm dialog | |
| A21i | Start review (edit before starting) | Drawer, opened by `Review with options…` | Esc blocked while starting |
| A21j | Post a review | Drawer (wide) | Findings stay visible behind it; Mod+Enter posts |
| A21k | Fix N findings | Drawer (wide) | Mod+Enter sends |
| A21l | Watched repos | Drawer | Switches update optimistically |
| A21m | Remove review agent | Confirm dialog | |
| A21n | Add / rotate environment | Dialog (blocking) | One-time code: Esc and backdrop disabled while shown |
| A21o | Remove / cancel environment | Confirm dialog | Buttons `Keep` → `Cancel`, danger verb |
| A21p | Rotate the CA | Confirm dialog | Danger style (today primary, audit A24) |
| A21q | Add / edit endpoint | Inline panel in the Endpoints table | Field-level errors |
| A21r | Add a model | Inline panel in the Models table | |
| A21s | Set token | Inline editor in the host row | |
| A21t | Reviewer profile editor | Pane view in Settings › Reviews | Sticky footer; dirty guard |
| A21u | Delete / reset profile | Confirm dialog | |
| A21v | Agent role editor | Pane view in Settings › Agent roles | |
| A21w | Remove / reset role | Confirm dialog | |
| A21x | Delete artifact | Confirm dialog | |
| A21y | New comment (custom `role=dialog`) | Popover on MUI `Popover` (`--z-modal`), bottom sheet on phone | Focus moves into it and returns to the selection |
| A21z | Delete wiki page | Confirm dialog | Busy state added |
| A22a | Move wiki page | Inline panel under the page header | |
| A22b | Wiki edit conflict | Dialog (blocking) | Adds `Keep editing` |
| A22c | Wiki project | Inline editor on the project chip | |
| A22d | `window.confirm` discard | Confirm dialog "Discard changes?" | Also guards section and mode changes |
| A22e | Delete loop | Confirm dialog | Stays open until the result |
| A22f | Run code on {env}? | Confirm dialog | Title "Save and allow this script to run on {env}?"; button "Save and allow" (audit A105) |
| A22g | Run details | Drawer | |
| A22h | Add / edit memory | Inline editor in the Memory table | |
| A22i | Clear history | Confirm dialog | |
| A22j | Clear memory | Confirm dialog | |

Count after the change: 14 confirm dialogs, 2 blocking dialogs, 8
drawers, 9 inline editors and panels, 2 pane views, 1 popover. Nothing is
lost: every form keeps every field.

### Collapsibles that already exist

| Today | Becomes |
|---|---|
| EntryPane details toggle ▴/▾ (EntryPane.tsx:337) and phone `Details` | `Disclosure` "Details", one state per width class, both remembered |
| ChildrenCard toggle (ChildrenCard.tsx:64) | `Disclosure` card header |
| Sidebar and wiki tree carets | Tree pattern with `ChevronRight` |
| `<details>` Task, Thinking, tool rows, Conversations, Resolved, TokenHelp | `Disclosure` (keeps native `<details>` semantics allowed if styled the same; chevron replaces the marker) |
| ReviewCard header (no glyph) | `Disclosure` |
| Dismissed group, Optional band | `Disclosure` group header |

## References

[^nng-modal]: Nielsen Norman Group, "Modal & Nonmodal Dialogs: When (& When Not) to Use Them." <https://www.nngroup.com/articles/modal-nonmodal-dialog/> (accessed 2026-12-02). "Use modal dialogs for important warnings, as a way to prevent or correct critical errors." "Do not use modal dialogs for nonessential information that is not related to the current user flow." "Avoid modal dialogs for complex decision making that requires additional sources of information unavailable in the modal."
