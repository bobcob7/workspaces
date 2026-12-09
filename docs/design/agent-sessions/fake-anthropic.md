# fake-anthropic

A deterministic, fault-injectable imitation of the Anthropic Messages API.
It lets the real `claude` binary run in tests without a login. It is a
test tool, built by `make fakes` into `bin/fake-anthropic` and never shipped.
Design: [design.md](design.md) section 4. Code: `internal/fakeanthropic`,
`internal/fakeanthropic/fakecmd`, `cmd/fake-anthropic`.

## Flags

```
fake-anthropic [--config <yaml>] [--addr 127.0.0.1:0] [--control 127.0.0.1:0] [--ready-file <path>]
```

- `--config` is a YAML file (see below). Empty serves the default models and
  rules from `internal/fakeanthropic/testdata/default.yaml`.
- `--addr` is the API address and `--control` the control API address. Port
  0 picks a free loopback port.
- `--ready-file` is written, atomically, once both listeners are up. It holds
  `{"api":"http://127.0.0.1:<port>","control":"http://127.0.0.1:<port>"}`.

`go run ./cmd/fake-anthropic --help` lists the flags.

## Endpoints (API)

- `POST /v1/messages`: stream (`"stream": true`, SSE) and non-stream.
- `POST /v1/messages/count_tokens`: `{"input_tokens": len(body)/4}`.
- `GET /v1/models`: the configured models.
- Anything else: `404` with `error.type` `not_found_error`.

Use it with `ANTHROPIC_BASE_URL=<api>`, `ANTHROPIC_API_KEY=fake` (or
`CLAUDE_CODE_OAUTH_TOKEN=fake`), `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1`
and a fresh `CLAUDE_CONFIG_DIR`.

## Reply rules

The rules are matched in order against the **last `role: "user"` message**,
skipping any later `role: "system"` message (Claude Code 2.1.337 sends one).
Its text blocks and `tool_result` contents count. The first matching rule
wins. If none matches, the reply is `ok`.

Each rule has a `match` regexp and either:

- `text`: a text/template for the reply. `{{ index .Match 1 }}` is the first
  submatch, `.Last` the last user text, `.ToolResult` the tool result text cut
  to 200 characters.
- `tool` and `input`: a `tool_use` with that name; each `input` value is a
  template.

`after_tool: true` applies the rule only when the last user message holds a
`tool_result`.

`testdata/default.yaml` holds the design's table:

| Last user text | Reply |
|---|---|
| after a tool result | text `done: <result, 200 chars>` |
| `TOOL:<cmd>` | `tool_use` Bash `{"command": <cmd>}` (one line; `e2e/claude/mailbox_daemon_test.go` puts it in a role body so a real child runs `ws machine send`, `inbox` and the like, and the daemon sees a real session) |
| `CHAIN:3` | a turn of three requests: two replies of a text block and a Bash `tool_use` in one message (`CHAIN:2`, then `CHAIN:1` as the command's output), then `done: CHAIN:1` |
| `WRITE:<path>` | `tool_use` Write `{"file_path": <path>, "content": "x\n"}` |
| `RESULT:<verdict>` | `tool_use` Bash `printf done \| ws machine result <verdict> --file -` |
| `ASK:<text>` | `tool_use` Bash `ws machine ask parent --wait 30s "<text>"` |
| `REPLY:<id> <text>` | `tool_use` Bash `ws machine reply <id> "<text>"` |
| anything else | text `ok` |

A rule may set `preface` (with `tool`): a text block sent before the
`tool_use` in the same message, so one message id spans two `assistant`
lines on the real claude.

Usage is billed like a cached prompt: each request reports `input_tokens: 3`,
`cache_creation_input_tokens` for the part of the prompt (`len(body)/4`) the
model's previous request did not have, and `cache_read_input_tokens` for the
part it did. `message_start` and `message_delta` carry the same input and
cache numbers; the delta adds the output tokens.

Not implemented: a script keyed by the number of assistant turns. The rule
schema in [tasks.md](tasks.md) (T3) has no field for it.

## Faults

A fault is a YAML mapping in `faults:` or a JSON object on `PUT /faults`:

| Field | Meaning |
|---|---|
| `effect` | `status`, `hang`, `slow_first_token` or `drop_after_events` |
| `model` | only requests for this model; empty means all |
| `count` | how many requests it affects; `0` until removed |
| `status`, `type`, `message`, `headers` | `status`: the HTTP status, error body, extra headers |
| `delay_ms` | `slow_first_token`: how long to wait before replying |
| `events` | `drop_after_events`: how many SSE events to send before the connection is dropped |

Effects:

- `status` answers with `status`. A missing `type` is the one Anthropic uses
  for the status: `401` `authentication_error`, `429` `rate_limit_error`,
  `529` `overloaded_error`, and so on. For a `429` with the rate-limit
  headers, put `retry-after`, `anthropic-ratelimit-unified-status: rejected`
  and `anthropic-ratelimit-unified-reset: <unix>` in `headers`.
- `hang` accepts the request and never answers, until the client goes away.
- `slow_first_token` waits `delay_ms` and then answers normally.
- `drop_after_events` answers a stream normally for `events` SSE events, then
  aborts the connection. It affects streamed requests only.

Only the first fault that affects a request applies to it. A request a fault
can't affect doesn't use up its count.

## Control API

A second port, so it still answers while the API is faulted.

| Call | Effect |
|---|---|
| `GET /faults` | the active faults, with the remaining `count` |
| `PUT /faults` | replace them with one fault object or an array; `400` on an invalid one |
| `DELETE /faults` | clear them (`204`) |
| `GET /requests` | the API requests received: `method`, `path`, `model`, `stream`, `messages`, `tools`, `system_length`, `x_api_key` and `authorization` (whether sent, never the value) |
| `POST /reset` | clear the faults and the recorded requests (`204`) |

## Tests

- `make fakes` builds `bin/fake-anthropic`.
- `make e2e-claude` runs `e2e/claude` (build tag `e2e`) against the real
  `claude` on `PATH`. It sets `WS_E2E_CLAUDE=1`, skips without it, and never
  reaches Anthropic.
