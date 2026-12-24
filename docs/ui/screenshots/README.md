# Screenshots of the app

These are screenshots of the app **as built** (`desktop/`, run with the Vite dev server and the mock backends in
`desktop/test/`), not of the mockups. They are generated, so don't edit them by hand: regenerate them with the
committed script, [`shoot-app.mjs`](shoot-app.mjs), after a UI change ([how](../mockups.md#screenshots-of-the-app)):

```bash
PW_DIR=~/pw node docs/ui/screenshots/shoot-app.mjs                  # this gallery, plus the layout checks
PW_DIR=~/pw node docs/ui/screenshots/shoot-app.mjs --only agents    # screens whose id contains "agents"
PW_DIR=~/pw node docs/ui/screenshots/shoot-app.mjs --list           # the screens and the mockup screen each one is compared with
```

The mockups they are compared with are in [`../mockups/`](../mockups/index.html) (gallery:
[`../mockups/README.md`](../mockups/README.md)). The comparison, with the layout checks, is in
[`impl-check.md`](../../design/ui-ux/impl-check.md).

| Item | Value |
|---|---|
| Desktop | 1440 × 900, device scale 1 |
| Phone | 390 × 844, device scale 3 as the task specifies, `isMobile`, `hasTouch` (PNG is 1170 × 2532) |
| Themes | dark and light, scheme Default; High contrast and Graphite for one screen each |
| Motion | `prefers-reduced-motion: reduce` |
| Data | the mock data in `desktop/test/tauri-mock.js` (and `web-mock.js` for the web build) |
| Names | `<screen-id>-<theme>[-<scheme>]-<width>.png` |

`desktop/README.md` links its own set, `desktop/docs/*.png`, which `--readme` regenerates (dark theme, the sizes in
`readme-shots.mjs`).


## Coverage

Every screen is shot in **dark and light, at desktop and phone** (four images), except:

- **More sheet** exists only on a phone, so it has two (dark, light).
- **Settings › Appearance, web build** has one (dark, desktop): the web shell with the web mock is otherwise identical.
- **High contrast** (Settings › Appearance, light, phone) and **Graphite** (Agent detail, dark, desktop) are one shot each, as the task asks;
  the Agent detail High contrast one is in the table too.

The contrast and tap-target checks run on the same shots.

Two shots are scripted where a real tap does not work, and say so in `shoot-app.mjs`: the *Keyboard shortcuts* button
on a phone (F9) and *Comment on 1…* in the Reviews report footer on a phone (F12, it sits under the bottom bar).
The pointer is parked in the bottom-right corner before each capture so no hover tooltip is painted over the shot.

## Gallery

| Screen | Theme | Width | Image | Mockup screen |
|---|---|---|---|---|
| Inbox list | dark | desktop (1440 × 900) | [inbox-list-dark-desktop.png](inbox-list-dark-desktop.png) | [inbox.html#inbox-list](../mockups/inbox.html#inbox-list) |
| Inbox list | dark | phone (390 × 844) | [inbox-list-dark-phone.png](inbox-list-dark-phone.png) | [inbox.html#inbox-list](../mockups/inbox.html#inbox-list) |
| Inbox list | light | desktop (1440 × 900) | [inbox-list-light-desktop.png](inbox-list-light-desktop.png) | [inbox.html#inbox-list](../mockups/inbox.html#inbox-list) |
| Inbox list | light | phone (390 × 844) | [inbox-list-light-phone.png](inbox-list-light-phone.png) | [inbox.html#inbox-list](../mockups/inbox.html#inbox-list) |
| Inbox question | dark | desktop (1440 × 900) | [inbox-question-dark-desktop.png](inbox-question-dark-desktop.png) | [inbox.html#inbox-question](../mockups/inbox.html#inbox-question) |
| Inbox question | dark | phone (390 × 844) | [inbox-question-dark-phone.png](inbox-question-dark-phone.png) | [inbox.html#inbox-question](../mockups/inbox.html#inbox-question) |
| Inbox question | light | desktop (1440 × 900) | [inbox-question-light-desktop.png](inbox-question-light-desktop.png) | [inbox.html#inbox-question](../mockups/inbox.html#inbox-question) |
| Inbox question | light | phone (390 × 844) | [inbox-question-light-phone.png](inbox-question-light-phone.png) | [inbox.html#inbox-question](../mockups/inbox.html#inbox-question) |
| Inbox child question | dark | desktop (1440 × 900) | [inbox-child-question-dark-desktop.png](inbox-child-question-dark-desktop.png) | [inbox.html#inbox-child-question](../mockups/inbox.html#inbox-child-question) |
| Inbox child question | dark | phone (390 × 844) | [inbox-child-question-dark-phone.png](inbox-child-question-dark-phone.png) | [inbox.html#inbox-child-question](../mockups/inbox.html#inbox-child-question) |
| Inbox child question | light | desktop (1440 × 900) | [inbox-child-question-light-desktop.png](inbox-child-question-light-desktop.png) | [inbox.html#inbox-child-question](../mockups/inbox.html#inbox-child-question) |
| Inbox child question | light | phone (390 × 844) | [inbox-child-question-light-phone.png](inbox-child-question-light-phone.png) | [inbox.html#inbox-child-question](../mockups/inbox.html#inbox-child-question) |
| Inbox message | dark | desktop (1440 × 900) | [inbox-message-dark-desktop.png](inbox-message-dark-desktop.png) | [inbox.html#inbox-message](../mockups/inbox.html#inbox-message) |
| Inbox message | dark | phone (390 × 844) | [inbox-message-dark-phone.png](inbox-message-dark-phone.png) | [inbox.html#inbox-message](../mockups/inbox.html#inbox-message) |
| Inbox message | light | desktop (1440 × 900) | [inbox-message-light-desktop.png](inbox-message-light-desktop.png) | [inbox.html#inbox-message](../mockups/inbox.html#inbox-message) |
| Inbox message | light | phone (390 × 844) | [inbox-message-light-phone.png](inbox-message-light-phone.png) | [inbox.html#inbox-message](../mockups/inbox.html#inbox-message) |
| Inbox long question | dark | desktop (1440 × 900) | [inbox-long-question-dark-desktop.png](inbox-long-question-dark-desktop.png) | [inbox.html#inbox-question](../mockups/inbox.html#inbox-question) |
| Inbox long question | dark | phone (390 × 844) | [inbox-long-question-dark-phone.png](inbox-long-question-dark-phone.png) | [inbox.html#inbox-question](../mockups/inbox.html#inbox-question) |
| Inbox long question | light | desktop (1440 × 900) | [inbox-long-question-light-desktop.png](inbox-long-question-light-desktop.png) | [inbox.html#inbox-question](../mockups/inbox.html#inbox-question) |
| Inbox long question | light | phone (390 × 844) | [inbox-long-question-light-phone.png](inbox-long-question-light-phone.png) | [inbox.html#inbox-question](../mockups/inbox.html#inbox-question) |
| Inbox answer held | dark | desktop (1440 × 900) | [inbox-question-held-dark-desktop.png](inbox-question-held-dark-desktop.png) | [inbox.html#inbox-question-held](../mockups/inbox.html#inbox-question-held) |
| Inbox answer held | dark | phone (390 × 844) | [inbox-question-held-dark-phone.png](inbox-question-held-dark-phone.png) | [inbox.html#inbox-question-held](../mockups/inbox.html#inbox-question-held) |
| Inbox answer held | light | desktop (1440 × 900) | [inbox-question-held-light-desktop.png](inbox-question-held-light-desktop.png) | [inbox.html#inbox-question-held](../mockups/inbox.html#inbox-question-held) |
| Inbox answer held | light | phone (390 × 844) | [inbox-question-held-light-phone.png](inbox-question-held-light-phone.png) | [inbox.html#inbox-question-held](../mockups/inbox.html#inbox-question-held) |
| Inbox answered | dark | desktop (1440 × 900) | [inbox-question-answered-dark-desktop.png](inbox-question-answered-dark-desktop.png) | [inbox.html#inbox-question-answered](../mockups/inbox.html#inbox-question-answered) |
| Inbox answered | dark | phone (390 × 844) | [inbox-question-answered-dark-phone.png](inbox-question-answered-dark-phone.png) | [inbox.html#inbox-question-answered](../mockups/inbox.html#inbox-question-answered) |
| Inbox answered | light | desktop (1440 × 900) | [inbox-question-answered-light-desktop.png](inbox-question-answered-light-desktop.png) | [inbox.html#inbox-question-answered](../mockups/inbox.html#inbox-question-answered) |
| Inbox answered | light | phone (390 × 844) | [inbox-question-answered-light-phone.png](inbox-question-answered-light-phone.png) | [inbox.html#inbox-question-answered](../mockups/inbox.html#inbox-question-answered) |
| Agents list | dark | desktop (1440 × 900) | [agents-list-dark-desktop.png](agents-list-dark-desktop.png) | [agents.html#agents-list](../mockups/agents.html#agents-list) |
| Agents list | dark | phone (390 × 844 (×3)) | [agents-list-dark-phone.png](agents-list-dark-phone.png) | [agents.html#agents-list](../mockups/agents.html#agents-list) |
| Agents list | light | desktop (1440 × 900) | [agents-list-light-desktop.png](agents-list-light-desktop.png) | [agents.html#agents-list](../mockups/agents.html#agents-list) |
| Agents list | light | phone (390 × 844 (×3)) | [agents-list-light-phone.png](agents-list-light-phone.png) | [agents.html#agents-list](../mockups/agents.html#agents-list) |
| Agent detail (Working agent) | dark / High contrast | desktop (1440 × 900) | [agents-detail-dark-contrast-desktop.png](agents-detail-dark-contrast-desktop.png) | [agents.html#agents-detail](../mockups/agents.html#agents-detail) |
| Agent detail (Working agent) | dark | desktop (1440 × 900) | [agents-detail-dark-desktop.png](agents-detail-dark-desktop.png) | [agents.html#agents-detail](../mockups/agents.html#agents-detail) |
| Agent detail (Working agent) | dark / Graphite | desktop (1440 × 900) | [agents-detail-dark-graphite-desktop.png](agents-detail-dark-graphite-desktop.png) | [agents.html#agents-detail](../mockups/agents.html#agents-detail) |
| Agent detail (Working agent) | dark | phone (390 × 844 (×3)) | [agents-detail-dark-phone.png](agents-detail-dark-phone.png) | [agents.html#agents-detail](../mockups/agents.html#agents-detail) |
| Agent detail (Working agent) | light | desktop (1440 × 900) | [agents-detail-light-desktop.png](agents-detail-light-desktop.png) | [agents.html#agents-detail](../mockups/agents.html#agents-detail) |
| Agent detail (Working agent) | light | phone (390 × 844 (×3)) | [agents-detail-light-phone.png](agents-detail-light-phone.png) | [agents.html#agents-detail](../mockups/agents.html#agents-detail) |
| Conversation of an agent that needs input | dark | desktop (1440 × 900) | [conversation-needs-input-dark-desktop.png](conversation-needs-input-dark-desktop.png) | [conversation.html#conversation-needs-input](../mockups/conversation.html#conversation-needs-input) |
| Conversation of an agent that needs input | dark | phone (390 × 844 (×3)) | [conversation-needs-input-dark-phone.png](conversation-needs-input-dark-phone.png) | [conversation.html#conversation-needs-input](../mockups/conversation.html#conversation-needs-input) |
| Conversation of an agent that needs input | light | desktop (1440 × 900) | [conversation-needs-input-light-desktop.png](conversation-needs-input-light-desktop.png) | [conversation.html#conversation-needs-input](../mockups/conversation.html#conversation-needs-input) |
| Conversation of an agent that needs input | light | phone (390 × 844 (×3)) | [conversation-needs-input-light-phone.png](conversation-needs-input-light-phone.png) | [conversation.html#conversation-needs-input](../mockups/conversation.html#conversation-needs-input) |
| Agent, Terminal tab | dark | desktop (1440 × 900) | [terminal-tab-dark-desktop.png](terminal-tab-dark-desktop.png) | [conversation.html#terminal-view](../mockups/conversation.html#terminal-view) |
| Agent, Terminal tab | dark | phone (390 × 844 (×3)) | [terminal-tab-dark-phone.png](terminal-tab-dark-phone.png) | [conversation.html#terminal-view](../mockups/conversation.html#terminal-view) |
| Agent, Terminal tab | light | desktop (1440 × 900) | [terminal-tab-light-desktop.png](terminal-tab-light-desktop.png) | [conversation.html#terminal-view](../mockups/conversation.html#terminal-view) |
| Agent, Terminal tab | light | phone (390 × 844 (×3)) | [terminal-tab-light-phone.png](terminal-tab-light-phone.png) | [conversation.html#terminal-view](../mockups/conversation.html#terminal-view) |
| New agent drawer | dark | desktop (1440 × 900) | [agents-new-drawer-dark-desktop.png](agents-new-drawer-dark-desktop.png) | [create.html#create-agent](../mockups/create.html#create-agent) |
| New agent drawer | dark | phone (390 × 844 (×3)) | [agents-new-drawer-dark-phone.png](agents-new-drawer-dark-phone.png) | [create.html#create-agent](../mockups/create.html#create-agent) |
| New agent drawer | light | desktop (1440 × 900) | [agents-new-drawer-light-desktop.png](agents-new-drawer-light-desktop.png) | [create.html#create-agent](../mockups/create.html#create-agent) |
| New agent drawer | light | phone (390 × 844 (×3)) | [agents-new-drawer-light-phone.png](agents-new-drawer-light-phone.png) | [create.html#create-agent](../mockups/create.html#create-agent) |
| Reviews list | dark | desktop (1440 × 900) | [reviews-list-dark-desktop.png](reviews-list-dark-desktop.png) | [reviews.html#reviews-list](../mockups/reviews.html#reviews-list) |
| Reviews list | dark | phone (390 × 844 (×3)) | [reviews-list-dark-phone.png](reviews-list-dark-phone.png) | [reviews.html#reviews-list](../mockups/reviews.html#reviews-list) |
| Reviews list | light | desktop (1440 × 900) | [reviews-list-light-desktop.png](reviews-list-light-desktop.png) | [reviews.html#reviews-list](../mockups/reviews.html#reviews-list) |
| Reviews list | light | phone (390 × 844 (×3)) | [reviews-list-light-phone.png](reviews-list-light-phone.png) | [reviews.html#reviews-list](../mockups/reviews.html#reviews-list) |
| Pull request (To review) | dark | desktop (1440 × 900) | [reviews-pr-dark-desktop.png](reviews-pr-dark-desktop.png) | [reviews.html#reviews-pr](../mockups/reviews.html#reviews-pr) |
| Pull request (To review) | dark | phone (390 × 844 (×3)) | [reviews-pr-dark-phone.png](reviews-pr-dark-phone.png) | [reviews.html#reviews-pr](../mockups/reviews.html#reviews-pr) |
| Pull request (To review) | light | desktop (1440 × 900) | [reviews-pr-light-desktop.png](reviews-pr-light-desktop.png) | [reviews.html#reviews-pr](../mockups/reviews.html#reviews-pr) |
| Pull request (To review) | light | phone (390 × 844 (×3)) | [reviews-pr-light-phone.png](reviews-pr-light-phone.png) | [reviews.html#reviews-pr](../mockups/reviews.html#reviews-pr) |
| Findings report of a reviewed PR | dark | desktop (1440 × 900) | [reviews-report-dark-desktop.png](reviews-report-dark-desktop.png) | [report.html#report-findings](../mockups/report.html#report-findings) |
| Findings report of a reviewed PR | dark | phone (390 × 844 (×3)) | [reviews-report-dark-phone.png](reviews-report-dark-phone.png) | [report.html#report-findings](../mockups/report.html#report-findings) |
| Findings report of a reviewed PR | light | desktop (1440 × 900) | [reviews-report-light-desktop.png](reviews-report-light-desktop.png) | [report.html#report-findings](../mockups/report.html#report-findings) |
| Findings report of a reviewed PR | light | phone (390 × 844 (×3)) | [reviews-report-light-phone.png](reviews-report-light-phone.png) | [report.html#report-findings](../mockups/report.html#report-findings) |
| Findings report, one finding marked Comment | dark | desktop (1440 × 900) | [reviews-report-decided-dark-desktop.png](reviews-report-decided-dark-desktop.png) | [report.html#report-findings](../mockups/report.html#report-findings) |
| Findings report, one finding marked Comment | dark | phone (390 × 844 (×3)) | [reviews-report-decided-dark-phone.png](reviews-report-decided-dark-phone.png) | [report.html#report-findings](../mockups/report.html#report-findings) |
| Findings report, one finding marked Comment | light | desktop (1440 × 900) | [reviews-report-decided-light-desktop.png](reviews-report-decided-light-desktop.png) | [report.html#report-findings](../mockups/report.html#report-findings) |
| Findings report, one finding marked Comment | light | phone (390 × 844 (×3)) | [reviews-report-decided-light-phone.png](reviews-report-decided-light-phone.png) | [report.html#report-findings](../mockups/report.html#report-findings) |
| Post a review drawer (Reviews › Post) | dark | desktop (1440 × 900) | [reviews-post-drawer-dark-desktop.png](reviews-post-drawer-dark-desktop.png) | [report.html#report-post](../mockups/report.html#report-post) |
| Post a review drawer (Reviews › Post) | dark | phone (390 × 844 (×3)) | [reviews-post-drawer-dark-phone.png](reviews-post-drawer-dark-phone.png) | [report.html#report-post](../mockups/report.html#report-post) |
| Post a review drawer (Reviews › Post) | light | desktop (1440 × 900) | [reviews-post-drawer-light-desktop.png](reviews-post-drawer-light-desktop.png) | [report.html#report-post](../mockups/report.html#report-post) |
| Post a review drawer (Reviews › Post) | light | phone (390 × 844 (×3)) | [reviews-post-drawer-light-phone.png](reviews-post-drawer-light-phone.png) | [report.html#report-post](../mockups/report.html#report-post) |
| Loops list, grouped by environment | dark | desktop (1440 × 900) | [loops-list-dark-desktop.png](loops-list-dark-desktop.png) | [loops.html#loops-list](../mockups/loops.html#loops-list) |
| Loops list, grouped by environment | dark | phone (390 × 844 (×3)) | [loops-list-dark-phone.png](loops-list-dark-phone.png) | [loops.html#loops-list](../mockups/loops.html#loops-list) |
| Loops list, grouped by environment | light | desktop (1440 × 900) | [loops-list-light-desktop.png](loops-list-light-desktop.png) | [loops.html#loops-list](../mockups/loops.html#loops-list) |
| Loops list, grouped by environment | light | phone (390 × 844 (×3)) | [loops-list-light-phone.png](loops-list-light-phone.png) | [loops.html#loops-list](../mockups/loops.html#loops-list) |
| Loop detail (cards, history, memory) | dark | desktop (1440 × 900) | [loops-detail-dark-desktop.png](loops-detail-dark-desktop.png) | [loops.html#loops-detail](../mockups/loops.html#loops-detail) |
| Loop detail (cards, history, memory) | dark | phone (390 × 844 (×3)) | [loops-detail-dark-phone.png](loops-detail-dark-phone.png) | [loops.html#loops-detail](../mockups/loops.html#loops-detail) |
| Loop detail (cards, history, memory) | light | desktop (1440 × 900) | [loops-detail-light-desktop.png](loops-detail-light-desktop.png) | [loops.html#loops-detail](../mockups/loops.html#loops-detail) |
| Loop detail (cards, history, memory) | light | phone (390 × 844 (×3)) | [loops-detail-light-phone.png](loops-detail-light-phone.png) | [loops.html#loops-detail](../mockups/loops.html#loops-detail) |
| New loop form | dark | desktop (1440 × 900) | [loops-form-dark-desktop.png](loops-form-dark-desktop.png) | [loops.html#loops-form](../mockups/loops.html#loops-form) |
| New loop form | dark | phone (390 × 844 (×3)) | [loops-form-dark-phone.png](loops-form-dark-phone.png) | [loops.html#loops-form](../mockups/loops.html#loops-form) |
| New loop form | light | desktop (1440 × 900) | [loops-form-light-desktop.png](loops-form-light-desktop.png) | [loops.html#loops-form](../mockups/loops.html#loops-form) |
| New loop form | light | phone (390 × 844 (×3)) | [loops-form-light-phone.png](loops-form-light-phone.png) | [loops.html#loops-form](../mockups/loops.html#loops-form) |
| Repos list | dark | desktop (1440 × 900) | [repos-list-dark-desktop.png](repos-list-dark-desktop.png) | [repos.html#repos-list](../mockups/repos.html#repos-list) |
| Repos list | dark | phone (390 × 844 (×3)) | [repos-list-dark-phone.png](repos-list-dark-phone.png) | [repos.html#repos-list](../mockups/repos.html#repos-list) |
| Repos list | light | desktop (1440 × 900) | [repos-list-light-desktop.png](repos-list-light-desktop.png) | [repos.html#repos-list](../mockups/repos.html#repos-list) |
| Repos list | light | phone (390 × 844 (×3)) | [repos-list-light-phone.png](repos-list-light-phone.png) | [repos.html#repos-list](../mockups/repos.html#repos-list) |
| Repo detail | dark | desktop (1440 × 900) | [repos-detail-dark-desktop.png](repos-detail-dark-desktop.png) | [repos.html#repos-detail](../mockups/repos.html#repos-detail) |
| Repo detail | dark | phone (390 × 844 (×3)) | [repos-detail-dark-phone.png](repos-detail-dark-phone.png) | [repos.html#repos-detail](../mockups/repos.html#repos-detail) |
| Repo detail | light | desktop (1440 × 900) | [repos-detail-light-desktop.png](repos-detail-light-desktop.png) | [repos.html#repos-detail](../mockups/repos.html#repos-detail) |
| Repo detail | light | phone (390 × 844 (×3)) | [repos-detail-light-phone.png](repos-detail-light-phone.png) | [repos.html#repos-detail](../mockups/repos.html#repos-detail) |
| Artifacts list | dark | desktop (1440 × 900) | [artifacts-list-dark-desktop.png](artifacts-list-dark-desktop.png) | [artifacts.html#artifacts-list](../mockups/artifacts.html#artifacts-list) |
| Artifacts list | dark | phone (390 × 844 (×3)) | [artifacts-list-dark-phone.png](artifacts-list-dark-phone.png) | [artifacts.html#artifacts-list](../mockups/artifacts.html#artifacts-list) |
| Artifacts list | light | desktop (1440 × 900) | [artifacts-list-light-desktop.png](artifacts-list-light-desktop.png) | [artifacts.html#artifacts-list](../mockups/artifacts.html#artifacts-list) |
| Artifacts list | light | phone (390 × 844 (×3)) | [artifacts-list-light-phone.png](artifacts-list-light-phone.png) | [artifacts.html#artifacts-list](../mockups/artifacts.html#artifacts-list) |
| Markdown artifact with comments | dark | desktop (1440 × 900) | [artifacts-markdown-dark-desktop.png](artifacts-markdown-dark-desktop.png) | [artifacts.html#artifacts-markdown](../mockups/artifacts.html#artifacts-markdown) |
| Markdown artifact with comments | dark | phone (390 × 844 (×3)) | [artifacts-markdown-dark-phone.png](artifacts-markdown-dark-phone.png) | [artifacts.html#artifacts-markdown](../mockups/artifacts.html#artifacts-markdown) |
| Markdown artifact with comments | light | desktop (1440 × 900) | [artifacts-markdown-light-desktop.png](artifacts-markdown-light-desktop.png) | [artifacts.html#artifacts-markdown](../mockups/artifacts.html#artifacts-markdown) |
| Markdown artifact with comments | light | phone (390 × 844 (×3)) | [artifacts-markdown-light-phone.png](artifacts-markdown-light-phone.png) | [artifacts.html#artifacts-markdown](../mockups/artifacts.html#artifacts-markdown) |
| Wiki page | dark | desktop (1440 × 900) | [wiki-page-dark-desktop.png](wiki-page-dark-desktop.png) | [wiki.html#wiki-page](../mockups/wiki.html#wiki-page) |
| Wiki page | dark | phone (390 × 844 (×3)) | [wiki-page-dark-phone.png](wiki-page-dark-phone.png) | [wiki.html#wiki-page](../mockups/wiki.html#wiki-page) |
| Wiki page | light | desktop (1440 × 900) | [wiki-page-light-desktop.png](wiki-page-light-desktop.png) | [wiki.html#wiki-page](../mockups/wiki.html#wiki-page) |
| Wiki page | light | phone (390 × 844 (×3)) | [wiki-page-light-phone.png](wiki-page-light-phone.png) | [wiki.html#wiki-page](../mockups/wiki.html#wiki-page) |
| Wiki editor | dark | desktop (1440 × 900) | [wiki-editor-dark-desktop.png](wiki-editor-dark-desktop.png) | [wiki.html#wiki-editor](../mockups/wiki.html#wiki-editor) |
| Wiki editor | dark | phone (390 × 844 (×3)) | [wiki-editor-dark-phone.png](wiki-editor-dark-phone.png) | [wiki.html#wiki-editor](../mockups/wiki.html#wiki-editor) |
| Wiki editor | light | desktop (1440 × 900) | [wiki-editor-light-desktop.png](wiki-editor-light-desktop.png) | [wiki.html#wiki-editor](../mockups/wiki.html#wiki-editor) |
| Wiki editor | light | phone (390 × 844 (×3)) | [wiki-editor-light-phone.png](wiki-editor-light-phone.png) | [wiki.html#wiki-editor](../mockups/wiki.html#wiki-editor) |
| Stats section | dark | desktop (1440 × 900) | [stats-page-dark-desktop.png](stats-page-dark-desktop.png) | [stats.html#stats-overview](../mockups/stats.html#stats-overview) |
| Stats section | dark | phone (390 × 844 (×3)) | [stats-page-dark-phone.png](stats-page-dark-phone.png) | [stats.html#stats-overview](../mockups/stats.html#stats-overview) |
| Stats section | light | desktop (1440 × 900) | [stats-page-light-desktop.png](stats-page-light-desktop.png) | [stats.html#stats-overview](../mockups/stats.html#stats-overview) |
| Stats section | light | phone (390 × 844 (×3)) | [stats-page-light-phone.png](stats-page-light-phone.png) | [stats.html#stats-overview](../mockups/stats.html#stats-overview) |
| Settings › Appearance | dark | desktop (1440 × 900) | [settings-appearance-dark-desktop.png](settings-appearance-dark-desktop.png) | [shell.html#shell-appearance](../mockups/shell.html#shell-appearance) |
| Settings › Appearance | dark | phone (390 × 844 (×3)) | [settings-appearance-dark-phone.png](settings-appearance-dark-phone.png) | [shell.html#shell-appearance](../mockups/shell.html#shell-appearance) |
| Settings › Appearance | light / High contrast | phone (390 × 844 (×3)) | [settings-appearance-light-contrast-phone.png](settings-appearance-light-contrast-phone.png) | [shell.html#shell-appearance](../mockups/shell.html#shell-appearance) |
| Settings › Appearance | light | desktop (1440 × 900) | [settings-appearance-light-desktop.png](settings-appearance-light-desktop.png) | [shell.html#shell-appearance](../mockups/shell.html#shell-appearance) |
| Settings › Appearance | light | phone (390 × 844 (×3)) | [settings-appearance-light-phone.png](settings-appearance-light-phone.png) | [shell.html#shell-appearance](../mockups/shell.html#shell-appearance) |
| Settings › Models | dark | desktop (1440 × 900) | [settings-models-dark-desktop.png](settings-models-dark-desktop.png) | [settings-2.html#settings-models](../mockups/settings-2.html#settings-models) |
| Settings › Models | dark | phone (390 × 844 (×3)) | [settings-models-dark-phone.png](settings-models-dark-phone.png) | [settings-2.html#settings-models](../mockups/settings-2.html#settings-models) |
| Settings › Models | light | desktop (1440 × 900) | [settings-models-light-desktop.png](settings-models-light-desktop.png) | [settings-2.html#settings-models](../mockups/settings-2.html#settings-models) |
| Settings › Models | light | phone (390 × 844 (×3)) | [settings-models-light-phone.png](settings-models-light-phone.png) | [settings-2.html#settings-models](../mockups/settings-2.html#settings-models) |
| Settings › Environments | dark | desktop (1440 × 900) | [settings-environments-dark-desktop.png](settings-environments-dark-desktop.png) | [settings-2.html#settings-environments](../mockups/settings-2.html#settings-environments) |
| Settings › Environments | dark | phone (390 × 844 (×3)) | [settings-environments-dark-phone.png](settings-environments-dark-phone.png) | [settings-2.html#settings-environments](../mockups/settings-2.html#settings-environments) |
| Settings › Environments | light | desktop (1440 × 900) | [settings-environments-light-desktop.png](settings-environments-light-desktop.png) | [settings-2.html#settings-environments](../mockups/settings-2.html#settings-environments) |
| Settings › Environments | light | phone (390 × 844 (×3)) | [settings-environments-light-phone.png](settings-environments-light-phone.png) | [settings-2.html#settings-environments](../mockups/settings-2.html#settings-environments) |
| More sheet (phone) | dark | phone (390 × 844 (×3)) | [more-sheet-dark-phone.png](more-sheet-dark-phone.png) | [shell.html#shell-more-sheet](../mockups/shell.html#shell-more-sheet) |
| More sheet (phone) | light | phone (390 × 844 (×3)) | [more-sheet-light-phone.png](more-sheet-light-phone.png) | [shell.html#shell-more-sheet](../mockups/shell.html#shell-more-sheet) |
| Keyboard shortcuts panel | dark | desktop (1440 × 900) | [shortcuts-panel-dark-desktop.png](shortcuts-panel-dark-desktop.png) | [shell.html#shell-shortcuts](../mockups/shell.html#shell-shortcuts) |
| Keyboard shortcuts panel | dark | phone (390 × 844 (×3)) | [shortcuts-panel-dark-phone.png](shortcuts-panel-dark-phone.png) | [shell.html#shell-shortcuts](../mockups/shell.html#shell-shortcuts) |
| Keyboard shortcuts panel | light | desktop (1440 × 900) | [shortcuts-panel-light-desktop.png](shortcuts-panel-light-desktop.png) | [shell.html#shell-shortcuts](../mockups/shell.html#shell-shortcuts) |
| Keyboard shortcuts panel | light | phone (390 × 844 (×3)) | [shortcuts-panel-light-phone.png](shortcuts-panel-light-phone.png) | [shell.html#shell-shortcuts](../mockups/shell.html#shell-shortcuts) |
| Toast stack (three Fetch all toasts) | dark | desktop (1440 × 900) | [toast-stack-dark-desktop.png](toast-stack-dark-desktop.png) | [shell.html#shell-toasts](../mockups/shell.html#shell-toasts) |
| Toast stack (three Fetch all toasts) | dark | phone (390 × 844 (×3)) | [toast-stack-dark-phone.png](toast-stack-dark-phone.png) | [shell.html#shell-toasts](../mockups/shell.html#shell-toasts) |
| Toast stack (three Fetch all toasts) | light | desktop (1440 × 900) | [toast-stack-light-desktop.png](toast-stack-light-desktop.png) | [shell.html#shell-toasts](../mockups/shell.html#shell-toasts) |
| Toast stack (three Fetch all toasts) | light | phone (390 × 844 (×3)) | [toast-stack-light-phone.png](toast-stack-light-phone.png) | [shell.html#shell-toasts](../mockups/shell.html#shell-toasts) |
| Confirm dialog (Remove agent) | dark | desktop (1440 × 900) | [confirm-dialog-dark-desktop.png](confirm-dialog-dark-desktop.png) | [dialogs.html#dialogs-confirm](../mockups/dialogs.html#dialogs-confirm) |
| Confirm dialog (Remove agent) | dark | phone (390 × 844 (×3)) | [confirm-dialog-dark-phone.png](confirm-dialog-dark-phone.png) | [dialogs.html#dialogs-confirm](../mockups/dialogs.html#dialogs-confirm) |
| Confirm dialog (Remove agent) | light | desktop (1440 × 900) | [confirm-dialog-light-desktop.png](confirm-dialog-light-desktop.png) | [dialogs.html#dialogs-confirm](../mockups/dialogs.html#dialogs-confirm) |
| Confirm dialog (Remove agent) | light | phone (390 × 844 (×3)) | [confirm-dialog-light-phone.png](confirm-dialog-light-phone.png) | [dialogs.html#dialogs-confirm](../mockups/dialogs.html#dialogs-confirm) |
| Settings › Appearance, web build | dark | desktop (1440 × 900) | [web-settings-appearance-dark-desktop.png](web-settings-appearance-dark-desktop.png) | [shell.html#shell-appearance](../mockups/shell.html#shell-appearance) |
