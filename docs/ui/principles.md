# Principles

Five rules every UI change follows. When two collide, the earlier one wins.

## 1. No feature loss

The overhaul changes how things look and where they live, not what the app
can do.

- Every action, field and piece of information that exists today stays reachable on desktop **and** on phone. Moving an action into an overflow menu, a disclosure or the detail pane is fine; deleting it is not.
- An input or output may be removed only when it is redundant: the same action or fact is already one tap or click away in the same view. Say which one in the PR.
- The [audit](audit.md) inventory is the checklist: a PR that touches a screen ticks every item of that screen in its description.

## 2. Dense by default, detail on demand

Users are technical and run many agents at once. Show a lot, then let them
open more. Progressive disclosure "defers advanced or rarely used features
to a secondary screen, making applications easier to learn and less
error-prone"[^nng-pd]; interfaces "should not contain information that is
irrelevant or rarely needed"[^nng-heuristics-8].

| Level | Holds | Example |
|---|---|---|
| Row | Name, status, one summary line, at most 2 badges | Agent row: dot, name, environment, age, last step |
| Pane header | Title, status, the primary action, 2–3 secondary actions, overflow | Agent: name, status, `Attach`, view tabs, `⋯` |
| Expanded details | Every remaining fact, collapsible, remembered per section | Agent details: path, session, scope, children |
| Overflow menu | Rare and destructive actions | Rename, Hide, Remove |
| Dialog | Only destructive confirmations and blocking flows | Remove agent |

Defaults: lists 32px rows, body 13px, desktop panes show details expanded
unless the user collapsed them before; phones start collapsed.

## 3. One app on web and desktop

The web app (Workspace Online) and the Tauri app share one frontend and must
look and behave the same. "Users should not have to wonder whether
different words, situations, or actions mean the same thing"[^nng-heuristics-4].

- Same tokens, components, words, shortcuts (Ctrl on Windows and Linux, ⌘ on macOS) and layout on both.
- A desktop-only capability (Open in Editor, Open folder, tray) is hidden on web, never shown disabled; its container (menu, button group) disappears when empty (audit A111).
- A web-only capability (Log out, browser notifications, connection state) lives where a desktop user would not miss it: Settings › About, Settings › Notifications, the top bar status.
- Platform checks go through `platform.ts` (`isWeb()`); components never test `__TAURI_INTERNALS__`.

## 4. Every action gives feedback

"The design should always keep users informed about what is going on,
through appropriate feedback within a reasonable amount of
time"[^nng-heuristics-1]. No silent success, no silent failure.

- Each action shows a pending state within 400ms, then a result. The rules for which kind (inline, toast, banner) are in [feedback](feedback.md).
- A disabled control always says why, in visible text, not only in a tooltip.
- An empty view says what would appear there and offers the action that creates it.

## 5. Phone parity

People run agents from their phones. A phone is a full client, not a viewer.

- Layout follows [layout › phone](layout.md#phone-720px-and-below).
- Tap targets are 44px (never below 40px); nothing depends on hover; nothing needs a keyboard shortcut.
- Same information as desktop, possibly one tap deeper. Nothing is hidden without a way to reveal it (audit A86).
- Test every change at 390 × 844 ([checklist](checklist.md)).

## References

[^nng-pd]: Jakob Nielsen, "Progressive Disclosure," Nielsen Norman Group. <https://www.nngroup.com/articles/progressive-disclosure/> (accessed 2026-12-02). "Progressive disclosure defers advanced or rarely used features to a secondary screen, making applications easier to learn and less error-prone."
[^nng-heuristics-1]: Jakob Nielsen, "10 Usability Heuristics for User Interface Design," Nielsen Norman Group. <https://www.nngroup.com/articles/ten-usability-heuristics/> (accessed 2026-12-02). "The design should always keep users informed about what is going on, through appropriate feedback within a reasonable amount of time."
[^nng-heuristics-4]: Same source. "Users should not have to wonder whether different words, situations, or actions mean the same thing."
[^nng-heuristics-8]: Same source. "Interfaces should not contain information that is irrelevant or rarely needed."
