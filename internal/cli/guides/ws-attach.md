# ws attach

```
ws attach [--env <name>] <workspace>
```

Attaches this terminal to the Claude Code agent of a workspace. Locally it
runs `claude attach` on the workspace's session, replacing `ws`. With `--env`
it attaches through the daemon to the agent on that environment (`ws env
list`): `ws` puts the terminal in raw mode, sends keystrokes and size
changes to the remote agent, and shows its output, until the terminal closes.

`ws attach` is for people and the desktop app. Agents don't run it: it needs
an interactive terminal.

## When to use it

- To talk to a running agent, here or on another machine.
- Not to start an agent: `ws claude` does that.

A workspace is named by its id or path. Without `--env`, a workspace on
exactly one environment is `workspace_not_found`, and the error says which
environment to pass. A workspace whose agent is a shell can't be attached
(`usage`).

A headless agent (`claude-headless`) or a `ws` runner agent has no terminal to
attach to, and `ws attach` doesn't start one: it prints to stderr where the
live view is and exits 2 (`usage`). With `--env` the same text is printed only
when the last cached snapshot of that environment lists the agent with its
runner; with no snapshot, an unreadable one, or one without a runner, the
refusal can't be made and the remote terminal opens:

```
ws attach: <id> is a headless agent (claude-headless); there is no terminal to attach to.
  Watch it live:     the desktop's Conversation tab, or  ws machine logs <id> --follow --format text
  Talk to it:        the desktop's message box, or  ws message send <id> "..."   (an agent uses ws machine send)
```

Use the desktop's Conversation tab or `ws machine logs <id> --follow` to watch
it, and `ws message send <id>` to talk to it. A `--bg` agent is attached as
before.

Detaching with Claude Code's own key leaves the agent running and `ws attach`
exits 0. If the environment goes offline, `ws attach` says so and exits 1;
the agent keeps running, and attaching again picks it up. The local terminal
is restored on every exit, including a signal. A terminal that sends input
faster than 128 KiB/s, or that isn't heard from for 60 s, is closed by the
agent.

## Flags

| Flag           | Meaning                                                       |
| -------------- | ------------------------------------------------------------- |
| `--env <name>` | Attach to the agent on that environment; default: here        |

`--json` is refused (`usage`): there is no result to print.

## Exit codes

| Situation                                     | Error code            | Exit |
| --------------------------------------------- | --------------------- | ---- |
| stdin isn't a terminal; a shell; a headless or `ws` runner agent (the live view is printed) | `usage` | 2 |
| Locally, listing the agents to find the agent's runner failed (checked before every attach, a Claude agent too) | the listing's own error | 1 |
| Workspace not found                           | `workspace_not_found` | 3    |
| Environment not enrolled                      | `environment_unknown` | 3    |
| Environment offline, or it went offline       | `environment_offline` | 1    |
| The agent doesn't speak terminals yet         | `environment_outdated` | 1   |
| The agent already has 8 terminals open        | `terminal_limit`      | 4    |
| The environment's OS has no pseudo-terminals (not Linux, macOS, or Windows 10 1809+) | `platform_unsupported` | 1 |
| `claude attach` failed                        | `claude_failed`       | 1    |

When the terminal closes normally, `ws attach` exits 0.

## Examples

```console
$ ws attach fix-login-d8efb24f
$ ws attach --env linux-server api-bump-5c01e7a2
```
