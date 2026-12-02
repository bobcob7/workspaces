# Accessibility

Target: **WCAG 2.2 level AA** on web and desktop, in every theme and scheme,
at desktop widths and at 390 × 844. Fixes audit A14–A19, A82–A98.

## Targets

| Criterion | What we require | How it is checked |
|---|---|---|
| 1.4.3 Contrast (Minimum) | Text ≥4.5:1 on every surface it can sit on, including hover and selected rows[^wcag] | `node docs/ui/contrast.mjs` ([contrast](contrast.md)) |
| 1.4.11 Non-text Contrast | Input borders, focus ring, button fills, status dots ≥3:1 against adjacent colours[^wcag-nontext] | Same script |
| 1.4.1 Use of Color | Status, errors and selection always have text or an icon too | Review |
| 1.4.10 Reflow | Usable at 320px wide without horizontal scroll, except tables, code, terminal and graphs | Checklist |
| 1.4.12 Text Spacing | No clipped text when line height is 1.5 and letter spacing 0.12em | Review |
| 2.1.1 Keyboard | Everything works without a pointer | Checklist |
| 2.4.3 Focus Order | DOM order = visual order; dialogs and drawers trap focus only when modal | Review |
| 2.4.7 Focus Visible | Every focusable element shows the focus ring[^wcag-fv] | Checklist |
| 2.4.11 Focus Not Obscured (Minimum) | Sticky headers, footers and toasts never fully cover the focused element[^wcag-fno] | `scroll-padding` rule ([navigation](navigation.md#focus-management)) |
| 2.5.7 Dragging Movements | Every drag (splitter, file drop) has a non-drag alternative (keys, Upload button) | Review |
| 2.5.8 Target Size (Minimum) | ≥24 × 24px everywhere[^wcag-target]; we go further on touch (below) | Checklist |
| 3.3.1 / 3.3.3 Error Identification and Suggestion | Errors in text next to the field, saying how to fix it | Review |
| 4.1.2 Name, Role, Value | Every control has a name; custom widgets have the right role and state | Unit tests with Testing Library `getByRole` |
| 4.1.3 Status Messages | Toasts, "Saved", search result counts announced without moving focus[^wcag-status] | Unit tests check the live region text |

## Focus

| Property | Value |
|---|---|
| Style | `outline: var(--focus-ring-width) solid var(--color-focus-ring); outline-offset: var(--focus-ring-offset);` |
| Inside lists, rows, tabs | `outline-offset: calc(-1 * var(--focus-ring-width))` so the ring isn't clipped by `overflow` |
| Selector | `:focus-visible` only. Never `outline: none` without this replacement (audit A16) |
| MUI | `MuiButtonBase` gets the same outline through the theme; the ripple is not a focus indicator |
| Contrast | The ring is ≥3:1 against every surface (measured: 4.50–20.54:1), meeting the 2px-perimeter and 3:1 change of WCAG 2.4.13 Focus Appearance (AAA)[^wcag-fa] |
| Global rule | `tokens.css` is joined by a global rule in `index.css`: `:focus-visible { outline: … }` so hand-rolled elements get it by default |

## Tap targets

| Context | Minimum hit area | Visible size may be |
|---|---|---|
| Fine pointer (mouse), any width >720px | 24 × 24px (WCAG 2.5.8) | 28px controls, 16px icons |
| Phone (≤720px) or coarse pointer | **44 × 44px recommended, never below 40 × 40px** | Smaller, if the hit area is padded out |
| Gap between adjacent targets on touch | 8px | |

Sources: WCAG 2.5.5 asks for 44 × 44 CSS px[^wcag-target-enh]; Apple says "a
button needs a hit region of at least 44x44 pt"[^apple]; Android recommends
"touch targets at least 48x48dp, separated by 8dp of space or
more"[^android].

How:

1. Controls use the density tokens (`--control-height-*`, `--hit-target-min`), which switch to 40–48px on phones and coarse pointers. No per-component `min-height: 40px` patches or `!important` (audit A82).
2. Small visual elements (chips, inline links, 16px icon buttons, `<summary>`) get a padded hit area: `position: relative` plus `::after { content: ""; position: absolute; inset: -10px; }`, or padding, so the hit area reaches `--hit-target-min`.
3. Non-interactive pills do not get the touch size (audit A90).
4. Inline text links inside sentences are exempt (WCAG 2.5.8 inline exception) but get `padding-block: 4px` on phone.

## Hover and touch

- Nothing is reachable by hover only (audit A84). Actions that appear on row hover on desktop are always visible on touch (`@media (hover: none)`) or live in the detail pane.
- Tooltips only repeat visible information or an icon button's name ([iconography](iconography.md#rules)).
- Text selection features (comment on a selection) also work from touch: listen to `selectionchange`, not only `mouseup`/`keyup` (audit A85), and keep "Comment on the whole artifact" as the alternative.

## Keyboard

- Every interactive element is reachable with Tab, operable with Enter/Space, and dismissible with Esc where it opens something.
- Lists and trees: roving tabindex, arrows, Home/End ([navigation](navigation.md#keyboard-shortcuts)).
- Tabs: `role="tablist"`, `tab`, `tabpanel`, `aria-controls`, `aria-selected`, arrow keys move between tabs (MUI `Tabs` does this). Toggle buttons used as tabs today become `Tabs` (audit A15).
- Segmented controls (one choice of 2–4): `ToggleButtonGroup exclusive` with `aria-pressed`, arrow keys.
- Splitters: window splitter pattern ([layout](layout.md#resizable-panels)).
- A "Skip to content" link is the first tab stop.

## Names and labels

1. Every icon-only control has `aria-label`, and the visible tooltip says the same words.
2. Every form field has a visible `<label>` (MUI `label` or `FormLabel`), not a `<span>` (audit A96). Placeholders are examples, never the label.
3. Required fields say "Required" in the helper text, not only `*`.
4. Accessible names never contain internal ids (audit A94): "Reply to thread on 'Setup'", not "Reply to t-81f2".
5. Status dots: `role="img"` and `aria-label="Working"`; with a visible label, the dot is `aria-hidden`.
6. Diagrams and graphs: Mermaid output gets `alt` text from the diagram's first line or title plus a "Show source" disclosure; the wiki graph gets a list view alternative ("Pages linked from here") (audit A97).

## Live regions

| Region | Role | Content |
|---|---|---|
| Toast messages | `status` (info, success, warning) / `alert` (error) | The toast text |
| `SaveStatus` | `status` | "Saved", "Couldn't save" |
| Search and filter results | `status` | "12 agents match" |
| Conversation | `log` on the message list only, `aria-live="polite"`, `aria-relevant="additions"`; tool output and thinking are not live (audit A92) | New messages |
| Agent needs input | `status` in the pane header | "Waiting for you" |
| Form errors | none: focus moves to the first invalid field | |

## Reduced motion and colour schemes

- `prefers-reduced-motion: reduce` turns every duration token to 0ms ([motion](motion.md#reduced-motion)).
- `prefers-color-scheme` picks light or dark when the theme is "System" ([colour and theming](color-and-theming.md)).
- `forced-colors: active` (Windows High Contrast): don't override system colours; use `outline` (not `box-shadow`) for focus and `border` (not background) for selection, so both survive.

## Testing

| Check | Tool |
|---|---|
| Roles, names, states | Vitest + Testing Library `getByRole(…, { name })` in every component test |
| Contrast of tokens | `node docs/ui/contrast.mjs` (CI job `ui-docs` runs it with `--self-test` and `--check`); PR 3 also runs it from a Vitest test (`npm test` in `desktop/`) |
| Keyboard path | Manual, per [checklist](checklist.md) |
| Screen reader smoke test | VoiceOver (macOS, iOS) or NVDA (Windows) on the changed screen |

## References

[^wcag]: W3C, "Web Content Accessibility Guidelines (WCAG) 2.2," SC 1.4.3. <https://www.w3.org/TR/WCAG22/> (accessed 2026-12-02). "The visual presentation of text and images of text has a contrast ratio of at least 4.5:1, except for the following:"
[^wcag-nontext]: Same source, SC 1.4.11. "The visual presentation of the following have a contrast ratio of at least 3:1 against adjacent color(s):"
[^wcag-fv]: Same source, SC 2.4.7. "Any keyboard operable user interface has a mode of operation where the keyboard focus indicator is visible."
[^wcag-fno]: Same source, SC 2.4.11. "When a user interface component receives keyboard focus, the component is not entirely hidden due to author-created content."
[^wcag-fa]: W3C, "Understanding Success Criterion 2.4.13: Focus Appearance." <https://www.w3.org/WAI/WCAG22/Understanding/focus-appearance.html> (accessed 2026-12-02). "is at least as large as the area of a 2 CSS pixel thick perimeter of the unfocused component or sub-component, and" "has a contrast ratio of at least 3:1 between the same pixels in the focused and unfocused states."
[^wcag-target]: W3C, "Understanding Success Criterion 2.5.8: Target Size (Minimum)." <https://www.w3.org/WAI/WCAG22/Understanding/target-size-minimum.html> (accessed 2026-12-02). "The size of the target for pointer inputs is at least 24 by 24 CSS pixels, except when:"
[^wcag-target-enh]: W3C, "Understanding Success Criterion 2.5.5: Target Size (Enhanced)." <https://www.w3.org/WAI/WCAG22/Understanding/target-size-enhanced> (accessed 2026-12-02). "The size of the target for pointer inputs is at least 44 by 44 CSS pixels except when:"
[^wcag-status]: W3C, "Understanding Success Criterion 4.1.3: Status Messages." <https://www.w3.org/WAI/WCAG22/Understanding/status-messages.html> (accessed 2026-12-02). "In content implemented using markup languages, status messages can be programmatically determined through role or properties such that they can be presented to the user by assistive technologies without receiving focus."
[^apple]: Apple, "Buttons," Human Interface Guidelines. <https://developer.apple.com/design/human-interface-guidelines/buttons> (accessed 2026-12-02). "As a general rule, a button needs a hit region of at least 44x44 pt — in visionOS, 60x60 pt — to ensure that people can select it easily, whether they use a fingertip, a pointer, their eyes, or a remote."
[^android]: Google, "Touch target size," Android Accessibility Help. <https://support.google.com/accessibility/android/answer/7101858> (accessed 2026-12-02). "Consider making touch targets at least 48x48dp, separated by 8dp of space or more"
