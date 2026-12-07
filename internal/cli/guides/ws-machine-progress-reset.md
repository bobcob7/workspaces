# ws machine progress reset

```
ws machine progress reset [--own] [--removed]
```

Forgets progress on purpose. With neither flag it does both: your own done
steps go back to 0 and your note is cleared, and the steps of removed
workspaces under you are forgotten, so your rollup drops by them.

- `--own`: set your `done` to 0 and clear your note. Your name and `total`
  stay. With no record of your own, it does nothing.
- `--removed`: forget every removed workspace below you, at any depth,
  including those under live descendants. A forgotten workspace contributes
  nothing to any rollup.

A live descendant's own record is never touched: it belongs to that agent.
Use `reset` when a finished child was removed and its steps should no longer
count, or when you start a new plan and want `done` back at 0.

A reset is all or nothing: if any step fails, the earlier ones are undone, so
a failed call changes nothing and you can run it again. If the undo fails
too, the error says the reset is partly applied; running it again finishes it.

`set --total` is independent of `reset`: retained steps never enter your own
`total` or `done`, so after `reset --own` any `--total` is accepted.

A forgotten workspace counts again only if it writes a newer record after the
reset. Output is always JSON; `--json` changes nothing.

## JSON output

The `id`, `progress`, `rollup` and `warnings` of `set` and `step`, plus `reset`:

```json
{"id": "orch-1a2b3c4d",
 "progress": {"name": "build auth", "total": 4, "done": 0, "note": null, "updated_at": "2026-11-22T20:00:00Z"},
 "rollup": {"total": 4, "done": 0, "fraction": 0, "retained": 0},
 "reset": {"own": true, "forgotten": 2},
 "warnings": []}
```

`reset.own` is true when your own record was reset; `reset.forgotten` is how
many removed workspaces this reset forgot.

## Exit codes

| Situation                                       | Error code          | Exit |
| ----------------------------------------------- | ------------------- | ---- |
| Run outside a workspace                         | `outside_workspace` | 2    |
| Any argument; only `--own` and `--removed` exist | `usage`            | 2    |

## Examples

Start a new plan, forgetting the steps of finished children that were removed:

```console
$ ws machine progress reset --removed
```

Clear only your own steps, keeping the finished children that were removed:

```console
$ ws machine progress reset --own
```
