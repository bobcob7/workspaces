# Colour and theming

The app has two themes, light and dark, and a "System" choice that follows
the operating system. On top of either theme the user can pick a scheme:
Default, High contrast or Graphite. Themes and schemes only change token
values; no component knows which one is active. Token names and values are
in [tokens](tokens.md); measured ratios in [contrast](contrast.md).

Fixes audit A50–A58.

## Model

| Layer | Values | Set by | Changes |
|---|---|---|---|
| Theme preference | `system` (default), `light`, `dark` | Settings › Appearance | Stored in `localStorage["ws.theme"]` |
| Resolved theme | `light`, `dark` | Pre-paint script; `system` follows `prefers-color-scheme`[^mdn-scheme] | `<html data-theme="…">` |
| Scheme | `default` (default), `contrast`, `graphite` | Settings › Appearance | Stored in `localStorage["ws.scheme"]`; `<html data-scheme="…">` |

- A theme block (`[data-theme="light"]`) overrides neutral, text, accent, semantic and status tokens.
- A scheme block (`[data-theme="dark"][data-scheme="contrast"]`) overrides only the tokens it must. Graphite overrides 6 tokens.
- Following Primer, components use functional tokens only, never base colours[^primer-tokens]. The neutral steps follow the Radix 12-step roles: app background, component background, borders, solid, text[^radix].
- Like Linear's generator (three inputs: base, accent, contrast)[^linear], a new scheme is a short override block, not a new palette.

### Schemes

| Scheme | For | What changes |
|---|---|---|
| Default | Everyone | Blue accent (`#58a6ff` dark, `#0969da` light) |
| High contrast (`contrast`) | Low vision, bright rooms, low-quality displays | Darker or brighter canvas; text ≥7:1 on every surface; borders ≥3:1 even when decorative; brighter status colours; white or black focus ring |
| Graphite (`graphite`) | People who want colour to mean status only | Neutral accent: primary buttons, links and the focus ring are near-white (dark) or near-black (light); status, danger and warning colours keep their hue |

A future scheme (for example a colour-blind safe status palette) adds one
block per theme to `tokens.css`, a row here, and a radio option. Nothing
else changes.

## Applying the theme before first paint

The pre-paint script is a file, not inline, because the Tauri CSP
`default-src 'self'` blocks inline scripts (audit A113).

1. PR 3 adds `desktop/public/theme-init.js`, a classic script (not a module) of about 20 lines:
   ```js
   (() => {
     const read = (key, allowed, fallback) => {
       try {
         const value = localStorage.getItem(key);
         return allowed.includes(value) ? value : fallback;
       } catch {
         return fallback;
       }
     };
     const pref = read("ws.theme", ["system", "light", "dark"], "system");
     const scheme = read("ws.scheme", ["default", "contrast", "graphite"], "default");
     const dark = pref === "dark" || (pref === "system" && matchMedia("(prefers-color-scheme: dark)").matches);
     const root = document.documentElement;
     root.dataset.theme = dark ? "dark" : "light";
     root.dataset.scheme = scheme;
     root.style.colorScheme = dark ? "dark" : "light";
   })();
   ```
2. `desktop/index.html` loads it in `<head>` before any stylesheet: `<script src="/theme-init.js"></script>`. No `defer`, no `async`, no `type="module"`.
3. `<meta name="theme-color">` gets two entries with `media="(prefers-color-scheme: dark)"` (`#161920`) and `media="(prefers-color-scheme: light)"` (`#ffffff`); `useTheme` (below) updates the matching one to `--color-surface` when the user forces a theme.
4. `tokens.css` is the first import in `main.tsx`, before `index.css`.
5. When `ws.theme` is `system`, a `matchMedia("(prefers-color-scheme: dark)")` `change` listener updates `data-theme` live.
6. Unit tests run without the script: `:root` holds the dark values, so jsdom renders dark.

## The MUI theme

MUI is themed from the same tokens, so MUI components and CSS Modules can
never disagree.

- PR 3 adds `desktop/src/styles/muiTheme.ts` with `buildMuiTheme(read: (name: string) => string): Theme`. `read` returns `getComputedStyle(document.documentElement).getPropertyValue(name).trim()`.
- It maps: `palette.mode` ← `data-theme`; `primary.main` ← `--color-accent-solid`, `primary.contrastText` ← `--color-text-on-accent`; `error.main` ← `--color-danger-solid`; `warning.main` ← `--color-warning`; `success.main` ← `--color-success`; `info.main` ← `--color-info`; `background.default` ← `--color-bg`; `background.paper` ← `--color-surface-raised`; `text.primary` / `text.secondary` / `text.disabled` ← `--color-text` / `-muted` / `-disabled`; `divider` ← `--color-border`; `action.hover` ← `--color-surface-hover`; `action.selected` ← `--color-surface-selected`; `shape.borderRadius` ← 6 (`--radius-md`); `zIndex` ← the `--z-*` tokens; `typography.fontFamily` ← `--font-sans`, `fontSize` 13; `transitions.duration.shortest/shorter/short/standard` ← 100/150/200/300 ms (0 when reduced motion is on).
- `useTheme()` (in `desktop/src/styles/useTheme.ts`) owns the preference: it reads and writes `ws.theme` and `ws.scheme`, sets the `<html>` attributes, and rebuilds the MUI theme with `useMemo` keyed on `[theme, scheme]`.
- Not chosen for now: MUI's `cssVariables: { nativeColor: true }`, which lets the palette reference `var(--…)` directly[^mui-native]. It needs CSS relative colour syntax, which "only works in modern browsers"[^mui-native]; the Linux desktop build runs on WebKitGTK, whose version we don't control. Revisit when PR 3 has checked WebKitGTK support.
- Global overrides in `components` replace today's per-module `!important` hacks (audit A82): `MuiButton` min-height `--control-height-sm`, `MuiDialog` paper radius `--radius-xl`, `MuiTooltip` and `MuiMenu` radius `--radius-lg`, `MuiAlert` standard variant using `--color-*-subtle` backgrounds.

## Third-party surfaces

| Surface | Rule |
|---|---|
| xterm | `registry.ts` builds the xterm `theme` from `--color-terminal-bg`, `-fg`, `-cursor`, `-selection` and sets `fontFamily` from `--font-mono`. It re-applies on theme change (`terminal.options.theme = …`). ANSI colours keep xterm's defaults |
| Mermaid | `theme: "dark"` when `data-theme="dark"`, `"default"` otherwise; re-render on change. Background transparent |
| Markdown code | `--color-surface-sunken` background, `--font-mono`, `--font-size-sm` |
| Images and artifacts | Never recoloured |

## Settings › Appearance

A new Settings group "Appearance", first in the list:

| Row | Control | Values |
|---|---|---|
| Theme | Segmented control | System · Light · Dark |
| Scheme | Radio group, each option with a one-line description | Default · High contrast · Graphite |

Changes apply at once (no Save) and give no toast: the change is its own
feedback. Both work the same on web and desktop.

## Colour rules

1. Colour never carries meaning alone (WCAG 1.4.1). A status dot has a text label or an `aria-label` and a visible label on wide screens; an error has an icon and words.
2. Text on a tinted background uses that severity's text token on its `-subtle` background (`--color-danger` on `--color-danger-subtle`), all ≥4.5:1.
3. Filled buttons: only primary (`--color-accent-solid`) and destructive (`--color-danger-solid`). Never a filled success or warning button.
4. Selection is `--color-surface-selected` plus `aria-selected`/`aria-current`; hover is `--color-surface-hover`. Never the same colour.
5. Use `color-mix()` only to make a translucent tint of a token for a badge background, at 16 % (`color-mix(in srgb, var(--status-needs-input) 16%, transparent)`), and only behind text in `--color-text`.

## References

[^mdn-scheme]: MDN, "prefers-color-scheme." <https://developer.mozilla.org/en-US/docs/Web/CSS/@media/prefers-color-scheme> (accessed 2026-12-02). "The prefers-color-scheme CSS media feature is used to detect if a user has requested light or dark color themes."
[^primer-tokens]: GitHub Primer, "Color usage." <https://primer.style/product/getting-started/foundations/color-usage/> (accessed 2026-12-02). "Base color tokens don't respect color modes and should never be used directly in code or design."
[^radix]: Radix, "Understanding the scale." <https://www.radix-ui.com/colors/docs/palette-composition/understanding-the-scale> (accessed 2026-12-02). "Steps 1 and 2 are designed for app backgrounds and subtle component backgrounds." "Steps 11 and 12 are designed for text."
[^linear]: Linear, "How we redesigned the Linear UI (part Ⅱ)." <https://linear.app/now/how-we-redesigned-the-linear-ui> (accessed 2026-12-02). "we defined three: base color, accent color, and contrast"
[^mui-native]: MUI, "Native color." <https://mui.com/material-ui/customization/css-theme-variables/native-color/> (accessed 2026-12-02). "Material UI will start using CSS color-mix and relative color instead of the JavaScript color manipulation." "This feature only works in modern browsers"
