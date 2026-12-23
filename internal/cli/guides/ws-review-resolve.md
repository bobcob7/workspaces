# ws review resolve

```
ws review resolve [--json] <PR-URL>
```

Reads a pull request URL and prints its canonical form: the URL built from the
parts ws parsed, not the text you passed. It makes no request, so it works
offline: it doesn't reach the forge, git, the cache, or `gh`.

- **Forms.** GitHub and GitHub Enterprise: `https://HOST/OWNER/REPO/pull/N`.
  Forgejo and Gitea: `https://HOST/OWNER/REPO/pulls/N`. `github.com` is always
  GitHub; another host takes either, by its kind in `[[hosts]]`.
- **Hosts.** The host, with its port if it has one, must be one of the
  configured hosts (`ws config get hosts`). Any other host is refused, so no
  token is ever sent to a host you haven't configured. Add it in Settings ›
  Forges, or with `ws config set hosts`.
- **Accepted extras.** Outer whitespace, a `:443` port, a trailing `/`, a tail
  such as `/files` or `/commits/<sha>`, a query and a fragment. They are thrown
  away.
- **Refused.** `http://`; a user name or password; `%`; a backslash; a space or
  other control character; an IPv6 address; a trailing dot in the host; a number
  that isn't 1 to 2147483647 without a leading zero; a repo name ending in
  `.git`; issue and API URLs; more than 2048 bytes. The error says which rule
  failed and never repeats the URL you passed.

## Flags

| Flag     | Meaning                                  |
| -------- | ---------------------------------------- |
| `--json` | Print the result as JSON                 |

## JSON output

```json
{"url": "https://github.com/bobcob7/buff-bear/pull/42", "host": "github.com", "forge": "github", "repo": "github.com/bobcob7/buff-bear", "number": 42, "warnings": []}
```

`forge` is `github` or `forgejo`. `repo` is the repo id, `host/owner/name`.
`number` is the pull request's number. `warnings` is always an empty array.
Without `--json`, the output is the canonical URL and a newline.

## Exit codes

| Situation                                              | Error code          | Exit |
| ------------------------------------------------------ | ------------------- | ---- |
| Not exactly one argument                               | `usage`             | 2    |
| Not a pull request URL in an accepted form             | `pr_url_invalid`    | 2    |
| The URL's host isn't one of the configured hosts       | `host_not_configured` | 3  |

## Examples

```console
# The canonical URL, from a link with a tail
$ ws review resolve https://github.com/bobcob7/buff-bear/pull/42/files
https://github.com/bobcob7/buff-bear/pull/42

# The parts, for a Forgejo pull request
$ ws review resolve --json https://git.example.org/bobcob7/tools/pulls/7

# A host with a port, once it's configured
$ ws review resolve https://git.example.com:3000/team/svc/pull/9
```
