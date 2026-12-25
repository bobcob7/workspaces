# UI mockups: living documentation

Static HTML mockups of every screen of the UI (171 screens in 16 pages), plus a curated set of rendered
screenshots. They are living documentation of the UI, not a design: they are kept current with the app.

## Keeping them current

- **A PR that changes the UI updates the matching mockup screen and its screenshots in the same PR** (how:
  [../mockups.md](../mockups.md); checklist: [../checklist.md](../checklist.md)).
- The mockups are the target the app is built to; once the app matches, they describe it as it is. The
  [UI/UX overhaul](../../design/ui-ux/README.md) is where they were made.
- `kit.css` and `kit.js` are a hand-kept copy of the real components in `desktop/src/ui/` (only
  [`tokens.css`](../tokens.css) is shared by name), so they can drift; CI does not compare them. The app and
  [components.md](../components.md) win over the mockups ([which one wins](../mockups.md#which-one-wins)). Fix drift
  in the PR that causes it.
- CI (`ui-docs`) runs `node docs/ui/mockups/shoot.mjs --check`: screen ids, icons and the committed screenshots.

## Removed in the overhaul

The six per-feature mockups (`docs/design/{artifact-links,desktop-sections,hidden-workspaces,loam-refinery-reviews,ollama-agent,workspace-trees}/mockups.html`)
and their rendered PNG folders (`img/`) were deleted in PR 2. Their screens now live here: agents,
artifacts, conversation, create, dialogs, loops, report, repos, reviews, settings, shell, states, stats and wiki
(see [index.html](index.html) for every screen id). The design READMEs link to them.

## How to view

Open [index.html](index.html) in a browser: it lists every page and screen id. Each page has a toolbar
(theme: dark/light, colour scheme: default/contrast/graphite, width: desktop/phone). Add `?shot=<screen-id>`
to a page URL to show just that screen without chrome, and `&theme=dark|light&scheme=default|contrast|graphite`
to pick the look (for example `agents.html?shot=agents-list&theme=light`).

## Check and re-shoot

Check that `index.html` and the pages agree about screen ids. It needs no browser and no Playwright, and exits
non-zero on a mismatch:

```bash
node docs/ui/mockups/shoot.mjs --check
```

Re-shoot. Playwright is not a repo dependency; install it somewhere outside the repo and point `PW_DIR` at it:

```bash
mkdir -p /tmp/pw && cd /tmp/pw && npm init -y && npm i playwright && npx playwright install chromium-headless-shell
PW_DIR=/tmp/pw node docs/ui/mockups/shoot.mjs            # the curated set, into img/ (committed)
PW_DIR=/tmp/pw node docs/ui/mockups/shoot.mjs agents.html # one page
PW_DIR=/tmp/pw node docs/ui/mockups/shoot.mjs --all      # every screen, into img/all/ (gitignored)
```

### Which screenshots are committed

The committed set (84 PNGs in `img/`) is the first screen of each page in dark/light × desktop/phone, seventeen more
shots that the design READMEs link (`EXTRA` in `shoot.mjs`), and the shell in the contrast and graphite schemes.
A change to a page regenerates that page's committed shots (`shoot.mjs <page>.html`); a change to `kit.css` or
`kit.js` regenerates all of them. `--check` fails if one is missing, but it cannot tell that a shot is out of date,
so re-shoot in the same PR. Beyond that, `--all` writes every screen
(`img/all/<screen-id>-<theme>-<width>.png`) for local review and is not committed, so a kit change does not
re-shoot hundreds of binaries. Files are `img/<screen-id>-<theme>-<width>.png`. Desktop is 1440 × 900 at scale 1;
phone is 390 × 844 at scale 2.

Each shot waits for the fonts and for `kit.js` to apply `?shot`, theme and scheme (it sets
`data-kit-ready` on `<html>`), then asserts the requested screen is the one shown, visible and non-empty, and that
`data-theme` and `data-scheme` match. The script exits non-zero on a failed assertion, a console error, a page
error, or an id mismatch. PNGs are rendered output from one browser and font set; re-shoot a page only when its
HTML or the kit changed.

## Gallery


### [agents](agents.html)

| Screen | Dark desktop | Dark phone | Light desktop | Light phone |
|---|---|---|---|---|
| `agents-list`<br>Agents: list | <a href="img/agents-list-dark-desktop.png"><img src="img/agents-list-dark-desktop.png" width="240" alt="agents-list dark desktop"></a> | <a href="img/agents-list-dark-phone.png"><img src="img/agents-list-dark-phone.png" width="240" alt="agents-list dark phone"></a> | <a href="img/agents-list-light-desktop.png"><img src="img/agents-list-light-desktop.png" width="240" alt="agents-list light desktop"></a> | <a href="img/agents-list-light-phone.png"><img src="img/agents-list-light-phone.png" width="240" alt="agents-list light phone"></a> |
| `agents-select`<br>Agents: selection mode | <a href="img/agents-select-dark-desktop.png"><img src="img/agents-select-dark-desktop.png" width="240" alt="agents-select dark desktop"></a> | <a href="img/agents-select-dark-phone.png"><img src="img/agents-select-dark-phone.png" width="240" alt="agents-select dark phone"></a> |  |  |
| `agents-bulk-remove`<br>Agents: remove the selection |  |  | <a href="img/agents-bulk-remove-light-desktop.png"><img src="img/agents-bulk-remove-light-desktop.png" width="240" alt="agents-bulk-remove light desktop"></a> |  |
| `agents-bulk-failed`<br>Agents: partial failure |  | <a href="img/agents-bulk-failed-dark-phone.png"><img src="img/agents-bulk-failed-dark-phone.png" width="240" alt="agents-bulk-failed dark phone"></a> |  |  |
| `agents-select-children`<br>Agents: a parent selects its children |  |  | <a href="img/agents-select-children-light-desktop.png"><img src="img/agents-select-children-light-desktop.png" width="240" alt="agents-select-children light desktop"></a> |  |
| `agents-select-not-shown`<br>Agents: selected agents that are not shown |  | <a href="img/agents-select-not-shown-dark-phone.png"><img src="img/agents-select-not-shown-dark-phone.png" width="240" alt="agents-select-not-shown dark phone"></a> |  |  |
| `agents-bulk-remove-kept`<br>Agents: remove with children kept | <a href="img/agents-bulk-remove-kept-dark-desktop.png"><img src="img/agents-bulk-remove-kept-dark-desktop.png" width="240" alt="agents-bulk-remove-kept dark desktop"></a> |  |  |  |
| `agents-bulk-resume-order`<br>Agents: resuming children first |  |  |  | <a href="img/agents-bulk-resume-order-light-phone.png"><img src="img/agents-bulk-resume-order-light-phone.png" width="240" alt="agents-bulk-resume-order light phone"></a> |
| `agents-waiting`<br>Agent detail: waiting for your answer |  | <a href="img/agents-waiting-dark-phone.png"><img src="img/agents-waiting-dark-phone.png" width="240" alt="agents-waiting dark phone"></a> | <a href="img/agents-waiting-light-desktop.png"><img src="img/agents-waiting-light-desktop.png" width="240" alt="agents-waiting light desktop"></a> |  |

### [artifacts](artifacts.html)

| Screen | Dark desktop | Dark phone | Light desktop | Light phone |
|---|---|---|---|---|
| `artifacts-list`<br>Artifacts: list | <a href="img/artifacts-list-dark-desktop.png"><img src="img/artifacts-list-dark-desktop.png" width="240" alt="artifacts-list dark desktop"></a> | <a href="img/artifacts-list-dark-phone.png"><img src="img/artifacts-list-dark-phone.png" width="240" alt="artifacts-list dark phone"></a> | <a href="img/artifacts-list-light-desktop.png"><img src="img/artifacts-list-light-desktop.png" width="240" alt="artifacts-list light desktop"></a> | <a href="img/artifacts-list-light-phone.png"><img src="img/artifacts-list-light-phone.png" width="240" alt="artifacts-list light phone"></a> |
| `artifacts-notices`<br>Artifacts: thread notices |  |  | <a href="img/artifacts-notices-light-desktop.png"><img src="img/artifacts-notices-light-desktop.png" width="240" alt="artifacts-notices light desktop"></a> |  |

### [conversation](conversation.html)

| Screen | Dark desktop | Dark phone | Light desktop | Light phone |
|---|---|---|---|---|
| `conversation-view`<br>Conversation tab: messages, disclosures, tool rows, strips and reply box | <a href="img/conversation-view-dark-desktop.png"><img src="img/conversation-view-dark-desktop.png" width="240" alt="conversation-view dark desktop"></a> | <a href="img/conversation-view-dark-phone.png"><img src="img/conversation-view-dark-phone.png" width="240" alt="conversation-view dark phone"></a> | <a href="img/conversation-view-light-desktop.png"><img src="img/conversation-view-light-desktop.png" width="240" alt="conversation-view light desktop"></a> | <a href="img/conversation-view-light-phone.png"><img src="img/conversation-view-light-phone.png" width="240" alt="conversation-view light phone"></a> |
| `conversation-needs-input`<br>Conversation: agent needs input |  | <a href="img/conversation-needs-input-dark-phone.png"><img src="img/conversation-needs-input-dark-phone.png" width="240" alt="conversation-needs-input dark phone"></a> |  |  |
| `conversation-dialog`<br>Conversation: reply box disabled by a dialog | <a href="img/conversation-dialog-dark-desktop.png"><img src="img/conversation-dialog-dark-desktop.png" width="240" alt="conversation-dialog dark desktop"></a> |  |  |  |

### [create](create.html)

| Screen | Dark desktop | Dark phone | Light desktop | Light phone |
|---|---|---|---|---|
| `create-agent`<br>New agent: the drawer, every field | <a href="img/create-agent-dark-desktop.png"><img src="img/create-agent-dark-desktop.png" width="240" alt="create-agent dark desktop"></a> | <a href="img/create-agent-dark-phone.png"><img src="img/create-agent-dark-phone.png" width="240" alt="create-agent dark phone"></a> | <a href="img/create-agent-light-desktop.png"><img src="img/create-agent-light-desktop.png" width="240" alt="create-agent light desktop"></a> | <a href="img/create-agent-light-phone.png"><img src="img/create-agent-light-phone.png" width="240" alt="create-agent light phone"></a> |

### [dialogs](dialogs.html)

| Screen | Dark desktop | Dark phone | Light desktop | Light phone |
|---|---|---|---|---|
| `dialogs-confirm`<br>ConfirmDialog anatomy | <a href="img/dialogs-confirm-dark-desktop.png"><img src="img/dialogs-confirm-dark-desktop.png" width="240" alt="dialogs-confirm dark desktop"></a> | <a href="img/dialogs-confirm-dark-phone.png"><img src="img/dialogs-confirm-dark-phone.png" width="240" alt="dialogs-confirm dark phone"></a> | <a href="img/dialogs-confirm-light-desktop.png"><img src="img/dialogs-confirm-light-desktop.png" width="240" alt="dialogs-confirm light desktop"></a> | <a href="img/dialogs-confirm-light-phone.png"><img src="img/dialogs-confirm-light-phone.png" width="240" alt="dialogs-confirm light phone"></a> |

### [inbox](inbox.html)

| Screen | Dark desktop | Dark phone | Light desktop | Light phone |
|---|---|---|---|---|
| `inbox-list`<br>Inbox: list | <a href="img/inbox-list-dark-desktop.png"><img src="img/inbox-list-dark-desktop.png" width="240" alt="inbox-list dark desktop"></a> | <a href="img/inbox-list-dark-phone.png"><img src="img/inbox-list-dark-phone.png" width="240" alt="inbox-list dark phone"></a> | <a href="img/inbox-list-light-desktop.png"><img src="img/inbox-list-light-desktop.png" width="240" alt="inbox-list light desktop"></a> | <a href="img/inbox-list-light-phone.png"><img src="img/inbox-list-light-phone.png" width="240" alt="inbox-list light phone"></a> |
| `inbox-question`<br>Question card |  | <a href="img/inbox-question-dark-phone.png"><img src="img/inbox-question-dark-phone.png" width="240" alt="inbox-question dark phone"></a> | <a href="img/inbox-question-light-desktop.png"><img src="img/inbox-question-light-desktop.png" width="240" alt="inbox-question light desktop"></a> |  |
| `inbox-question-held`<br>Question: answer not delivered yet | <a href="img/inbox-question-held-dark-desktop.png"><img src="img/inbox-question-held-dark-desktop.png" width="240" alt="inbox-question-held dark desktop"></a> |  |  |  |

### [loops](loops.html)

| Screen | Dark desktop | Dark phone | Light desktop | Light phone |
|---|---|---|---|---|
| `loops-list`<br>Loops: list grouped by environment | <a href="img/loops-list-dark-desktop.png"><img src="img/loops-list-dark-desktop.png" width="240" alt="loops-list dark desktop"></a> | <a href="img/loops-list-dark-phone.png"><img src="img/loops-list-dark-phone.png" width="240" alt="loops-list dark phone"></a> | <a href="img/loops-list-light-desktop.png"><img src="img/loops-list-light-desktop.png" width="240" alt="loops-list light desktop"></a> | <a href="img/loops-list-light-phone.png"><img src="img/loops-list-light-phone.png" width="240" alt="loops-list light phone"></a> |

### [report](report.html)

| Screen | Dark desktop | Dark phone | Light desktop | Light phone |
|---|---|---|---|---|
| `report-findings`<br>Findings: bands, filters and the tally | <a href="img/report-findings-dark-desktop.png"><img src="img/report-findings-dark-desktop.png" width="240" alt="report-findings dark desktop"></a> | <a href="img/report-findings-dark-phone.png"><img src="img/report-findings-dark-phone.png" width="240" alt="report-findings dark phone"></a> | <a href="img/report-findings-light-desktop.png"><img src="img/report-findings-light-desktop.png" width="240" alt="report-findings light desktop"></a> | <a href="img/report-findings-light-phone.png"><img src="img/report-findings-light-phone.png" width="240" alt="report-findings light phone"></a> |

### [repos](repos.html)

| Screen | Dark desktop | Dark phone | Light desktop | Light phone |
|---|---|---|---|---|
| `repos-list`<br>Repos: list, nothing selected | <a href="img/repos-list-dark-desktop.png"><img src="img/repos-list-dark-desktop.png" width="240" alt="repos-list dark desktop"></a> | <a href="img/repos-list-dark-phone.png"><img src="img/repos-list-dark-phone.png" width="240" alt="repos-list dark phone"></a> | <a href="img/repos-list-light-desktop.png"><img src="img/repos-list-light-desktop.png" width="240" alt="repos-list light desktop"></a> | <a href="img/repos-list-light-phone.png"><img src="img/repos-list-light-phone.png" width="240" alt="repos-list light phone"></a> |

### [reviews](reviews.html)

| Screen | Dark desktop | Dark phone | Light desktop | Light phone |
|---|---|---|---|---|
| `reviews-list`<br>Reviews: list | <a href="img/reviews-list-dark-desktop.png"><img src="img/reviews-list-dark-desktop.png" width="240" alt="reviews-list dark desktop"></a> | <a href="img/reviews-list-dark-phone.png"><img src="img/reviews-list-dark-phone.png" width="240" alt="reviews-list dark phone"></a> | <a href="img/reviews-list-light-desktop.png"><img src="img/reviews-list-light-desktop.png" width="240" alt="reviews-list light desktop"></a> | <a href="img/reviews-list-light-phone.png"><img src="img/reviews-list-light-phone.png" width="240" alt="reviews-list light phone"></a> |

### [settings-1](settings-1.html)

| Screen | Dark desktop | Dark phone | Light desktop | Light phone |
|---|---|---|---|---|
| `settings-repos`<br>Settings › Repos: owners, hosts and the spec resolver | <a href="img/settings-repos-dark-desktop.png"><img src="img/settings-repos-dark-desktop.png" width="240" alt="settings-repos dark desktop"></a> | <a href="img/settings-repos-dark-phone.png"><img src="img/settings-repos-dark-phone.png" width="240" alt="settings-repos dark phone"></a> | <a href="img/settings-repos-light-desktop.png"><img src="img/settings-repos-light-desktop.png" width="240" alt="settings-repos light desktop"></a> | <a href="img/settings-repos-light-phone.png"><img src="img/settings-repos-light-phone.png" width="240" alt="settings-repos light phone"></a> |

### [settings-2](settings-2.html)

| Screen | Dark desktop | Dark phone | Light desktop | Light phone |
|---|---|---|---|---|
| `settings-models`<br>Settings › Models | <a href="img/settings-models-dark-desktop.png"><img src="img/settings-models-dark-desktop.png" width="240" alt="settings-models dark desktop"></a> | <a href="img/settings-models-dark-phone.png"><img src="img/settings-models-dark-phone.png" width="240" alt="settings-models dark phone"></a> | <a href="img/settings-models-light-desktop.png"><img src="img/settings-models-light-desktop.png" width="240" alt="settings-models light desktop"></a> | <a href="img/settings-models-light-phone.png"><img src="img/settings-models-light-phone.png" width="240" alt="settings-models light phone"></a> |

### [shell](shell.html)

| Screen | Dark desktop | Dark phone | Light desktop | Light phone |
|---|---|---|---|---|
| `shell-wide`<br>Shell: Agents list and detail | <a href="img/shell-wide-dark-desktop.png"><img src="img/shell-wide-dark-desktop.png" width="240" alt="shell-wide dark desktop"></a> | <a href="img/shell-wide-dark-phone.png"><img src="img/shell-wide-dark-phone.png" width="240" alt="shell-wide dark phone"></a> | <a href="img/shell-wide-light-desktop.png"><img src="img/shell-wide-light-desktop.png" width="240" alt="shell-wide light desktop"></a> | <a href="img/shell-wide-light-phone.png"><img src="img/shell-wide-light-phone.png" width="240" alt="shell-wide light phone"></a> |

### [states](states.html)

| Screen | Dark desktop | Dark phone | Light desktop | Light phone |
|---|---|---|---|---|
| `states-empty`<br>Empty states: the Required copy table | <a href="img/states-empty-dark-desktop.png"><img src="img/states-empty-dark-desktop.png" width="240" alt="states-empty dark desktop"></a> | <a href="img/states-empty-dark-phone.png"><img src="img/states-empty-dark-phone.png" width="240" alt="states-empty dark phone"></a> | <a href="img/states-empty-light-desktop.png"><img src="img/states-empty-light-desktop.png" width="240" alt="states-empty light desktop"></a> | <a href="img/states-empty-light-phone.png"><img src="img/states-empty-light-phone.png" width="240" alt="states-empty light phone"></a> |

### [stats](stats.html)

| Screen | Dark desktop | Dark phone | Light desktop | Light phone |
|---|---|---|---|---|
| `stats-overview`<br>Stats: Today | <a href="img/stats-overview-dark-desktop.png"><img src="img/stats-overview-dark-desktop.png" width="240" alt="stats-overview dark desktop"></a> | <a href="img/stats-overview-dark-phone.png"><img src="img/stats-overview-dark-phone.png" width="240" alt="stats-overview dark phone"></a> | <a href="img/stats-overview-light-desktop.png"><img src="img/stats-overview-light-desktop.png" width="240" alt="stats-overview light desktop"></a> | <a href="img/stats-overview-light-phone.png"><img src="img/stats-overview-light-phone.png" width="240" alt="stats-overview light phone"></a> |

### [wiki](wiki.html)

| Screen | Dark desktop | Dark phone | Light desktop | Light phone |
|---|---|---|---|---|
| `wiki-tree`<br>Wiki: workspace picker, scope chips and tree | <a href="img/wiki-tree-dark-desktop.png"><img src="img/wiki-tree-dark-desktop.png" width="240" alt="wiki-tree dark desktop"></a> | <a href="img/wiki-tree-dark-phone.png"><img src="img/wiki-tree-dark-phone.png" width="240" alt="wiki-tree dark phone"></a> | <a href="img/wiki-tree-light-desktop.png"><img src="img/wiki-tree-light-desktop.png" width="240" alt="wiki-tree light desktop"></a> | <a href="img/wiki-tree-light-phone.png"><img src="img/wiki-tree-light-phone.png" width="240" alt="wiki-tree light phone"></a> |

### Colour schemes

`shell-wide` in the contrast and graphite schemes (desktop):

<a href="img/shell-wide-dark-contrast-desktop.png"><img src="img/shell-wide-dark-contrast-desktop.png" width="240" alt="shell-wide-dark-contrast-desktop"></a> <a href="img/shell-wide-dark-graphite-desktop.png"><img src="img/shell-wide-dark-graphite-desktop.png" width="240" alt="shell-wide-dark-graphite-desktop"></a> <a href="img/shell-wide-light-contrast-desktop.png"><img src="img/shell-wide-light-contrast-desktop.png" width="240" alt="shell-wide-light-contrast-desktop"></a> <a href="img/shell-wide-light-graphite-desktop.png"><img src="img/shell-wide-light-graphite-desktop.png" width="240" alt="shell-wide-light-graphite-desktop"></a>
