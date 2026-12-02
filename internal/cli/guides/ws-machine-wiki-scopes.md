# ws machine wiki scopes

```
ws machine wiki scopes
```

Lists the scopes you can read, in search order, with each one's status and
page count. `writable` says whether you may create and change pages there. A
repo scope's `dir` is its `docs/wiki` in your checkout, where you may edit the
files directly and commit them. `project` is your effective project, or `null`
when your workspace has none.

`status` is `ok`, or `offline` (with a `reason`) for a scope that can't be
reached; `cached_at` is set when the global wiki is served from the offline
cache.

## Options

None.

## JSON output

Output is always JSON; `--json` changes nothing.

```json
{"scopes": [
   {"scope": "repo:github.com/bobcob7/workspaces", "kind": "repo", "writable": true, "status": "ok",
    "pages": 12, "dir": "/data/ws/workspaces/orch-1a2b3c4d/workspaces/docs/wiki", "cached_at": null, "reason": null},
   {"scope": "project:infra", "kind": "project", "writable": true, "status": "ok", "pages": 40,
    "dir": null, "cached_at": null, "reason": null},
   {"scope": "local", "kind": "local", "writable": true, "status": "ok", "pages": 3,
    "dir": null, "cached_at": null, "reason": null},
   {"scope": "global", "kind": "global", "writable": false, "status": "offline", "pages": 0,
    "dir": null, "cached_at": null, "reason": "dial"}],
 "project": {"name": "infra", "source": "inherited", "from": "orch-1a2b3c4d"},
 "warnings": []}
```

## Exit codes

| Situation                                          | Error code          | Exit |
| -------------------------------------------------- | ------------------- | ---- |
| Run outside a workspace                            | `outside_workspace` | 2    |
| Bad flags or arguments                             | `usage`             | 2    |

## Examples

```
ws machine wiki scopes
```
