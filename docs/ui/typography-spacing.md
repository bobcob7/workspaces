# Typography and spacing

One type scale and one 4 px spacing scale replace the 12 font sizes, 4
weights and ad hoc gaps in use today (audit A59–A64). Token values are in
[tokens](tokens.md).

## Type roles

Use the role, not a size. Each role is a fixed token set.

| Role | Size / line height | Weight | Font | Used for |
|---|---|---|---|---|
| Page title | `--font-size-xl` 18 / 24 | 600 | sans | The detail pane's `<h1>`: agent name, PR title, loop name, page title |
| Section title | `--font-size-base` 14 / 20 | 600 | sans | Card and section `<h2>`, dialog title |
| Group label | `--font-size-xs` 11 / 16 | 600, uppercase, letter-spacing 0.04em | sans | List group headings ("Needs input"), table headers, card micro-headings. Defined once as the `.groupLabel` utility |
| Body | `--font-size-md` 13 / 20 | 400 | sans | List rows, forms, settings, menus, buttons |
| Prose | `--font-size-base` 14 / `--line-height-prose` | 400 | sans | Conversation messages, Markdown artifacts and wiki pages |
| Meta | `--font-size-sm` 12 / 16 | 400 | sans | Age, counts, captions, helper text, chip text |
| Micro | `--font-size-2xs` 10 / 14 | 700 | sans | Count badges only |
| Code | `--font-size-sm` 12 / 16 | 400 | mono | Inline code, paths, ids, model names, commit SHAs |
| Code block | `--font-size-sm` 12 / 18 | 400 | mono | `<pre>`, tool input and output, terminal text dialogs |
| Terminal | 13 / normal | 400 | mono | xterm (`fontSize: 13`) |
| Display | `--font-size-2xl` 22 / 28 | 600 | sans | Login title and empty-state headings only |

Rules:

1. Weights are 400, 500, 600 and 700 only. 650 goes (audit A60): use 600.
2. Sizes are `px` tokens. No `rem`, no `em`, no `12.5px`, no `11.5px`.
3. Body text in dense UI is 13px. Reading text (conversation, Markdown) is 14px with line height 1.55.
4. Form inputs use `--font-size-input`: 13px on desktop, 16px at ≤720px or on a coarse pointer, because iOS zooms into inputs below 16px (audit A89).
5. Truncate single-line names with `text-overflow: ellipsis` and give the full text in the accessible name and, on desktop, a tooltip. Never truncate a status, an error or a button label.
6. Numbers in tables and counters use `font-variant-numeric: tabular-nums`.
7. Times: relative ("2h ago") in lists, absolute local time with seconds hidden ("14:02", "2 Dec 14:02") in details, ISO only in copyable fields. One helper in `format.ts`.

## Spacing scale

4 px base. Only these values: 0, 2, 4, 6, 8, 12, 16, 20, 24, 32, 40, 48
(`--space-*`). Not 3, 5, 7, 10, 14, 17, 18 or 22.

| Context | Desktop | ≤720px |
|---|---|---|
| Pane padding (left/right) | `--space-4` 16 | `--space-3` 12 |
| Pane header padding | `--space-3` 12 vertical, `--space-4` 16 horizontal | `--space-2` 8, `--space-3` 12 |
| Card padding | `--space-3` 12 | `--space-3` 12 |
| Gap between cards | `--space-3` 12 | `--space-2` 8 |
| List row padding | `--space-2` 8 × `--space-3` 12 | `--space-2` 8 × `--space-3` 12, min-height `--row-height` 48 |
| Gap between buttons in a row | `--space-2` 8 | `--space-2` 8 |
| Icon to label | `--space-1-5` 6 | `--space-1-5` 6 |
| Label to field, field to helper text | `--space-1` 4 | `--space-1` 4 |
| Between form fields | `--space-4` 16 | `--space-4` 16 |
| Dialog content padding | `--space-6` 24 | `--space-4` 16 |
| Empty state padding | `--space-10` 40 top, `--space-6` 24 sides | `--space-8` 32, `--space-4` 16 |

## Density

Users are technical and want to see a lot at once, so the default is
compact on desktop, as in Linear's redesign, which set out to "increase the
hierarchy and density of navigation elements"[^linear].

- Desktop rows are 32px (`--row-height`) or 28px (`--row-height-dense`) for long lists such as findings and refs; controls are 28px (`--control-height-sm`).
- Touch layouts get 44–48px rows and 40–44px controls automatically through the media query in `tokens.css`. Components must not hard-code row heights; they use the tokens.
- Density is not a user setting in this design (see [open questions](../design/ui-ux/README.md#open-questions)).

## Lists and tables

| Element | Rule |
|---|---|
| List row | Two lines at most: primary (Body, `--color-text`) and secondary (Meta, `--color-text-muted`). Third and later facts go in the detail pane |
| Table header | Group label role, `--color-text-muted`, bottom border `--color-border` |
| Table cell | Padding `--space-1-5` 6 × `--space-2` 8; Body role |
| Phone table | At ≤720px, tables of more than 3 columns become stacked rows: the first column as the row title, the rest as `label: value` lines (Meta labels). Every table does this the same way (audit A87, A88) |

## References

[^linear]: Linear, "How we redesigned the Linear UI (part Ⅱ)." <https://linear.app/now/how-we-redesigned-the-linear-ui> (accessed 2026-12-02). "increase the hierarchy and density of navigation elements"
