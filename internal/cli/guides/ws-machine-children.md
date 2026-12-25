# ws machine children

```
ws machine children [--all]
```

Lists the workspaces your workspace started, its direct children, or with
`--all` every descendant, oldest first. Hidden ones are
included. Before listing, it removes every workspace whose session is
gone, as `ws list` does.

## When to use it

- To find your helpers and reviews, and check each one's session state,
  role, and result.
- Before you finish, to see what's left to remove with `ws machine rm`.
- To wait for a child to finish, use `ws machine wait`, not a loop over
  `children`.

## Flags

| Flag    | Meaning                                    |
| ------- | ------------------------------------------ |
| `--all` | Every descendant, not only direct children |

Output is always JSON; `--json` changes nothing.

## JSON output

```json
{
  "workspaces": [
    {
      "id": "fix-login-d8efb24f",
      "name": "fix-login",
      "path": "/…/workspaces/fix-login-d8efb24f",
      "created_at": "2026-10-28T08:12:00Z",
      "session": {"kind": "agent", "id": "e8cdf5d8", "state": "working", "pid": 4242, "stale": false},
      "hidden": false,
      "parent": "plan-auth-1a2b3c4d",
      "repos": [{"id": "github.com/bobcob7/buff-bear", "path": "buff-bear", "ref": "main", "ref_kind": "branch"}],
      "review": null,
      "role": "implementer",
      "result": {"verdict": "PASS", "outcome": "pass",
                 "report": "/…/state/plan-auth-1a2b3c4d/machine/fix-login-d8efb24f/report.md",
                 "recorded_at": "2026-10-28T08:40:00Z"}
    }
  ],
  "hidden_count": 0,
  "warnings": []
}
```

`ws list --json -a`'s object, with only your descendants; see
`ws llm list` for each field (`repos[].ref_kind` is `branch`, `tag`,
`commit` or `cache-branch`). `hidden_count` is always 0. `role` is the
role the workspace was spawned with, or `null`. `result` is its verdict
from `ws machine result`, or `null` until it records one: `outcome` is
`pass` or `fail`, and `report` the kept report's path, or `null`.
A `claude-headless` child's `session.id` is its own `rn-…` id: the `session`
spawn printed, the same in `wait` and after a daemon restart. Its
`session.claude_headless` has `conversation_id` (Claude's uuid) and
`config_dir_mode` (`shared`, or `workspace` with `config_dir` set); see
`ws llm list`.
`session.blocked` (not a top-level field) is `{"reason", "detail"}` when the
child can't go on by itself (a permission prompt, input it waits for, not
signed in, or a headless turn a daemon restart cut off: `interrupted`), else
`null`. `reason` is `approval`, `input`, `signed_out`, `limited`, `failed` or
`interrupted`; `wait` turns it into the item's `outcome` only while the child
has recorded no verdict (see `ws llm machine wait`).

`progress` is the child's own `ws machine progress` record, or `null` if it
never reported, and `rollup` sums its steps and its descendants':
`{"total", "done", "fraction"}`. A finished child with no record counts as one
step, done if it passed. `rollup` is `null` until a step is planned. See
`ws llm machine progress`.

## Children on other environments

Children you started with `ws machine spawn --env` are listed after the local
ones, each with `"environment"`, the environment's name. Its entry is the
`ws list` object from that environment's snapshot. If the environment can't be
asked, the listing has a warning, and `result` is the copy kept by an earlier
`ws machine wait` or `children`, or `null`. A local child has no `environment` key.

Remote entries have no `stale` field: the controller's snapshot entry doesn't
say how old it is. A warning for an offline environment is the only hint.

A remote child's `rollup` counts its steps and its descendants', merged by the
controller from each environment's last snapshot, each workspace counted once.
An offline environment counts that last snapshot; a removed child keeps the done steps its last snapshot showed, as `retained` (its undone steps leave the total).

## Exit codes

| Situation                 | Error code          | Exit |
| ------------------------- | ------------------- | ---- |
| Run outside a workspace   | `outside_workspace` | 2    |
| An argument               | `usage`             | 2    |

## Examples

```console
$ ws machine children
$ ws machine children --all
```
