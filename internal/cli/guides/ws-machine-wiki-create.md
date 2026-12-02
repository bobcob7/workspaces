# ws machine wiki create

```
ws machine wiki create <PATH> <FILE|-> [--scope <s>] [--title <t>] [--tag <t>]...
```

Creates a page at `PATH` from a Markdown file, or from stdin with `-`. The page goes
to your project's scope, or to `local` when you have no project, unless `--scope`
names another scope you may write to. On an enrolled environment project and
`local` pages are offline: with no `--scope`, `create` uses your only writable
scope (see `ws machine wiki scopes`), such as your workspace's repo. When several
scopes are writable it fails with `wiki_unreachable`, naming them in the message
and in `details.writable_scopes`; pass `--scope` with one. The file may have front matter; its `id`
must be absent, because the wiki draws the id. `--title` and `--tag` override the
file's title and tags. The file is at most 1 MiB.

`create` fails with `wiki_exists` when the path, or an alias of it, is taken.
`links.broken` and `links.unresolved` list the links in the new page that don't
resolve, with their line numbers.

## Options

| Option            | Description |
| ----------------- | ----------- |
| `--scope <s>`     | the scope to create the page in; default your project, else `local` |
| `--title <t>`     | the page's title, overriding the one in the file |
| `--tag <t>`       | a tag for the page; repeat for several |

## JSON output

Output is always JSON; `--json` changes nothing.

```json
{"page": {"id": "wp-3f9a0c1d2e4b", "id_provisional": false, "scope": "project:infra", "path": "runbooks/deploy",
  "ref": "@wiki:project:infra/runbooks/deploy", "title": "Deploy runbook", "tags": ["ops"],
  "aliases": [], "frontmatter": {"owner": "ops"}, "created_at": "2026-12-01T09:00:00Z",
  "updated_at": "2026-12-01T09:00:00Z", "etag": "sha256:4c1d…", "size": 1834, "stale": false, "body": null},
 "created": true,
 "links": {"outgoing": 5,
  "broken": [{"text": "[[runbooks/rolback]]", "line": 12, "reason": "not_found"}],
  "unresolved": [{"text": "[[wiki:global/go/testing]]", "line": 14, "reason": "scope_unavailable"}]},
 "warnings": []}
```

## Exit codes

| Situation                                                    | Error code          | Exit |
| ------------------------------------------------------------ | ------------------- | ---- |
| Run outside a workspace                                      | `outside_workspace` | 2    |
| Bad flags or arguments                                       | `usage`             | 2    |
| A bad path, scope, tag, or file: not UTF-8, over 1 MiB, or with an `id` in its front matter | `wiki_invalid` | 2 |
| The path or an alias is taken                                | `wiki_exists`       | 4    |
| The scope holds 10 000 pages                                 | `wiki_full`         | 4    |
| Another project, or a repo outside your workspace            | `wiki_forbidden`    | 4    |
| Global wiki unreachable, or project and local pages on an enrolled environment (`details.writable_scopes` lists where you can write) | `wiki_unreachable` | 1 |

## Examples

```
ws machine wiki create runbooks/rollback notes/rollback.md
ws machine wiki create runbooks/rollback - --scope local --tag ops < notes/rollback.md
```
