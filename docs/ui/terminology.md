# Terminology

One word per concept, the same in the app, the CLI docs (`docs/tools/`) and
the ADRs. Fixes audit A99–A107. NN/g: "Users should not have to wonder
whether different words, situations, or actions mean the same
thing"[^nng].

## Glossary

| Word | Means | Use | Don't use |
|---|---|---|---|
| **workspace** | A directory `ws` made with one or more repos checked out | When talking about files, paths, repos, removal: "Remove deletes the workspace" | For the thing in the Agents list |
| **agent** | A Claude Code (or ws runner) session working in a workspace | The Agents section, its rows, "New agent", "Stop agent" | "session" (except the session id fact), "entry", "job" |
| **Inbox** | The section listing what agents ask and tell the person | "Inbox", groups "Waiting for you" and "Earlier" | "notifications", "mail" |
| **question** | Something an agent asks the person and waits to have answered | "fix-login asks", "Send" | "prompt" (that's Claude's own dialog) |
| **blocked action** | Something Claude Code's permission check refused to run | "Claude Code blocked an action", "Allow this action", "Review", "Dismiss" (close it without allowing it) | "approval request" (that's an agent asking), "denied" |
| **ended** | An agent that has exited and can't be started again (a `ws` runner or headless agent) | "This agent has ended." | "stopped" for one that can't be resumed |
| **shell** | An interactive terminal in a workspace, with no agent | "New shell", rows in Agents that have only a shell | "shell workspace" in titles |
| **environment** | A machine enrolled with `ws env` that runs agents, reviews and loops; "this machine" is the local one | Badges, filters, pickers: "Environment: mini" | "env", "host" (a forge host is something else), "machine" (except "this machine") |
| **stale shell** | A shell started before the ws daemon, with an old process environment | The chip "Started before the daemon" | "old environment" (audit A102) |
| **scope** | The environments an agent may start children on | "Scope: mini, studio" | "default_scope" in text |
| **child** / **parent** | An agent started by another agent (`ws machine spawn`) and the one that started it | "Started by fix-login", "3 children" | "↳" alone without words |
| **repo** | A git repository in the cache | "Repos", "Add repo", "Fetch" | "repository" in buttons (fine in prose) |
| **forge** | GitHub or Forgejo/Gitea host | Settings › Forges; "Open on GitHub" / "Open on Forgejo" by the PR's forge | "GitHub" when the forge may be Forgejo (audit A103) |
| **pull request (PR)** | A forge pull request | "PR" in dense labels, "pull request" in sentences; never both in one sentence | |
| **review** | A structured review run of a PR by review agents | "Review", "Review again", "Reviews" | "check" (that's the poll: `Check now`) |
| **reviewer profile** | A named set of instructions for one review agent (`ws review profiles`) | Settings › Reviews › "Reviewer profiles" | "profile" alone outside settings, "reviewer" for the person |
| **review agent** | The agent that runs a review | Tab "Review agent" | |
| **finding** | One issue a review reports, with a priority | "Findings", "Must fix" | "comment" for a finding |
| **decision** | What to do with a finding: **Comment**, **Fix** or **Skip** | Segmented control | |
| **verdict** | The review event posted to the forge: Comment, Approve, Request changes | Post a review › "Verdict" | "Event" (audit A103) |
| **loop** | A schedule that starts an agent run periodically | "Loops", "New loop" | |
| **run** | One agent started by a loop | "Run now", "Runs", "Run 12" | "tick" (internal: the scheduler's check) |
| **gate script** | A loop's script that decides whether a run starts | | |
| **memory** | Key/value notes a loop's runs keep | "Memory", "Add memory" | |
| **artifact** | A file shared with agents (`ws machine artifact`) | "Artifacts", "Upload" | "document" for any artifact (only for Markdown kind) |
| **thread** / **comment** | A comment thread on an artifact / one message in it | "Resolve thread", "Reply" | |
| **wiki page** / **scope** | A Markdown page / where it lives: repo, project, local, global | "New page", "Scope: repo" | |
| **status** | Agent status | Working · Needs input · Idle · Done · Starting · Stopped · Running · Handing over · Unknown | "Waiting" for idle (audit A101); idle is not "needs input" |
| **needs input** | An agent is blocked on a question or permission prompt | Badge "3 need input"; group "Needs input" | "waiting for you", "waiting" (those words are for questions, below) |

## Question states

Use these words exactly.

| Words | When |
|---|---|
| **Waiting for answer** | The banner on an agent with an open question; with several, "Waiting for answer (3)" |
| **Not picked up yet** | The person answered and the agent hasn't read it |
| **Not delivered yet** | ws couldn't tell the agent yet, for example because Claude shows a dialog; shown with "Open session" |
| **Folder not trusted** | ws couldn't record trust for the agent's folder; shown with "Open terminal" |
| **Withdrawn by the agent** | The agent took the question back |

## Verbs

| Verb | Means | Not |
|---|---|---|
| **Remove** | Take something away that `ws` created: agent + its workspace, repo from cache, environment, review agent | Delete |
| **Delete** | Destroy user content that can't come back: artifact, wiki page, loop, memory key, profile | Remove |
| **Clear** | Empty a collection: history, memory, filters | Delete all |
| **Stop** | End a running process; can be resumed | Kill, Cancel |
| **Resume** | Restart one stopped agent's session | Restore |
| **Restore** | Restart every stopped agent on this machine at once, like `ws restore`: "Restore stopped agents" | Resume |
| **Hide** / **Unhide** | Take an agent out of default lists, or put it back | Show (that's the "Show hidden" filter) |
| **Attach** / **Detach** | Connect or disconnect the terminal view | Open, Close |
| **Dismiss** / **Restore** | Move a PR out of or back into the review queue | Archive |
| **Fetch** | Update a cached repo from its remote | Refresh, Sync |
| **Sync** | Update the global wiki cache | Fetch |
| **Retry** | Repeat a failed load or action | Reload, Refresh |
| **Reload** | Drop the local draft and load the saved version (edit conflicts) | Retry |
| **Refresh** | Reload data that may be stale, with no failure involved | Retry |
| **Copy** | Copy to the clipboard; feedback "Copied" | |
| **Cancel** | Close a form or confirm without doing anything | for cancelling a server operation: say "Stop" |

## Writing rules

1. **Sentence case** everywhere: buttons, titles, tabs, menu items, headings ("Open in editor", "Open stats"; audit A107). Proper nouns keep their capitals: GitHub, Forgejo, Claude Code, ws.
2. **Buttons start with a verb** and name the object when it isn't obvious: "New agent", "Remove repo", "Post review", "Run now". Not "OK", "Yes", "Submit", "Confirm".
3. **`…` (one character) when the button opens a form, menu choice or confirmation** before acting: "Rename…", "Remove…", "New agent…", "Watched repos…". Never three dots `...`.
4. **Confirm dialog**: title is the question "Remove agent fix-login?"; body says what is lost and what stays; the button repeats the verb: "Remove", "Delete page", "Clear history". Cancel is "Cancel" (not "Keep", audit A100).
5. **Toasts**: past tense for done ("Removed repo owner/name"), "Couldn't …" for failures, present progressive only in pending text ("Cloning…").
6. **Contractions** are fine (can't, isn't, couldn't); the tone is plain and short.
7. **No CLI commands, flags or config keys as the only explanation** in the UI (audit A106). When a command helps, put it after the plain sentence, in `code`, inside a "Details" disclosure or helper text: "Install the GitHub CLI and sign in. `brew install gh`" only on macOS.
8. **Numbers**: digits, with singular/plural handled ("1 environment", "2 environments"). Use `Intl.PluralRules`, not "(s)".
9. **Names** of agents, repos and pages appear as they are, in Body weight, not quoted, except inside sentences where quotes help: Delete page "Setup"?
10. **Status text** uses the status words above, exactly.

## Renames this implies

| Today | Becomes | Where |
|---|---|---|
| "Workspaces" (Agents list nav), "All workspaces", "No workspaces yet." | "Agents", "All agents", "No agents yet" | Sidebar.tsx:177-215 |
| "Rename workspace" | "Rename agent" (shells: "Rename shell") | EntryPane.tsx:133 |
| "New shell workspace" / "Open shell" | "New shell" / "Start shell" | NewShellDialog.tsx |
| "Restore stopped" / "Restore stopped (this machine)" | "Restore stopped agents"; the result toast names the machine | AgentsActions.tsx:16 |
| "Open..." | "Open ▾" (menu button) | EntryPane.tsx |
| "Open in Editor", "Open Stats" | "Open in editor", "Open stats" | EntryPane.tsx:278, StatsBar.tsx |
| "old environment" chip | "Started before the daemon" | EntryPane.tsx:360 |
| "Waiting" (idle), "N waiting for you" | "Idle", "N need input" | status.ts, App.tsx:223 |
| "Event" | "Verdict" | CommentDialog.tsx:126 |
| "Open on GitHub" for every forge | "Open on {forge name}" | ReviewsPane.tsx, actionsSlice.ts:96 |
| "Restart" and "Restart daemon" | "Restart daemon" in both | ModelsGroup.tsx:278, EnvironmentSettingsCard.tsx:107 |
| Models › "Roles" | Models › "Model roles" | ModelsGroup.tsx:891 |
| "Keep" (cancel in Remove environment) | "Cancel" | RemoveEnvironmentDialog.tsx |
| "Run code on {env}?" / "Run on {env}" | "Allow this script to run on {env}?" / "Save and allow" | ConfirmRemoteCodeDialog.tsx |
| "Reload" / "Refresh" after errors | "Retry" | MemoryDialog, HistoryCard, ArtifactsPane |
| "Loading..." | spinner + "Loading {thing}" | everywhere |

## References

[^nng]: Jakob Nielsen, "10 Usability Heuristics for User Interface Design," Nielsen Norman Group. <https://www.nngroup.com/articles/ten-usability-heuristics/> (accessed 2026-12-02). "Users should not have to wonder whether different words, situations, or actions mean the same thing."
