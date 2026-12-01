# ws machine wiki project

```
ws machine wiki project
```

Prints the project your workspace's wiki pages belong to, and where the tag
came from: `set` on this workspace, `inherited` or `ancestor` from a parent
workspace, or `cleared`, which means a parent's project does not apply here.
`project` is `null` when there is none. A person sets projects; this command
only shows them.

## Options

None.

## JSON output

Output is always JSON; `--json` changes nothing.

```json
{"project": {"name": "infra", "source": "inherited", "from": "orch-1a2b3c4d"}, "warnings": []}
```

With no project: `{"project": null, "warnings": []}`.

## Exit codes

| Situation                                          | Error code          | Exit |
| -------------------------------------------------- | ------------------- | ---- |
| Run outside a workspace                            | `outside_workspace` | 2    |
| Bad flags or arguments                             | `usage`             | 2    |

## Examples

```
ws machine wiki project
```
