# Updating a mockup and its screenshots

The mockups in `mockups/` are living documentation
of the UI, not a one-off design. They show every screen and state, in
both themes and at desktop and phone widths. A PR that changes the UI
updates the matching mockup screen and its screenshots in the same PR
([checklist](checklist.md)). The gallery of screenshots is
`mockups/README.md`.

## What is in the folder

| File | What it is |
|---|---|
| `index.html` | Lists every page and every screen id, each linked to its page |
| `kit.css`, `kit.js` | The mockup components (a hand-kept copy of the real primitives), the icons, and the toolbar |
| `<page>.html` | One page per area; each holds several screens |
| `shoot.mjs` | Checks that `index.html` and the pages agree; renders the screenshots |
| `img/` | Committed screenshots, `<screen-id>-<theme>-<width>.png` |
| `README.md` | The gallery of the committed screenshots |

[`tokens.css`](tokens.css) is shared with the app; the mockups link it.

## Which page holds which area

| Page | Area |
|---|---|
| `shell.html` | App shell, rail, bottom navigation, schemes |
| `inbox.html` | Inbox: list, question card, messages |
| `agents.html` | Agents list |
| `conversation.html` | Conversation tab, messages, tool rows, reply box |
| `create.html` | New agent drawer and the other create flows |
| `reviews.html`, `report.html` | Reviews list; findings report |
| `loops.html` | Loops |
| `repos.html` | Repos |
| `artifacts.html` | Artifacts and thread notices |
| `wiki.html` | Wiki |
| `stats.html` | Stats |
| `settings-1.html`, `settings-2.html` | Settings sections |
| `dialogs.html` | Dialogs and confirmations |
| `states.html` | Empty, loading and error states |

`index.html` is the source of truth for which screen is on which page. If
you are unsure, search it for the screen id.

## Add or edit a screen

1. Find the page for the area (table above). Edit the screen there, or add one.
2. A screen is one `<section class="screen" id="<area>-<name>">`. The id is
   lower-case words joined by `-`, starts with the page area, and is unique
   across all pages.
3. Name the audit ids it resolves (`A12`, …) and add short notes in the
   screen, as the existing screens do. Say which states it shows.
4. Build it from `kit.css` classes and `kit.js` helpers and the tokens in
   `tokens.css`. No colour, size, z-index or duration literals; if the kit
   lacks a piece, add it to `kit.css` using tokens, and add the real
   primitive in `desktop/src/ui/` in the same PR.
5. A new screen also gets an entry in `index.html`: a link
   `<a href="<page>.html#<screen-id>">`. A removed screen loses its entry.
6. Keep mockup and app in step: if the code and the mockup disagree, fix the
   mockup in this PR, or say in the PR why they differ.

## Which one wins

Three things describe a component: [components.md](components.md) (the
contract: when to use it, props, states), `desktop/src/ui/` (the real
component), and `kit.css` / `kit.js` (a hand-kept copy for the mockups; they
share no markup with the app and only `tokens.css` is shared by name).
The app is the source of truth for behaviour, and `components.md` for the
contract. The mockups never win: when they disagree with either, the PR that
changed the app or `components.md` updates the mockup. If the mockup is the
intended design and the app is wrong, that PR fixes the app instead.

## View it

Open `mockups/index.html` in a browser and follow a link. Each page has a
toolbar with three switches:

| Switch | Values |
|---|---|
| Theme | dark, light |
| Scheme | default, contrast, graphite |
| Width | desktop, phone |

Set them from the URL too: `agents.html?theme=light&scheme=contrast`.
`?shot=<screen-id>` shows only that screen, without the toolbar:
`agents.html?shot=agents-list&theme=light&scheme=default`.

## Check ids (no browser)

```bash
node docs/ui/mockups/shoot.mjs --check
```

It runs in CI (the `ui-docs` job) and fails on: a duplicate screen id, a screen
missing from `index.html`, an entry with no screen or linked to the wrong page,
a `data-icon` name that is not in the `ICONS` table of `kit.js`, an `EXTRA`
entry that names no screen, and a curated screenshot missing from `img/`.
Run it before every commit that touches a page.

## Regenerate the screenshots

Playwright is not a repo dependency. Install it in a private directory
outside the repo and point `PW_DIR` at it:

```bash
mkdir -p ~/pw && cd ~/pw && npm init -y && npm i playwright
npx playwright install chromium-headless-shell
cd <repo>
PW_DIR=~/pw node docs/ui/mockups/shoot.mjs                 # the committed set, into docs/ui/mockups/img/
PW_DIR=~/pw node docs/ui/mockups/shoot.mjs agents.html     # one page only
PW_DIR=~/pw node docs/ui/mockups/shoot.mjs --all           # every screen, into docs/ui/mockups/img/all/ (gitignored)
```

| Flag or argument | Effect |
|---|---|
| (none) | The committed set: the first screen of each page in dark and light, at desktop and phone; the extra screens named in `EXTRA` in `shoot.mjs`; the shell in the contrast and graphite schemes. Written to `img/` |
| `<page>.html` | Only that page |
| `--all` | Every screen of every page, into `img/all/`, which is gitignored. For local review |
| `--check` | Only the static checks above; no browser, no `PW_DIR` |

Desktop is 1440 × 900 at scale 1; phone is 390 × 844 at scale 2, with
reduced motion. The script waits for fonts and for `kit.js` to apply the
theme, then fails on a console error, a page error, a wrong screen or a
wrong theme or scheme. Commit the PNGs it changed together with the HTML. Only the committed set is in git
(see the [gallery](mockups/README.md#which-screenshots-are-committed)): a change to a page
regenerates that page's committed shots, and a change to `kit.css` or `kit.js` regenerates
all of them, so run the full command, not `--all`.

A new screen that should be in the gallery: add its file name to `EXTRA` in
`shoot.mjs` (first screens of a page are included already), re-shoot, and
add a row to `mockups/README.md`. Re-shoot a page only when its HTML or the
kit changed, so unrelated PNGs stay byte-identical.

These screenshots are of the mockups. Screenshots of the running app for a
PR follow the method in the [checklist](checklist.md#screenshots).

## Screenshots of the app

[`screenshots/`](screenshots/README.md) holds screenshots of the app as it
is built (not of the mockups), with their [gallery](screenshots/README.md).
They are regenerated with the committed script, with the same
Playwright setup as above; the script starts the Vite dev server itself
and stops it when it exits:

```bash
PW_DIR=~/pw node docs/ui/screenshots/shoot-app.mjs                  # the gallery set, into docs/ui/screenshots/
PW_DIR=~/pw node docs/ui/screenshots/shoot-app.mjs --only agents    # screens whose id contains "agents"
PW_DIR=~/pw node docs/ui/screenshots/shoot-app.mjs --readme         # desktop/docs/*.png that desktop/README.md links
```

It also runs the layout checks (tap targets, sideways scroll, overlap,
toasts, contrast, cold load, unhandled mock commands); `--json <file>`
writes their numbers. A screen that changes in the app is re-shot with
`--only <id>`, and compared with its mockup screen (the `mock` column
of `--list`); fix whichever one is wrong in the same PR.
