# ws message feed

```
ws message feed [--wait DUR] [--version V] [--json]
```

Lists what the person is told or asked: open questions and approval
requests, messages from agents, loop runs that are blocked, actions Claude
Code denied (`blocked_action`) and folders `ws` couldn't record trust for
(`untrusted`). A
denial is reported by a hook `ws` adds to its Claude sessions on this machine.
A `claude-headless` agent's `blocked_action` is listed when the auto mode
classifier denied it; a denial by another policy isn't, and a `ws` runner
agent has no such item. An
`untrusted` item appears when `ws` can't record trust for a session's folder,
and closes when it next can. It is made only when the daemon is running, and not for a
start made from an agent's session, so a feed without one doesn't mean that
every folder is trusted. The desktop app reads this same feed. With `--wait`
it blocks until the feed changes, so a live view can follow it without
polling. It marks nothing as read; `ws message read`
does that.

## Flags

| Flag | Meaning |
| --- | --- |
| `--wait DUR` | Block up to `DUR` for the feed to change; at most `30s`; default `0` |
| `--version V` | The `version` of the feed you already have. With `--wait`, the answer waits while the feed is still that version |
| `--json` | Print `{"version", "items", "warnings"}`; without it, one line of text per item |

## JSON output

```json
{"version":"5f2c…","items":[{"id":"m-01JFA3C7XK3M9V0T8R4Q6W2B1D","workspace":"fix-login-d8efb24f",
  "workspace_name":"Fix login","runner":"claude","agent_ended":false,"parent_name":"","loop":"","type":"question","via":"person","title":"Merge now?","body":"Merge now?",
  "truncated":false,"options":["Yes","Wait"],"quiet":false,"open":true,"closed":null,
  "created_at":"2026-12-08T10:05:00Z","closed_at":null,"answer":null,"blocked":null,"untrusted":null}],
 "warnings":[]}
```

`type` is `question`, `approval`, `message`, `loop_blocked`, `blocked_action`
or `untrusted`. `via` is `person`, or `child` for a child's question that
nobody answered for 10 minutes. `version` is the feed's version: pass it as
`--version` to wait for the next change. `parent_name` is the name of the
asking child's parent, for `via` `child`; `loop` is the loop's name, for
`loop_blocked`; both are empty otherwise. A held answer says why in
`answer.held_reason`.

`runner` says how the item's agent runs: `claude`, `claude-headless` or `ws`.
`agent_ended` is true when it has exited and can't be started again; it is never
true for `claude`, which `ws` can resume. An exit writes no mail, so it can show
up to 25 seconds late. An open question of an ended agent stays open until you
mark it read (`ws message read`), which closes it as `read`; an ended child's
open question isn't listed. `answer.delivery` `read` means the answer is in the
agent's input, for `claude-headless` and `ws`; for `claude`, `notified` means it
was told of it.

A `blocked_action` of an agent that isn't `claude` can't be allowed:
`blocked.allow` is false and `blocked.allow_refused` is `no_terminal`, as it has
no terminal to type into. Send the agent a message instead. One whose session
record `ws` can't read is `unreadable_record`: it shows as `claude`, but `ws`
can't tell how it runs, so it isn't typed into. Meanwhile one that may have been
typed is still `maybe_sent`, and one whose approval waits keeps its `delivery`
and `held_reason`, with `allow` false and an empty `allow_refused`.

The `body` of a `blocked_action` item is empty: the command is
`blocked.command`, which is never cut.

The body and an answer's text are cut at 4 KiB, with `truncated` set;
`ws message item <ID>` returns them whole. A feed past 8 MiB leaves closed
items out and cuts open ones to their titles; past 12 MiB it stops listing and
says how many are missing in `warnings`.

Text output is one line per item, tab-separated: the id, the type, `open` or
how it closed, the workspace, and the title. Escape sequences and control
characters are not printed.

## Exit codes

| Situation | Error code | Exit |
| --- | --- | --- |
| Inside an agent's workspace, or `WS_AGENT_WORKSPACE` set | `person_only` | 4 |
| `--wait` over `30s` | `usage` | 2 |
| The ws daemon is not running: nothing was read. Ask the person to start it (the desktop app does), then retry | `daemon_unavailable` | 1 |

## Examples

```console
$ ws message feed
$ ws message feed --json
$ ws message feed --version 5f2c… --wait 25s --json
```
