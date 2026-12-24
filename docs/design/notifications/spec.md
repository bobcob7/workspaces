<!-- Approved spec: artifact art-13fba756, revision 5, approved by the user on 2026-12-24. Copied verbatim; do not edit. Changed since only for decision 13. -->
<!-- This copy differs from artifact revision 5 by the user's later choice on decision 13: the Folder trust section and decision 13 (2026-12-24). -->
# Notifications for ws workspaces

Agents can tell you something or ask you a question. Both become items in an inbox in the web and desktop apps. Claude's own question dialog, AskUserQuestion, is switched off in new ws sessions, so its questions come through the inbox instead.

*Revision 5: trusting your workspaces folder will cover single-repo workspaces (decision 13). No questions are open. To sign off, reply "approved".*

## Problems today

- **Agents cannot send you a question.** AskUserQuestion is answered only in Claude's own session.
- **Notifications say only "needs input" or "done",** with no question or choices.

## Proposed solution

### Two commands: tell and ask

| | `ws machine send person` | `ws machine ask person` |
|---|---|---|
| Example | "The PR is ready" | "Merge now or wait for CI?" |
| The agent | Carries on | Waits for the answer |
| Closes when | You read it | It is answered or withdrawn, or its workspace is removed |

**An item holds one question**, with up to 10 choices, and always accepts free text. For a list, the agent shares an artifact for you to comment on, or asks one question after another. `ws machine withdraw` takes a question back.

### How a question travels

ws starts Claude with AskUserQuestion removed (`--disallowedTools`, tested) and a short instruction to use `ask person`, or `ask parent` in a child agent.

1. The agent runs `ws machine ask person "Merge now?" --option Yes --option Wait --wait` in the background and ends its turn.
2. You get a push or popup, and answer in either app.
3. The command prints your answer and exits, which wakes the agent.
4. If that command was killed, ws types "Your question was answered; run `ws machine inbox`" into the session. The item says "not picked up yet" until the agent reads it.

**You lose** the dialog in the terminal, previews beside choices, and some certainty, since Claude must follow an instruction. Sessions already running keep the dialog.

### In the apps

- **Inbox:** one stored list for all workspaces. Each app shows its own machine's agents.
- **Banner:** while a question is open, the agent's page shows **"Waiting for answer"** above the terminal, with the question's title and an **Answer** button that jumps to its card. It stays until the question closes.
- **Push:** a tap opens the exact question.

### Who may reach you

| Agent | Send | Ask |
|---|---|---|
| Top-level | Yes | Yes |
| Child | No, uses its parent | Asks its parent; you can answer after 10 minutes |
| Hidden by you | Listed, no popup | Listed, no popup |
| Scheduled loop run | Yes | Refused; it ends as "blocked" with its question listed |
| On another machine | Phase 3 | Phase 3; keeps AskUserQuestion until then |

## When Claude Code blocks what you approved

In auto mode, a reviewer checks risky actions before they run. I tested one approved action, deleting a branch in throwaway repos (Claude Code 2.1.358):

| Your "Yes" arrives as | Usual reviewer (Anthropic's server) | Fallback reviewer (Claude Code's own) |
|---|---|---|
| Command output | Allowed 3 of 3 | **Blocked 9 of 10** |
| Typed "run the inbox command" | – | **Blocked 3 of 3** |
| Your answer, typed into the session | Allowed 2 of 2 | Allowed 6 of 6 |
| AskUserQuestion | – | Allowed 2 of 2 |

The usual reviewer also blocked a "No" 5 of 5 times. The fallback, which I forced with a setting, runs when the server can't review a session, for example behind some gateways. After 16 February 2027 it is gone, and risky actions in those background sessions are denied.

**So the answer stays command output, and a block gets its own way forward:**

1. **The agent knows.** Claude Code tells it the action was denied. ws's instructions add: don't retry or work around it; say so and stop.
2. **You know.** A Claude Code hook reports the denial to ws. You get a push, the banner, and an item, **"Claude Code blocked this action"**, with the exact command, the reason, and the agent's last question and your answer beside it, so you can see whether they match.
3. **You can allow it.** **Allow this action** types "I approve the action that was just blocked. Run it once:" and the command. This cleared the fallback's block 3 of 3 times.
4. **Otherwise, open the session.** If it is blocked again, or no reviewer was available, the item offers only **Open session**. There you can answer Claude's own prompt, which appears after three blocks in a row, or run the command yourself.

ws never retries by itself or loosens permissions.

**Forging.** Typed text counts as your words, so this button widens what a forger could do, and the agent wrote the command it approves. Only a tap in the apps triggers it, after showing you the whole command. A hostile agent could still imitate it (decision 3).

## Folder trust

Claude Code asks "Trust this folder?" before running in a new one. **ws will trust every workspace automatically** (decision 12): at creation and before every restart, on every machine, whether or not you trusted the workspaces folder. Today it does so only if you did. It also restores trust you removed from a workspace.

**A single repo moves into a subfolder** (decision 13). Today it sits at the top of the workspace, and Claude does not pass the parent's trust down to a git checkout. New workspaces will hold the repo in `<workspace>/<repo>` and start the session above it, so trusting your workspaces folder covers them. This partly reverses ADR 0091. The repo is a plain subfolder: ws passes no `--add-dir` and makes no symlink. The cost, accepted as a shortcoming ([issue 203](https://github.com/bobcob7/workspaces/issues/203)): the repo's settings (deny rules included), `env`, hooks, `.mcp.json`, slash commands and agents never load. Its `CLAUDE.md`, rules and `CLAUDE.local.md` load once the agent reads or writes a file in the repo, and its skills only after it reads or writes one with the Read or Write tool. Phase 1 shows no notice of what didn't load. Existing workspaces stay as they are.

If ws cannot write the trust setting, a **"Folder not trusted"** item with a push says why. Its **Open terminal** button shows Claude's own dialog where there is one.

**ws never types into a dialog.** Today it types once it sees `❯`, which dialogs also draw. In tests, typing into the trust dialog declined it and closed Claude (6 of 6). ws will first check that no dialog is open. Otherwise it holds the message, tries again once that clears, and shows "not delivered yet" with **Open session**.

## Decisions

1. **A tap on a notification is enough.**
2. **Reaching server agents from your Mac is deferred.**
3. **A hostile agent could forge your answers.** Accepted for now. ws stops passing the web password to agents.
4. **AskUserQuestion is removed** by Claude Code's own option.
5. **Permission prompts only alert.**
6. **Child agents ask their parent,** not you.
7. **Popup buttons on your Mac wait for phase 4.**
8. **Questions stay open** until answered, withdrawn, or the workspace is removed.
9. **ws may type into a session** whose waiting command was killed, after you answer.
10. **One question per item.**
11. **"Allow this action" types your approval.**
12. **All workspaces are trusted automatically.**
13. **A single repo goes in a plain subfolder,** with the session above it, so the workspaces folder's trust covers it. No `--add-dir` and no symlinks; what then doesn't load is a shortcoming ([issue 203](https://github.com/bobcob7/workspaces/issues/203)).

## Unverified

- Trials were few, with one model and one kind of action. The reviewer varies between runs.
- Waits of hours, real phones and Macs, and other machines are untested.
- That trusting a workspace is enough when the workspaces folder is untrusted (the first thing to test).
- A Claude Code update could change any of this, so ws needs tests for it.

## Implementation

1. **Claude's questions on web and phone.** Safe typing, automatic trust and the repo subfolder first; then the commands, inbox, banner, card, push, blocked and untrusted items, and password removal. AskUserQuestion goes last.
2. **Other agents on this machine.**
3. **Remote machines.**
4. **Shortcuts:** popup buttons.
