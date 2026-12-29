# 0102. Agents reach the person through the mailbox, and the apps read one feed for the whole machine

- Status: Accepted (2026-12-25)
- Date: 2026-12-24
- Amends: [0096](0096-agent-comms.md) (the person becomes a target an agent can
  name; the person's long-poll limit) and
  [0031](0031-desktop-sections-rail.md) (a ninth section, Inbox)

## Context

### Problem

An agent can message only its own tree, and the person has no mailbox of their
own: the apps watch each workspace separately. How does an agent tell or ask
the person something, and how do the apps show all of it in one list?

### What a solution needs

1. **Stored**: a question survives a restart of the app, the daemon and the
   machine.
2. **One list** for every workspace on the machine, without a watch for each.
3. **The person isn't flooded**: only a top-level agent reaches them directly.
4. **An answer reaches the agent** even when the command waiting for it died.
5. **No second store**: messages stay where 0096 put them.

### Relevant facts

- The daemon allows 4 blocked long-polls per identity, and every person caller
  is the same identity. The desktop app starts one watch per workspace, so the
  fifth is refused[^polls].
- The web server never starts a mail watch, so a message never causes a web
  push[^web].
- `log.jsonl` numbers messages per tree. A receipt changes a message's state
  without a new number, so "everything after N" misses state changes[^store].
- `Mail.Wait` returns at once for a withdrawn or expired question[^wait].

## Decision

**We will let an agent name `person` as a target, keep the message in its own
tree's log, and serve the person one snapshot of every open item on the
machine.**

1. **Commands.** `ws machine send person`, `ws machine ask person` and
   `ws machine withdraw <ID>`. `--wait` without a duration waits until the
   question closes.
2. **Who.** A child is refused with `use_parent`, a loop run's question with
   `loop_run`, and a workspace made for another machine with
   `person_unavailable`.
3. **The 10-minute rule.** A child's question to an ancestor that has been open
   for 10 minutes is also in the person's feed, and the person may answer it.
   The first answer wins.
4. **Feed.** `ws message feed` (`POST /v1/mail/feed`) returns every open item
   and the last closed ones with a `version`. Passing the version back blocks
   until the list differs. There is no cursor.
5. **Messages from `ws`.** Notices `ws` writes itself (a loop run's blocked
   question, a blocked action, an untrusted folder) are stored as a `note` from
   a `ws` party, with a typed `data`. No request can set that party.
6. **Limits.** The person may hold 64 long-polls. An agent's waits on its own
   questions count apart from its other polls, up to its 5 open questions.
7. **Late answers.** If nobody is waiting on an answered question after 5
   seconds, the daemon types one fixed line into the agent's session, once.
8. **Inbox** is the ninth section. It is first in the rail and has the shortcut
   Mod+9, so Mod+1 to Mod+8 keep their sections.

### Why this option

A snapshot costs more bytes than a cursor, but it can't miss a state change, a
removed workspace or the 10-minute rule, all of which happen without a new
message. Bodies are cut to 4 KiB in it, and it holds at most 200 closed items.

## Alternatives

### A separate notification store

**Pros**

- One file to read, with its own numbering.

**Cons**

- A question would live in two places, and the answer would have to be kept the
  same in both.

### Raise the limit and keep one watch per workspace

**Pros**

- A one-line change.

**Cons**

- One `ws` process per workspace on every app, all the time, and still no list.

## Consequences

- `ws message list` and `watch` stay as they are.
- An older app keeps working against a newer `ws`: it ignores the feed.
- Removing a workspace closes its questions, because the feed leaves out
  messages of a workspace that no longer exists.

## References

[^polls]: This repo at e90fa37b: `internal/mailsvc/polls.go` (`maxLongPolls`, `pollKey`) and `desktop/src-tauri/src/tray/watcher.rs` (`spawn_mail_watches`).
[^web]: Same commit: `spawn_mail_watches` is `#[cfg(feature = "desktop")]`; `desktop/src-tauri/src/online/server.rs` (`Notifier::run`) only reads listings.
[^store]: Same commit: `internal/mail/store.go` (`stamp`, `receiptTo`).
[^wait]: Same commit: `internal/mailsvc/wait.go`, the `isClosed` branch.
