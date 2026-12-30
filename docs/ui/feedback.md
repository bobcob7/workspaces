# Feedback

Every action shows that it started, then whether it worked. Fixes audit
A32–A49.

## Which channel

| Situation | Channel | Example |
|---|---|---|
| A field is invalid | Inline, under the field | "Name can't contain spaces" |
| A form submit failed | Inline `Alert` above the form's buttons; the form stays open | Post a review failed |
| A region failed to load | `ErrorState` in that region, with `Retry` | Report couldn't load |
| An autosaved setting saved or failed | Inline `SaveStatus` next to the control | "Saved" / "Couldn't save. Retry" |
| An action's result is visible where the user is | The change itself, plus a polite announcement | Row moves to "Dismissed" |
| An action's result is elsewhere or in the background | Toast | "Started agent fix-login" with `Open` |
| A reversible action | Toast with `Undo` | "Hid fix-login" · Undo |
| An action failed and no form is open | Error toast (stays until dismissed), plus the item shows its error state if visible | "Couldn't stop fix-login: the environment is offline." |
| A lasting condition of a section or the app | Banner at the top of that section or pane | Environment offline, connection lost, `gh` missing, review out of date |
| Something needs the user while the app is in the background | OS notification (tray, web push), as today | Agent needs input |

Primer: "InlineMessages are placed near the action they are related to"
and banners go "at the top of the page or section they are related to, but
still within the body content"[^primer]. NN/g: a toast "would be a bad way
to implement an error message"[^nng-toast], because "passive notifications
can easily be missed"[^nng-missed]. So errors never rely on an auto-hiding
toast.

## Inbox and questions

| Situation | Feedback |
|---|---|
| An agent has an open question | Banner above its terminal and conversation: "Waiting for answer", the title on one line, `Answer`. Several: "Waiting for answer (3)", and `Answer` opens the oldest. Not dismissible |
| A blocked action | The same banner: "Claude Code blocked an action", `Review` opens the newest, the only one that can still be allowed. Several: "Claude Code blocked an action (2)". Not dismissible; an action leaves it once it is allowed, or once `Dismiss` on its card marks it read. When the newest one's approval may already have reached Claude, the banner says "A blocked action may have run, check the session", its card says to check the session before doing anything, and its row says "May have run, check the session" |
| Sending an answer | Options, field and `Send` are all disabled; `Send` shows its spinner |
| Answered | The card shows the answer and "Not picked up yet" or "Not delivered yet" (with `Open session`); nothing once read |
| The agent ended with a question open | The card has no options or field: "This agent has ended. It won't see an answer." and `Dismiss`, which only the person can use. Typed text stays, disabled, with "Your text wasn't sent." A failure says "Couldn't dismiss the question: …" and keeps the card. Once dismissed: "You dismissed this question." The waiting banner leaves it out |
| The agent ended before reading an answer | "This agent has ended. It won't see your answer." in place of the delivery. The list row says "Agent ended" |
| The agent ended with a blocked action open | The card says "This agent has ended." in place of why it can't be allowed, with only `Dismiss` |
| The agent has no terminal (`claude-headless`, `ws`) | `Open session` reads `Open agent`, which opens the conversation and doesn't attach. A blocked action says "This agent has no terminal, so the action can't be allowed from here. Send the agent a message to tell it what to do." The conversation shows no `Attach` and nothing about a terminal |
| Already answered, or withdrawn, while open | An inline alert says what happened; the typed text is kept |
| A link to an item that isn't in the feed | The item is read by itself and shown. When `ws` no longer has it: "This item is no longer here". Another failure: "Couldn't load the item", with `Retry` |
| The feed's last call failed | Warning banner in the list; the last items stay |
| This `ws` has no feed | The list says "ws needs upgrading" |
| Claude shows a dialog | The reply box is disabled, with the reason as visible text and an `Open terminal` button |

No toast for a new item: the badge and the OS notification announce it.

## Toasts

One system, `ToastHost` (PR 3, [components](components.md#toast)), replaces
the single MUI `Snackbar` in App.tsx. Call sites keep dispatching
`noticeShown`; its payload grows and the slice keeps a queue instead of one
slot.

```ts
interface Notice {
  readonly severity: "info" | "success" | "warning" | "error";
  readonly message: string;                 // one sentence, ≤ 100 characters
  readonly action?: NoticeAction;           // existing: link or agent; label is a verb
  readonly undo?: UndoAction;               // shows an "Undo" button
  readonly key?: string;                    // same key replaces the visible toast instead of stacking
}

/** Serializable: ToastHost maps kind to the thunk to dispatch, in one switch. */
type UndoAction =
  | { readonly kind: "unhide" | "hide" | "restorePr" | "resumeLoop" | "reopenThread"; readonly target: string }
  | { readonly kind: "restoreMemory"; readonly target: string; readonly value: string };
```

| Property | Rule |
|---|---|
| Placement, desktop (≥721px) | Bottom-right. `right: var(--space-4)`; `bottom: calc(var(--space-4) + 24px)` (above the status bar). Width `--toast-width` 360px |
| Placement, phone | Bottom-centre. `left` and `right: var(--space-3)`; `bottom: calc(var(--bottom-nav-height) + env(safe-area-inset-bottom) + var(--space-2) + var(--composer-height, 0px))`. The reply box sets `--composer-height` on the app root while it is shown, so toasts never cover it |
| Stack | Newest closest to the screen edge, older ones above it, `--space-2` apart. Desktop shows at most 3 (`--toast-max-stack`); phone shows 1. Extra toasts wait in a queue and appear as visible ones leave |
| Duplicates | A toast with the same `key`, or the same severity and message as a visible one, does not stack: the visible one restarts its timer and shows "×2", "×3" |
| Durations | info and success 4 s; warning 6 s; any toast with an action or `Undo` 6 s; **error: no auto-hide**, stays until dismissed |
| Timer | Pauses while the pointer is over the stack, while focus is inside it, and while the page is hidden (`document.visibilityState`) |
| Dismiss | Every toast has a close `IconButton` (label "Dismiss", 32px desktop, 44px phone). Esc dismisses the newest when focus is in the stack |
| Action | At most one action button plus `Undo`, text style, verb label ("Open", "Retry", "View on Forgejo"). Material: "Each snackbar may contain a single action, neither of which may be 'Dismiss' or 'Cancel'"[^m1-snackbar] |
| Look | `--color-surface-raised`, 1px `--color-border`, `--radius-lg`, `--shadow-2`; severity icon 20px in the severity colour; text `--color-text` Body role. Not a filled colour block (today's filled `Alert`) |
| Motion | Enter: opacity + 8px rise, `--duration-moderate`, `--ease-enter`. Exit: `--duration-base`, `--ease-exit` |
| Layer | `--z-toast` (1400), above dialogs, below tooltips |
| Accessibility | Two live regions stay mounted from start-up and get the message text when a toast appears: `<div role="status">` (implicit `aria-live="polite"`[^mdn-status]) for info, success and warning, and `<div role="alert">` for errors. The visible stack is `<section aria-label="Notifications">`, after `<main>` in tab order. Toasts never take focus (WCAG 4.1.3[^wcag-status]) |
| Not for | Validation, form errors, anything the user must read later, lasting conditions (use a banner) |

Material allows one snackbar at a time[^m1-snackbar]; we allow 3 on desktop
because agents finish in the background in parallel, and Carbon stacks
toasts the same way[^carbon]. Errors persist because Carbon's actionable
notifications "persist until a user dismisses them"[^carbon].

### Toast wording

- Success: past tense, object named: "Started agent fix-login", "Deleted page Setup", "Posted the review".
- Error: "Couldn't {verb} {object}: {reason in plain words}." The raw backend text goes into a "Details" disclosure inside the toast (audit A37).
- Same severity for the same kind of action everywhere: create, start, post, save → `success`; stop, remove, hide, restore → `success` too (they worked). `info` is for "nothing to do" outcomes ("No stopped agents to restore", "fix-login is already reviewing it") (audit A36).

## Loading

Timings follow NN/g's response-time limits: about 1 s keeps the flow of
thought[^nng-response], under 1 s no indicator is needed, 2–10 s a spinner or
skeleton, over 10 s a progress bar[^nng-skeleton].

| Case | Show | Delay | Notes |
|---|---|---|---|
| First load of a list or pane | `Skeleton` rows matching the layout (3–8 rows at `--row-height`), static, no shimmer | 400ms | Then, once shown, at least 500ms so it doesn't flash |
| First load of a small region (card, dialog body) | `Spinner` 24px centred, with "Loading {thing}" as its accessible name | 400ms | |
| Button action | MUI `Button` `loading` prop: 16px spinner, label kept, width unchanged, `aria-busy` | 0 | Replaces "Starting…" labels and the mix of styles (audit A46) |
| Refresh after a user action | Keep the old content; 2px indeterminate `LinearProgress` at the top of the region | 400ms | Never blank the content |
| Background polling (4 s agents, 10 s loops, 15 s stats) | Nothing | — | The top-bar refresh spinner goes (audit A45). Where freshness matters, show "Updated 14:02" in Meta |
| Polling failing | After 3 failed polls in a row: warning banner "Couldn't refresh since 14:02. Retrying." with `Retry now` | — | Stats today hides poll errors (audit A42) |
| Long task with known progress (clone, upload) | Determinate `ProgressBar` + "Cloning owner/repo… 40 %" | 0 | |
| Long task with unknown progress over 10 s | Inline status text that updates ("Waiting for the review agent… 1 of 4 profiles submitted") | — | |

Only two spinner sizes: 16px and 24px. Every spinner has an accessible
name. No "Loading..." text without an indicator; the ellipsis is always `…`.

### Bulk actions

A bulk run (several agents resumed or removed, ADR 0090) shows its progress in the Agents list's bulk bar, not in a dialog:

- a determinate `ProgressBar` and the text `{verb}… n of N` (`Resuming…` or `Removing…`), with `Stop`; a resume names the current agent: `Resuming… 2 of 5 · {name}`, and runs children before their parents;
- each running row shows a 16px spinner labelled with its name; a failed row gets the `failed` danger tag and a cancelled one the `not started` tag;
- one result toast at the end, with the wording and actions in [design.md §4](../design/bulk-agent-actions/design.md#4-bulk-runner-t5): an error toast stays until dismissed and offers `Retry`, and its `Details` lists one line per failure, plus `{child} failed before its parent {parent} was resumed` (resume) or `{child} could not be removed and is now a top-level agent` (remove) when a parent went on after its failed child.

## Success

| Kind of action | Feedback |
|---|---|
| Create (agent, shell, repo, loop, page, profile) | Select and show the new item; toast "Started agent fix-login" with `Open` only if the user is elsewhere |
| Autosaved setting | `SaveStatus` next to the control: "Saving…" (Meta muted) → "Saved" with `Check` icon in `--color-success` for 2 s → nothing. Polite announcement "Saved" (audit A39) |
| Reversible state change (hide, dismiss, pause, resolve) | Change applies at once (optimistic); toast with `Undo`; on failure the change reverts and an error toast explains |
| Delete | Item disappears; focus moves to the next item; toast "Deleted page Setup" |
| Copy | The button's label becomes "Copied" with a `Check` icon for 1.5 s; polite announcement; no toast (audit A40) |
| Send (reply, comment) | Input clears; the sent item appears in the list; no toast |
| Switch, checkbox, select | The control's own state, set optimistically; reverts with an inline error on failure (audit A39) |

## Errors

| Where | Pattern |
|---|---|
| Field | `helperText` in `--color-danger` under the field, `aria-invalid="true"`, `aria-describedby` to the message. Validate on blur and on submit, not on every key |
| Form | Validate on submit; focus the first invalid field; inline `Alert severity="error"` above the buttons for server errors |
| Region | `ErrorState`: `Error` icon, "Couldn't load {thing}.", a "Details" disclosure with the raw message in mono, `Retry` button. `role="alert"` |
| Action without a form | Error toast that stays, with `Retry` when the action is safe to repeat |
| Lasting condition | Banner (`Alert` variant `banner`): full width of the pane, `--color-warning-subtle` or `--color-danger-subtle`, icon, one sentence, optional action. Not dismissible while the condition lasts |
| Connection (web) | Banner under the top bar: "Disconnected. Reconnecting in 8 s…" with `Reconnect now`; on expiry of the session, the login page shows "Your session ended. Log in again." (audit A44) |

Never: an error in muted text (audit A41), an error with `role="status"`,
the same error as both toast and inline (audit A38), a raw stack or CLI
command as the only text.

## Empty states

`EmptyState`: Section-title heading, one sentence, one primary action,
optional secondary link. Centred in the region, `--space-10` top padding,
max width 360px. Kinds:

| Kind | Heading | Action |
|---|---|---|
| Nothing yet | "No agents yet" | The create action (`New agent…`) |
| No results | "No agents match" + the active filters in words | `Clear filters` |
| Nothing selected | "Select an agent" | On wide screens, the section's create action as a secondary button |
| Not set up | "Watch a repo to see its pull requests" | The setup action (`Watched repos…`) |
| Unavailable | "Loops on mini are offline" | None, or `Retry` |

Required copy for the existing empty states (audit A47):

| Place | Heading | Sentence | Action |
|---|---|---|---|
| Inbox list | Nothing in the inbox | When an agent asks or tells you something, it shows here. | |
| Agents list | No agents yet | Start an agent or a shell in a new workspace. | `New agent…` |
| Agents detail | Select an agent | Or start a new one. | `New agent…` |
| Repos list | No cached repos yet | Repos are cached when a workspace first uses them. | `Add repo…` |
| Reviews | Watch a repo to see its pull requests | | `Watched repos…`, `Review a pull request…` |
| Reviews list, filtered | No pull requests match | | `Clear filters` |
| Loops | No loops yet | A loop starts an agent on a schedule. | `New loop…` |
| Artifacts | No artifacts yet | Upload a file, drop one here, or paste an image. | `Upload…` |
| Wiki scope | No pages in this scope yet | | `New page…` |
| Settings tables (hosts, endpoints, models, roles, profiles, owners) | No {things} yet | One sentence on what they are for. | `Add {thing}…` |
| Memory | Nothing remembered yet | Runs write here. | `Add memory…` |
| History | No runs yet | | `Run now` |

## Disabled states

A tooltip is not enough: there is no hover on touch, and keyboard users
can't focus a disabled button[^nng-tooltip].

1. **Forms don't disable submit for validation.** Submit is enabled; clicking it validates and shows field errors (as LoopForm does today). Exception: single-field composers (Send, Post comment) are disabled while empty; the placeholder says what to type.
2. **State-based reasons are visible text.** When actions are disabled because of state (environment offline, report still running, agent stopped), show one `DisabledReason` line under the action group: `Info` icon + Meta text in `--color-text-muted`, e.g. "mini is offline, so these actions are unavailable until it reconnects." Each disabled control gets `aria-describedby` pointing at it (audit A48).
3. **Menu items** that are disabled show the reason as a second line inside the item.
4. **Busy** is not disabled-with-a-reason: use the `loading` state.
5. Never disable with no reason at all (audit A49). If no reason fits in a line, hide the control and explain in the pane.
6. A desktop-only action on web is not rendered at all ([principles](principles.md#3-one-app-on-web-and-desktop)).

## References

[^primer]: GitHub Primer, "Notification messaging." <https://primer.style/product/ui-patterns/notification-messaging/> (accessed 2026-12-02). "InlineMessages are placed near the action they are related to." "Banners are placed at the top of the page or section they are related to, but still within the body content."
[^nng-toast]: Nielsen Norman Group, "Indicators, Validations, and Notifications: Pick the Correct Communication Option." <https://www.nngroup.com/articles/indicators-validations-notifications/> (accessed 2026-12-02). A toast "would be a bad way to implement an error message, be it validation or otherwise."
[^nng-missed]: Same source. "Passive notifications can easily be missed, since they require no user action."
[^m1-snackbar]: Google, "Snackbars & toasts," Material Design. <https://m1.material.io/components/snackbars-toasts.html> (accessed 2026-12-02). "Show only one snackbar on screen at a time." "Each snackbar may contain a single action, neither of which may be "Dismiss" or "Cancel.""
[^carbon]: IBM, "Notification: Usage," Carbon Design System. <https://carbondesignsystem.com/components/notification/usage/> (accessed 2026-12-02). "Actionable notifications persist until a user dismisses them." "New toast notifications should appear at the top of the list"
[^mdn-status]: MDN, "ARIA: status role." <https://developer.mozilla.org/en-US/docs/Web/Accessibility/ARIA/Reference/Roles/status_role> (accessed 2026-12-02). "Elements with the role status have an implicit aria-live value of polite and an implicit aria-atomic value of true."
[^wcag-status]: W3C, "Understanding Success Criterion 4.1.3: Status Messages." <https://www.w3.org/WAI/WCAG22/Understanding/status-messages.html> (accessed 2026-12-02). "In content implemented using markup languages, status messages can be programmatically determined through role or properties such that they can be presented to the user by assistive technologies without receiving focus."
[^nng-response]: Jakob Nielsen, "Response Times: The 3 Important Limits," Nielsen Norman Group. <https://www.nngroup.com/articles/response-times-3-important-limits/> (accessed 2026-12-02). "1.0 second is about the limit for the user's flow of thought to stay uninterrupted, even though the user will notice the delay."
[^nng-skeleton]: Nielsen Norman Group, "Skeleton Screens 101." <https://www.nngroup.com/articles/skeleton-screens/> (accessed 2026-12-02). "If a page takes less than 1 second to load, skeleton screens or spinners aren't necessary" "progress bars are strongly recommended for any page that takes longer that 10 seconds to load"
[^nng-tooltip]: Nielsen Norman Group, "Tooltip Guidelines." <https://www.nngroup.com/articles/tooltip-guidelines/> (accessed 2026-12-02). "Users shouldn't need to find a tooltip in order to complete their task."
