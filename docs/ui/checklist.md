# UI change checklist

Copy this into the description of every PR that changes the UI, and tick
each item or say why it doesn't apply.

```markdown
### UI checklist (docs/ui/checklist.md)

**Features**
- [ ] No capability lost: every action, field and fact from the audit inventory of the touched screens is still reachable on desktop and phone (list any that moved)
- [ ] Web and desktop: checked both, or the change has no platform-specific code; desktop-only actions are hidden (not disabled) on web

**Look**
- [ ] Only tokens: no hex, rgb, px font size, z-index or duration literals in the diff (`grep -nE '#[0-9a-fA-F]{3,6}\b|z-index: *[0-9]|[0-9]+ms' <changed css>`)
- [ ] Light and dark themes, and the High contrast scheme, checked
- [ ] Contrast, if tokens changed: `node docs/ui/contrast.mjs` and `node docs/ui/contrast.mjs --self-test` and `node docs/ui/contrast.mjs --check` exit 0 (CI job `ui-docs` runs both); regenerate `docs/ui/contrast.md` with `--markdown` if `--check` fails
- [ ] Tests: `npm test` in `desktop/` passes (from PR 3 it also checks the token copy and contrast)
- [ ] Components from `desktop/src/ui/` used; no new hand-rolled button, chip, tab, menu or disclosure
- [ ] Words follow docs/ui/terminology.md (sentence case, verb-first buttons, `…` for forms)

**Layout**
- [ ] Wide (1440 × 900), compact (1024 × 768) and phone (390 × 844) checked
- [ ] Nothing scrolls sideways at 390px except tables, code, terminal and graphs
- [ ] Phone: tap targets ≥44px (never <40px), 8px apart; nothing hover-only; safe areas respected

**Interaction**
- [ ] Keyboard only: every action reachable with Tab / arrows, Enter or Space, Esc closes
- [ ] Focus ring visible on every focusable element; focus returns to the trigger after closing
- [ ] Reduced motion (`prefers-reduced-motion: reduce`) checked: nothing moves
- [ ] Every action has pending, success and failure feedback (docs/ui/feedback.md); no silent success, no error only in an auto-hiding toast
- [ ] Empty, loading (first load and refresh) and error states exist for every new region
- [ ] Disabled controls show their reason in visible text

**Mockups (docs/ui/mockups.md)**
- [ ] The matching mockup screen in `docs/ui/mockups/` is updated in this PR, or the change has no visible UI
- [ ] Its screenshots are regenerated (`shoot.mjs`) and committed, and `node docs/ui/mockups/shoot.mjs --check` exits 0
- [ ] A new screen has a new `<section class="screen" id=…>` and an entry in `docs/ui/mockups/index.html`; a removed screen loses both

**Tests and evidence**
- [ ] Vitest tests query by role and name (`getByRole("button", { name: "Remove…" })`)
- [ ] Screenshots attached (method below): before/after, dark and light, wide and phone
```

## Screenshots

Take them the same way every time so before/after pairs line up. These are
screenshots of the running app. The mockup screenshots are made by
`shoot.mjs` instead ([Updating a mockup](mockups.md)).

| Item | Value |
|---|---|
| Tool | Playwright (Chromium) against `npm run dev` in `desktop/` (web build); the desktop app only when the change is Tauri-specific |
| Viewports | 1440 × 900 at device scale 1; 390 × 844 at device scale 3 with `isMobile: true, hasTouch: true` (the T36 app gallery; the mockup shots stay at scale 2) |
| Themes | Set before load with `page.addInitScript(() => { localStorage.setItem("ws.theme", "dark"); localStorage.setItem("ws.scheme", "default"); })`, then `light` |
| Motion | `page.emulateMedia({ reducedMotion: "reduce" })` so captures are stable |
| Names | `<screen>-<state>-<theme>-<width>.png`, e.g. `agents-detail-dark-390.png` |
| Where | Attached to the PR; images kept in the repo only for `desktop/README.md`, `docs/online.md` and the gallery in [`screenshots/`](screenshots/README.md) |
| Script | `PW_DIR=… node docs/ui/screenshots/shoot-app.mjs --only <screen-id>` makes them and runs the layout checks ([Updating a mockup](mockups.md#screenshots-of-the-app)) |

## Quick manual pass (5 minutes)

1. Open the changed screen at 1440px, dark theme. Do the main task with the mouse.
2. Do it again with the keyboard only.
3. Switch to light, then High contrast. Look for invisible borders, low-contrast text, hard-coded colours.
4. Resize to 390px. Do the main task by touch emulation. Check the bottom navigation, toasts and reply box don't overlap.
5. Turn on reduced motion. Open and close a disclosure, a drawer and a menu.
6. Make the action fail (stop the backend or go offline) and check the error.

## Mockups

The mockups in `docs/ui/mockups/` are living documentation of the UI. Until PR 3 lands they are the target it
builds; afterwards the app (`desktop/src`) and these docs stay in step with them.

- A UI PR that changes a screen's design updates that screen's mockup page and re-shoots it
  (`PW_DIR=… node docs/ui/mockups/shoot.mjs <page>.html`).
- Before pushing, run `node docs/ui/mockups/shoot.mjs --check`. It needs no browser and fails when
  `index.html` and the pages disagree about screen ids.
