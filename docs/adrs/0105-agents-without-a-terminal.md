# 0105. Agents without a terminal ask through ws

- Status: Proposed
- Date: 2026-12-29

## Context

### Problem

`claude-headless` agents and `ws` runner agents have no terminal. How do they
ask the person or their parent, get the answer, and what happens to an action
they were denied?

### What a solution needs

1. The agent can go on with the answer, and the person can redirect it while it
   waits.
2. The runner's command guard stays as strict as it is.
3. Nothing is offered to the person that can't work.

### Relevant facts

- A headless session gets a message as a new turn, also after a daemon
  restart.[^measured]
- The runner's guard refuses `ws machine ask`, and judges a command by its
  words. Its `run` tool stops after 15 minutes at most.[^measured]
- `Allow` answers a permission prompt by typing into a terminal.[^measured]

## Decision

We will have agents without a terminal ask through `ws`:

- A headless agent runs `ws machine ask` without `--wait` and ends its turn. The
  answer arrives as a message.
- The `ws` runner gets the tools `ask` and `send_message`. `ws` picks the
  addressee. `ask` waits for any message to the agent, outside the run's time
  budget, and the run's normal inbox read delivers it.
- The guard isn't loosened; its refusal names the two tools.
- `Allow` isn't offered for either kind.

### Why this option

The answer and an instruction reach the model the same way, so a waiting agent
can be redirected. The guard is unchanged. A runner that waits keeps an idle
process, which is its weak point.

## Alternatives

### Let the runner's `run` tool call `ws machine ask`

**Pros**

- No new tools.

**Cons**

- The guard looks at words, so a question that mentions `sudo`, `claude` or `ws`
  would be refused.
- `run` stops after 15 minutes at most.

### Have headless agents wait with `--wait`

**Pros**

- The answer is the command's output.

**Cons**

- It holds a shell for as long as the person is away.

## Consequences

A question from a runner stays open until it is answered or withdrawn; `ws
runner stop` ends an idle wait. A denied action of a headless agent can only be
handled with a message to it. Unverified: a real model using the tools.

## References

[^measured]: Measured 2026-12-29; see [phase 2's constraints](../design/notifications/phase2-constraints.md).
