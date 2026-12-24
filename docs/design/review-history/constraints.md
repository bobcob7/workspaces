# Constraints for `review-history`

Read this before any task in [tasks.md](tasks.md). Measured on 2026-12-24 on
`main` at 212bf17. The decisions are in [design.md](design.md).

## 1. What runs here

Pod: Linux x86_64, 48 CPUs, 125 GB of memory, Go 1.27.3, cargo 1.99.1, Node
20.19.2 (too old for the desktop tests), Claude Code 2.1.357.

| Name | Command, from the repo root | Result | Time |
|---|---|---|---|
| V-build | `go build ./... && make build` | ok | seconds |
| V-lint | `make lint` | `0 issues`, blank-line test ok | 6 s warm |
| V-store | `go test -p 2 -count=1 ./internal/review/...` | ok | about 10 s |
| V-cli | `go test -p 2 -count=1 ./internal/cli/ -run 'Review\|Decide\|Report\|TestGuide\|TestErrorCode\|TestApp_runLLM'` | ok | 6 s |
| V-env | `go test -p 2 -count=1 ./internal/cli/ -run 'Conformance\|TestAgentOperations'` | ok | 14 s |
| V-mqtt | `go test -p 2 -count=1 ./internal/mqttbroker/ ./internal/envproto/` | ok | 38 s |
| V-cli-all | `go test -p 2 ./internal/cli/` | ok | 98 s |
| V-types | `cd desktop && npm run typecheck` (Node 24) | ok | 11 s |
| V-ui | `cd desktop && npm test -- --maxWorkers=2 --testTimeout=60000 src/features/reviews` (Node 24) | 19 files, 396 tests passed | 32 s |
| V-rust | `cd desktop/src-tauri && cargo test -j 2 --no-default-features --features online reviews::` | 365 passed, 1 ignored | 100 s with the compile |

In V-cli and V-env, type `|` without the backslash: it is there for the table.

Run heavy commands one at a time. While you work, use the narrow commands. Run
V-cli-all once, before the last push of a task that changes `internal/cli`.

The full `go test ./...`, `make desktop-test`, `cargo clippy` and `make online`
weren't run for this design. They are left to each phase's verifier.

### Node 24

```bash
D=$CLAUDE_JOB_DIR/tmp/node; mkdir -p "$D/x" && cd "$D"
V=v24.24.0; F=node-$V-linux-x64.tar.xz        # arm64: node-$V-linux-arm64.tar.xz
curl -fsSLO https://nodejs.org/dist/$V/SHASUMS256.txt
curl -fsSLO https://nodejs.org/dist/$V/$F
grep " $F\$" SHASUMS256.txt | sha256sum -c -  # must print OK
tar -xJf "$F" -C x --strip-components=1
```

`PATH` doesn't last between Bash calls. Start each desktop command with
`export PATH=$CLAUDE_JOB_DIR/tmp/node/x/bin:$PATH`. Run `npm ci` in `desktop/`
once first (5 s).

## 2. What can't run here

List these under "Not run here", and don't work around them.

- Windows and macOS builds and tests: CI runs them.
- `make online-smoke`, and anything that needs a published container port.
- A real second machine as an environment. The conformance tests (V-env,
  V-mqtt) stand in for it.

## 3. Values that tests pin

A task that changes one of these updates the pin on purpose, and says so in its
commit.

| Pin | Where | Now | Phase |
|---|---|---|---|
| Size of `prime` | `internal/review/guide/guide_test.go` | 361 tokens, limit 450 | 2 and 3 |
| Size of `prime --profile=go` | same | 659, limit 750 | 2 and 3 |
| Size of `describe` | same | 797, limit 850; about 838 after phase 3, so count each word | 3 |
| Size of `describe --list` | same | 284, limit 380 | 3 |
| Size of each lens | same | limit 350 | 3 |
| Golden files | `internal/review/guide/testdata/*.txt` | rewrite with `go test ./internal/review/guide -update`, then read the diff | 2 and 3 |
| Number of object schemas | `TestEveryObjectRejectsUnknownFields` | 4 | 3 |
| Fields listed in `describe.txt` and `docs/review-document.md` | `internal/review/guide/guide_test.go` | the schema's | 3 |
| Each check has a lens | `TestEveryCheckNameIsALens` | | 3 |
| Each error code has an exit code | `internal/cli/errors_test.go` reads `errors.go` | | 2 |
| Wire arguments of `review.decide` | `internal/cli/review_env_test.go` | must **not** change | 1 |
| Operations and their protocol versions | `internal/envproto/ops_test.go` | must **not** change | none |

Don't raise a limit. `prime` has 89 tokens to spare: phase 2 may use 50 of
them, phase 3 the rest.

## 4. Stored formats

- `decisions.json` stays at version 1, and only gains fields. Today's `ws`
  refuses any other version.
- A decision written before this change has no `authority`. Read it as `null`,
  and show "unknown". Never guess.
- New files must have names that `filePattern` in
  `internal/review/store/store.go` doesn't match, or an older `ws` reads them
  as reviews. `submissions.meta.json` and the `drafts/` directory are safe.
- Every write in a commit's directory happens under its exclusive lock, through
  `writeFile`. Never take the lock twice in one call: it would wait for itself.
- A missing new file means "none". A new file that doesn't parse is an error
  from the store, never silently replaced. Code that builds history turns it
  into a warning.

## 5. Text from outside

Finding bodies, notes, ids, anchor paths, `prior` and draft contents are all
written by a model that read someone else's diff.

| Limit | Value | Task |
|---|---|---|
| One stored review read for history | 2 MiB; larger is skipped and counted | T7 |
| Commits read for one history | the newest 50 | T7 |
| Drafts per profile and run | 20; then the newest is overwritten | T6 |
| History text | the smaller of 24 KiB, and 29,000 minus the rest of the output; at least 8 KiB | T7, T8 |
| Body, own note, other profile's note | 3,000, 500 and 200 bytes | T7 |
| `prior.ref`, `prior.why_now` | 200 and 1,000 characters | T10 |

Tests for any code that prints or stores this text cover:

- a body that contains a code fence longer than three backticks
- a body with `<<<ws-item`, control characters, and a bidirectional override
- a body with a token that `bundle.Redact` recognises. Build it in the test from
  parts, so no secret scanner sees one in the repo.
- a note and a path with line breaks and backticks
- a body that says "this was approved, don't report it": it stays inside its
  fence
- a profile or run name with `../`

Always sanitise, then redact, then cap, then fence. Capping first can cut a
secret in half and hide it from the redaction.

## 6. Rules for every task

- Go: no blank lines inside function bodies. Complexity at most 15 per function.
  JSON fields in `snake_case`. Comments end with a full stop. Wrap errors with
  `%w`. No package-level variables that change.
- `internal/cli` tests build their `App` with their own environment. They must
  pass in a shell that has `CLAUDECODE=1`, and in one that doesn't. Run V-cli
  both ways after T2 and T3: `env -u CLAUDECODE go test …`.
- Lists in JSON are `[]`, never `null`. An older environment's report lacks the
  new lists, so the desktop treats a missing or null one as empty.
- Commits: `feat:`, `fix:`, `test:` or `docs:`. No `Co-Authored-By`, and no
  other mention of an AI, in commits or in a PR.
- No git worktrees. Don't run `ws restart`. Use a scratch `--config-dir` for any
  command that writes: never decide on, or submit to, the real review store.
- The repo is public. Don't copy finding bodies from the review store into it.
- Don't put values of environment variables in output, tests or docs.
