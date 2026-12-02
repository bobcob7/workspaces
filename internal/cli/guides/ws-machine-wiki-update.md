# ws machine wiki update

```
ws machine wiki update <REF> <FILE|-> [--base-etag <e>] [--title <t>] [--tag <t>]... [--keep-tags]
```

Replaces a page's content with a Markdown file, or with stdin for `-`. The page keeps
its id, path and aliases. The file may have front matter. If its `id` is present it
must be the page's id. Its title is the one in the file unless `--title` is given.
Tags: `--tag` replaces them; `--keep-tags` keeps the page's own even when the file
has tags; otherwise a file with tags replaces them, and a file without keeps them.
Pass `--base-etag` with the etag you read: when the page changed since, the write
fails with `wiki_conflict` and the current etag in `details.etag`. Without it the
write goes ahead with a warning.

To rename a page, use `mv`.

## Options

| Option            | Description |
| ----------------- | ----------- |
| `--base-etag <e>` | the etag the page had when you read it; a change since is `wiki_conflict` |
| `--title <t>`     | the page's title, overriding the one in the file |
| `--tag <t>`       | a tag for the page; repeat for several; replaces the page's tags |
| `--keep-tags`     | keep the page's tags even when the file has tags |

## JSON output

Output is always JSON; `--json` changes nothing.

```json
{"page": {"id": "wp-3f9a0c1d2e4b", "id_provisional": false, "scope": "project:infra", "path": "runbooks/deploy",
  "ref": "@wiki:project:infra/runbooks/deploy", "title": "Deploy runbook", "tags": ["ops"],
  "aliases": ["runbooks/old-deploy"], "frontmatter": {"owner": "ops"}, "created_at": "2026-11-01T09:00:00Z",
  "updated_at": "2026-12-01T10:00:00Z", "etag": "sha256:9e2a…", "size": 1902, "stale": false, "body": null},
 "created": false,
 "links": {"outgoing": 5, "broken": [], "unresolved": []},
 "warnings": []}
```

## Exit codes

| Situation                                                    | Error code          | Exit |
| ------------------------------------------------------------ | ------------------- | ---- |
| Run outside a workspace                                      | `outside_workspace` | 2    |
| Bad flags or arguments                                       | `usage`             | 2    |
| A bad ref, or a file: not UTF-8, over 1 MiB, or with another page's id | `wiki_invalid` | 2 |
| No such page                                                 | `wiki_unknown`      | 3    |
| `--base-etag` doesn't match, or the scope is locked for over 5 s | `wiki_conflict` | 4  |
| Another project, or a repo outside your workspace            | `wiki_forbidden`    | 4    |
| Global wiki unreachable, or project and local pages on an enrolled environment | `wiki_unreachable` | 1 |

## Examples

```
ws machine wiki update runbooks/deploy notes/deploy.md --base-etag sha256:9e2a
ws machine wiki update deploy - --keep-tags < notes/deploy.md
```
