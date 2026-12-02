# ws machine wiki rm

```
ws machine wiki rm <REF> [--base-etag <e>]
```

Removes a page. A local, project or reference page's file goes to a 30-day trash,
and `trash` names it; a repo page is deleted from its checkout (git keeps it), and
`trash` is `null`. Links to the removed page become broken.

## Options

| Option            | Description |
| ----------------- | ----------- |
| `--base-etag <e>` | the etag the page had when you read it; a change since is `wiki_conflict` |

## JSON output

Output is always JSON; `--json` changes nothing.

```json
{"removed": {"id": "wp-3f9a0c1d2e4b", "id_provisional": false, "scope": "local", "path": "runbooks/deploy",
  "ref": "@wiki:local/runbooks/deploy", "title": "Deploy runbook", "tags": ["ops"],
  "updated_at": "2026-12-01T10:05:00Z", "etag": "sha256:9e2a…", "size": 1902, "stale": false},
 "trash": "wp-3f9a0c1d2e4b-20261201T100500Z.md",
 "warnings": []}
```

## Exit codes

| Situation                                                    | Error code          | Exit |
| ------------------------------------------------------------ | ------------------- | ---- |
| Run outside a workspace                                      | `outside_workspace` | 2    |
| Bad flags or arguments                                       | `usage`             | 2    |
| A bad ref                                                    | `wiki_invalid`      | 2    |
| No such page                                                 | `wiki_unknown`      | 3    |
| `--base-etag` doesn't match, or the scope is locked for over 5 s | `wiki_conflict` | 4  |
| Another project, or a repo outside your workspace            | `wiki_forbidden`    | 4    |
| Global wiki unreachable, or project and local pages on an enrolled environment | `wiki_unreachable` | 1 |

## Examples

```
ws machine wiki rm runbooks/old-deploy
ws machine wiki rm @wiki:local/runbooks/old-deploy --base-etag sha256:9e2a
```
