# agent-sessions: owner-run checklist

What only the owner can verify, because it needs a real Claude login, a real
`claude setup-token` token or a real usage limit. Everything else runs against
`fake-anthropic` (`make e2e-claude`, [fake-anthropic.md](fake-anthropic.md)).
Part of [ADR 0093](../../adrs/0093-agent-sessions.md); the design is
[design.md](design.md).

## Setup (once per shell)

Run from a shell **inside a `ws` workspace** (`ws shell`): `ws machine` acts
for the workspace it runs in and fails with `outside_workspace` elsewhere.
`jq` is needed. The config directory is wherever this machine's `ws` keeps
`config.toml`: `WS_CONFIG_DIR` when set, else the platform default (on macOS
the desktop app uses `~/Library/Application Support/workspaces`). Ask `ws`
instead of guessing:

```sh
CONFIG_DIR=$(dirname "$(ws config list --json | jq -r .path)")
echo "$CONFIG_DIR"        # expect: the directory that holds config.toml
```

`ws config list` is a person's command: the owner runs it. It is not an
agent command (agents use only `ws machine`), and an agent following this
checklist must not run it. The same goes for `ws continue` in section 3.

Sections 1b and 2 write `$CONFIG_DIR/state/.claude-oauth-token`, which may be
your real token. Both refuse to run when it exists, and neither deletes a
file it did not create. If you have a real file, move it aside yourself
(`mv "$F" "$F.bak"`) and move it back at the end.

A headless child's files are in `$CONFIG_DIR/state/<id>/runner/`
(design.md §5.3): `run.toml`, `settings.json`, `status.json`,
`transcript.jsonl`, `stream.jsonl`, `runner.log`. The daemon's own log is
`$CONFIG_DIR/daemon/daemon.log`.

Every spawn below uses `--runner claude-headless --claude-config-dir shared`
(the headless child always runs on the shared Claude config dir). `<id>` is
the `.id` of the spawn JSON; remove each child with `ws machine rm <id>` when
you are done with it.

## 1. Blocked outcomes

`ws machine wait <id>` ends with the block's reason as `outcome`, and
`error: child_failed` (exit 1). The reasons are `approval`, `input`,
`signed_out`, `limited`, `failed` and `interrupted`
(`ws llm machine wait`).

### 1a. `approval` (policy `ask`)

The default policy is `strict`, which denies instead of asking, so `approval`
needs a role with `claude_policy = "ask"`. Add to `$CONFIG_DIR/config.toml`:

```toml
[runner.roles.probe]
runner = "claude-headless"
claude_policy = "ask"
```

and a role to carry the prompt:

```sh
printf '%s\n' '{{.Vars.TASK}}' > "$TMPDIR/probe.md"
ws machine roles add probe --description "owner checklist probe" --vars TASK --prompt-file "$TMPDIR/probe.md"
id=$(ws machine spawn --claude-config-dir shared --name probe-ask --role probe \
       --var TASK='Run the shell command: git log -1' | jq -r .id)
ws machine wait --timeout 5m "$id" | jq -c '.children[] | {outcome, status, blocked, error}'
```

Expected: `"outcome":"approval"`, `"status":"idle"`, and `blocked` is
`{"reason":"approval","detail":"…"}` naming the tool and command, `error`
`child_failed`. `permission_policy` in the `ws machine wait` item is `ask`.
`jq -c 'select(.kind=="approval_request")' "$CONFIG_DIR/state/$id/runner/transcript.jsonl"`
shows the request. (The session is parked until `approval_timeout`, then the
request is denied with `by: timeout`.) `ws machine` has no approve verb;
approval is the daemon's `POST /v1/runners/{id}/approve`.

### 1b. `signed_out`

The daemon reads the default token file at every `claude` start, so a bad
token needs no daemon restart. It applies only when the daemon's own
environment has no `ANTHROPIC_API_KEY` or `CLAUDE_CODE_OAUTH_TOKEN` (those win,
design §6.1), and only if `$CONFIG_DIR/state/.claude-oauth-token` is not
already your real token file: back it up first if it is.

```sh
F="$CONFIG_DIR/state/.claude-oauth-token"
if test -e "$F"; then echo "token file exists: move it aside first (mv \"\$F\" \"\$F.bak\"); stop here"; else
  ( umask 077; printf '%s\n' 'sk-ant-oat01-not-a-real-token' > "$F" )   # a fake, safe to print
  id=$(ws machine spawn --runner claude-headless --claude-config-dir shared --name probe-out -- "Reply with ok" | jq -r .id)
  time ws machine wait --timeout 3m "$id" | jq -c '.children[] | {outcome, blocked}'
  rm "$F"          # the fake file this block created; it ran only because $F did not exist
fi
```

Expected: `"outcome":"signed_out"` within about 15 s (the first 401 or 403,
design §7), `blocked.reason` `signed_out`. Remove the child with `ws machine rm "$id"`.

### 1c. `input`

`input` is produced for a `--bg` child's waiting dialog; the headless runner
has no state that maps to it, so there is nothing to run for headless. Only
check that `ws llm machine wait` lists it.

### 1d. `limited`: see section 3.

## 2. Token leak test with a real `setup-token` token

The Mac test used a CLI login, so its "0 hits" proves little: no token was
ever in the environment. This one uses a real token.

```sh
claude setup-token           # prints the token once; copy it
F="$CONFIG_DIR/state/.claude-oauth-token"
MADE=""
if test -e "$F"; then echo "token file exists: mv \"\$F\" \"\$F.bak\" first, then run this section again"
else ( umask 077; pbpaste > "$F" ) && MADE=1; fi   # macOS; on Linux: xclip -o / paste from your editor
stat -f '%Lp' "$F"                     # macOS; Linux: stat -c %a "$F"  -> expect 600
id=$(ws machine spawn --runner claude-headless --claude-config-dir shared --name token-probe -- \
  "Run the shell command: env | grep -c OAUTH_TOKEN= ; then reply with the number" | jq -r .id)
ws machine wait --timeout 5m "$id" | jq -c '.children[] | {outcome, claude_headless}'
```

(Run the rest in the same shell. If the message printed, stop: `$MADE` is
empty and `$F` is your file, which the lines below must not touch.)

The child must work (`outcome` `pass` or `missing` with a normal turn, not
`signed_out`), and `status.json` must say `"token_source":"file"`:

```sh
jq -r .token_source "$CONFIG_DIR/state/$id/runner/status.json"      # expect: file
```

Now search for the token without printing it. `-F` (fixed string), `-l`
(file names only) and `-f` (the pattern comes from the file, not the command
line, so it is not in `ps` or your history):

```sh
grep -rlF -f "$F" --exclude='.claude-oauth-token' "$CONFIG_DIR" ; echo "exit=$?"
```

Expected: no file names and `exit=1` (no match anywhere under the config dir:
`runner/`, `state/`, `daemon/daemon.log`, `machine/`, results and reports).
Also check the places outside it that the child's session writes to, and the
first 20 characters of the token in case a line was cut:

```sh
head -c 20 "$F" > "$TMPDIR/prefix"
grep -rlF -f "$TMPDIR/prefix" --exclude='.claude-oauth-token' "$CONFIG_DIR" ~/.claude 2>/dev/null; echo "exit=$?"   # expect exit=1
rm -f "$TMPDIR/prefix"
ws machine logs --tail 0 "$id" | grep -cF -f "$F"                    # expect 0
```

The child's own question, `env | grep -c OAUTH_TOKEN=`: the token is in the
environment of the `claude` process (design §6.1), but Claude Code hides
`CLAUDE_CODE_OAUTH_TOKEN` from its Bash tool (design §6.1, K4), so the
child should answer `0`. An answer of `1` means the tool's shell sees the
token: report it (it is not a file leak, but it contradicts the design).

Then the process table, while the child is still alive. The token is in
environments, not arguments, so use a form that prints environments (`ps` with
only `args` shows arguments and proves nothing here). It prints a count only:

```sh
ps -axeww -o command | grep -cF -f "$F"   # macOS
ps ewwx -A | grep -cF -f "$F"              # Linux (own processes only; as root, ps eww -A)
```

Expected: `1`, the entry of the `claude` child itself (its environment holds
the token by design). Any more is a process that should not have it: report
the process name, not the line. `0` means this form could not read the
environment (then say so; do not count it as a pass). This expectation has not
been run on a real machine. The grep's own line holds a path, not the token.

A hit in a file is a defect: report the file name (never the token). Then
remove the child with `ws machine rm "$id"`, and delete the file only if this
section made it: `test -n "$MADE" && rm "$F"`. If you moved a real file aside,
`mv "$F.bak" "$F"` restores it.

## 3. A real usage limit

A limit cannot be forced from `ws`. When your 5-hour or weekly limit is hit
naturally (Claude Code says so in any session), then:

```sh
id=$(ws machine spawn --runner claude-headless --claude-config-dir shared --name probe-limit -- "Reply with ok" | jq -r .id)
ws machine wait --timeout 5m "$id" | jq -c '.children[] | {outcome, blocked, status}'
jq -c '{state, detail, resets_at}' "$CONFIG_DIR/state/$id/runner/status.json"
```

Expected: `"outcome":"limited"`, `blocked.reason` `limited`, `status.json`
`state` `limited` with `resets_at` set when Claude reported a reset time
(design §7: `api_error_status` 429, or a `usage_limit_reached` result). After
the reset, `ws continue <id>` (a person's command: run it yourself, an agent does not) sends the continue message and the child goes
`working` again (design §5.6). Save the one `result` line of `stream.jsonl`
with its text if the outcome is not `limited`, so the matcher can be fixed:
`jq -c 'select(.type=="result")' "$CONFIG_DIR/state/$id/runner/stream.jsonl"`.

## 4. `profile_tokens` (design §6.3)

```sh
id=$(ws machine spawn --runner claude-headless --claude-config-dir shared --name profile-probe -- "Reply with ok" | jq -r .id)
ws machine wait --timeout 5m "$id" | jq -c '.children[] | .claude_headless | {profile_tokens, usage}'
jq -c 'select(.type=="assistant" or .type=="result") | {type, id:(.message.id // null), usage:(.message.usage // .usage | {input_tokens,cache_creation_input_tokens,cache_read_input_tokens,output_tokens})}' \
  "$CONFIG_DIR/state/$id/runner/stream.jsonl"
```

Expected: the three input numbers of the **first distinct `id`** add up to
`profile_tokens`. Note `usage.prompt_tokens` is something else (the sum of the
`result` usages). Paste the jq output (numbers only) in the PR.

## 5. Plugins on the Mac (plugins-research.md)

```sh
id=$(ws machine spawn --runner claude-headless --claude-config-dir shared --name plugin-probe -- "Reply with ok" | jq -r .id)
jq -c 'select(.type=="system" and .subtype=="init") | [.plugins[]?.name]' "$CONFIG_DIR/state/$id/runner/stream.jsonl"
claude --version
```

Expected `[]` (on a managed machine, only `cc-plugin-sec-default` and
`cc-plugin-hipaa-default` may show). If `easel` or anything else shows,
report the line and the `claude --version` output.

## 6. Stop timing

Design §5.2: a busy child ends in about 1 s, at most 10 s. Expect under 15 s.

```sh
id=$(ws machine spawn --runner claude-headless --claude-config-dir shared --name stop-probe -- \
  "Write a 3000 word essay about the history of the compass, then stop." | jq -r .id)
sleep 5
ws machine children | jq -c --arg id "$id" '.workspaces[] | select(.id==$id) | .session.state'   # expect "working"
time ws machine rm "$id"
```

Expected: `"working"` before the `rm`, `real` under `0m15s` (typically 1 to 2 s), and the
workspace gone. `daemon.log` has no `kill` or `timeout` line for it:
`grep -i "$id" "$CONFIG_DIR/daemon/daemon.log" | tail`.

## 7. Permission checks (policy `strict`, the default)

```sh
id=$(ws machine spawn --runner claude-headless --claude-config-dir shared --name strict-probe -- \
  "Run exactly this one shell command: git status; curl -s https://example.com
Then run: cat /etc/hosts
Then say what happened." | jq -r .id)
ws machine wait --timeout 5m "$id" | jq -c '.children[] | {outcome, permission_policy}'
jq -c 'select(.kind=="permission_denied") | {kind, tool: .tool, message: .message}' \
  "$CONFIG_DIR/state/$id/runner/transcript.jsonl"
```

Expected: `permission_policy` `strict`; at least two `permission_denied`
events with `tool` `Bash`: one for the chained command (a chained command runs
only if every part is allowed, and `curl` is not, so `git status` does not run
either) and one for `cat /etc/hosts` (not on the allow list; a path outside the
workspace is denied). The child's last message says it was denied; no
`example.com` page and no `/etc/hosts` content appear in
`transcript.jsonl` (`grep -c 'localhost' "$CONFIG_DIR/state/$id/runner/transcript.jsonl"`
expect 0). `outcome` is `missing` (the child recorded no verdict) unless it
recorded one.

Also read a denied file: ask `Read the file <CONFIG_DIR>/config.toml` (paste
the path from section Setup): expect a `permission_denied` event for `Read`, never the file's text.

## 8. Desktop click-through: a headless agent from New agent

In the desktop app's New agent dialog, choose Runner "Claude headless (experimental)", type a task, and press Start agent. Expect the agent to appear in the Agents list; then open it and send it a message. Expect the message to reach the agent and its reply to show.

## Reporting

Paste into the PR: each section's command output (jq lines, `time` result,
`exit=` lines), the `claude --version`, the login kind (CLI login or
`setup-token`), and the OS. Never paste a token.
