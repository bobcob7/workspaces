# Plugins under the minimal profile

Measured 2026-12-07 with the real Claude Code **2.1.337** on Linux against
fake-anthropic, a fresh `CLAUDE_CONFIG_DIR` and one fake plugin installed in
it (`fakeplug@fakemk`, from a local marketplace, no network). Method and
shorthand follow [constraints.md](constraints.md). The probe is
`e2e/claude/plugins_test.go` (`make e2e-claude`).

## Finding

The owner's Mac run of the minimal profile showed 5 plugins
(`cc-plugin-agents-md`, `-telemetry`, `-privacy`, `-plugin-authoring`,
`-easel`) with 0 skills and 0 MCP servers.

- They are **bundled plugins** compiled into the claude binary, not
  installed ones. Claude registers them at start-up, whatever the
  `--setting-sources` list. Which ones load depends on the entrypoint, on
  `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC` (the telemetry plugin loads
  only when it is unset; the e2e harness sets it, a person's machine does
  not) and on the platform or an Anthropic-side gate (easel did not load
  here in any entrypoint tried).
- A plugin *installed* in the config dir (`enabledPlugins` of the user
  settings) is already dropped by `--setting-sources=`. The fake plugin
  appears only without it.
- The supported off switch is `enabledPlugins` in the `--settings` file:
  `"cc-plugin-<name>@builtin": false`. The name must be the full
  `cc-plugin-` form; the short form (`agents-md@builtin`) disabled only
  some of them.

## Measured

The body sizes and the rows for short names, `--safe-mode`, `--bare`,
the other entrypoints and `CLAUDE_CODE_DISABLE_BUNDLED_SKILLS` are ad hoc
runs of the author; the committed probe does not reproduce them. The probe
covers the plugin lists and the equal request size of rows 2 and 4.

`init` = plugins in the `system/init` line; `body` = `body_bytes` of the
first `/v1/messages` request the fake received for "say hi". MIN is the
runner's flags (`claude.HeadlessArgs`) with `autoMemoryEnabled: false`.

| Configuration | init plugins | body |
|---|---|---|
| default flags, fake plugin installed | fakeplug + 4 bundled | 52 854 |
| MIN | 4 bundled (agents-md, privacy, plugin-authoring, verbs) | 21 577 |
| MIN, traffic switch unset | 5 bundled (adds telemetry) | 21 190 |
| MIN + `enabledPlugins` full names false (4 loaded ones) | none | 21 577 |
| MIN + same, short names | privacy, verbs remain | 21 577 |
| MIN + all 20 bundled names false | none | 21 577 |
| MIN, traffic unset, all 20 false | none | 21 190 |
| MIN, traffic unset, entrypoint `cli`, `claude-desktop`, `sdk-ts` | 5 bundled; none with all off | 20 996 to 21 190 |
| MIN + `--safe-mode` | 4 bundled (built-in plugins stay) | 21 577 |
| MIN + `--bare` or `CLAUDE_CODE_SIMPLE=1` | 4 bundled, but 3 tools, no CLAUDE.md, no hooks | 4 317 |
| MIN + `CLAUDE_CODE_DISABLE_BUNDLED_SKILLS=1` | 4 bundled | 21 577 |

**Request size:** no effect. The bundled plugins add nothing to the first
request in the minimal profile (their skills are off with
`--disable-slash-commands`); the 387-byte difference between rows 2 and 3
comes from the traffic switch, not from plugins. The cost of a loaded
plugin is behaviour: hooks, a telemetry channel, session-start work.
Tokens on the real API: not measured, the same as the bytes here
(UNVERIFIED).

## Decision

The runner's `settings.json` carries `enabledPlugins` with every bundled
plugin set to `false` (`claudehost.DisabledBuiltinPlugins`), in both
writers (`headless_start.go` and the daemon's `session.go`).

Left on, on purpose: `cc-plugin-sec-default` and `cc-plugin-hipaa-default`.
They are the organization's security and compliance plugins; a
managed-settings machine seats them itself, and a ws profile must not
switch them off. Not tested (no managed policy file is available here).

`--bare` and `CLAUDE_CODE_SIMPLE` also remove plugins' hooks but change the
profile (3 tools, no CLAUDE.md, no keychain or OAuth, auth by API key only),
so they are not used. `--safe-mode` keeps the bundled plugins.

## Known limits

- A new Claude Code release can add a bundled plugin. It would load until
  its name is added to `optionalBuiltinPlugins`. The e2e probe asserts
  "no plugin at all" on the installed binary, so `make e2e-claude` catches
  it after an upgrade, but only a plugin that loads on Linux under the
  probe's two traffic-switch settings. A plugin gated to the Mac (like
  easel) or to a managed machine is missed: after each upgrade also run
  the Mac check below.
- Managed (organization) policy plugins are out of reach by design.
- Whether the Mac's easel plugin is switched off is UNVERIFIED; it did not
  load on Linux.

## What only the owner can check (Mac)

Start a headless agent, then read its init line:

```sh
# CONFIG_DIR is ws's config directory: the one that holds config.toml.
id=$(ws machine spawn --runner claude-headless --claude-config-dir shared --name plugin-probe -- "Reply with ok" | jq -r .id)
# the runner's files are CONFIG_DIR/state/<id>/runner/ (design.md 5.3)
jq -c 'select(.type=="system" and .subtype=="init") | [.plugins[]?.name]' "$CONFIG_DIR/state/$id/runner/stream.jsonl"
```

`--runner claude-headless` is required: the default (`claude`) starts the
interactive runner, which has a different profile and writes no
`stream.jsonl`. If `.id` is not the workspace id in the spawn JSON, take
the id from `ws machine children`.

If the owner has a managed machine, run the same check there too: it
settles the UNVERIFIED sec-default/hipaa-default claims above.

Expected `[]` (or only `cc-plugin-sec-default`/`-hipaa-default` on a managed
machine). If easel still shows, report the line and the output of
`claude --version`.
