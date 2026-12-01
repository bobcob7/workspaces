# ws machine wiki

```
ws machine wiki [get | search | list | scopes | project] …
```

Reads the wiki: durable documentation that outlives a workspace. Pages live
in the repos you check out (`docs/wiki`), in the project your workspace tree
belongs to, on this machine (`local`), and in the global wiki. You read them
with these commands; a person writes them in the desktop app.

Your reads see your workspace's repos, your effective project, and `local` and
`global` scopes. Another project is `wiki_forbidden`. `get` copies a page into
your workspace so you can read it with your file tools. Reads are not recorded
yet.

Output is always JSON; `--json` changes nothing. Errors are one JSON line on
stderr. Run inside your workspace: outside one, every command fails with
`outside_workspace`.

Refs are `@wiki:<scope>/<path>` or `@wiki:<id>`, where the scope is `repo:<id>`,
`project:<name>`, `local` or `global`. A bare path is looked up in the scopes
you can read, in that order; the first match wins and the others are named in
`warnings`.

## Exit codes

| Situation                                          | Error code          | Exit |
| -------------------------------------------------- | ------------------- | ---- |
| Run outside a workspace                            | `outside_workspace` | 2    |
| Bad flags or arguments, or a `--limit` or `--sort` out of range | `usage` | 2 |
| A bad ref, scope, path, tag or query               | `wiki_invalid`      | 2    |
| No such page or scope                              | `wiki_unknown`      | 3    |
| Another project, or a repo outside your workspace  | `wiki_forbidden`    | 4    |
| Global wiki unreachable, or project and local pages on an enrolled environment | `wiki_unreachable` | 1 |

## Examples

```
ws machine wiki search "deploy rollback" --limit 5
ws machine wiki get @wiki:project:infra/runbooks/deploy --body
ws machine wiki list --scope repo:github.com/bobcob7/workspaces --prefix architecture
ws machine wiki scopes
```
