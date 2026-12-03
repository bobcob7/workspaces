import { describe, expect, it } from "vitest";
import type { Entry } from "../../api";
import { entry, remoteEnvironment, treeEntries } from "../../test/fixtures";
import { entryActions } from "./remote";
import {
  eligibility,
  planBulk,
  plural,
  withDescendants,
  removeEligibility,
  resumeEligibility,
  type EligibilityContext,
} from "./selection";

const idle: EligibilityContext = { environment: undefined, now: 0, busy: false };
const busy: EligibilityContext = { ...idle, busy: true };
const contextOf = (e: Entry): EligibilityContext => (e.key === "busy" ? busy : idle);

const keysOf = (items: readonly { readonly entry: Entry }[]): string[] => items.map((i) => i.entry.key);

describe("resume eligibility", () => {
  it("resume: a stopped local agent is allowed", () => {
    expect(resumeEligibility(entry({ status: "stopped" }), idle)).toEqual({ enabled: true, reason: "" });
  });

  it.each([
    ["shell", entry({ kind: "shell" }), idle, "A shell can't be resumed"],
    ["pending kind", entry({ kind: "pending", status: "stopped" }), idle, "ws is still handing this workspace to its session"],
    ["pending status", entry({ status: "pending" }), idle, "ws is still handing this workspace to its session"],
    ["unknown kind", entry({ kind: "unknown", status: "stopped" }), idle, "Only agents can be resumed"],
    ["ws runner", entry({ runner: "ws", status: "stopped" }), idle, "A ws runner can't be resumed"],
    ["no workspace", entry({ workspaceId: null, status: "stopped" }), idle, "Not in a workspace; open it and use Resume"],
    ["no session", entry({ sessionId: null, status: "stopped" }), idle, "Has no session to resume"],
    [
      "remote environment",
      entry({ environment: "linux-server", status: "stopped" }),
      { ...idle, environment: remoteEnvironment() },
      "Resuming several agents on linux-server isn't supported yet; open it and use Resume",
    ],
    ["live status", entry({ status: "working" }), idle, "Already running"],
    ["running status", entry({ status: "running" }), idle, "Already running"],
    ["unknown status", entry({ status: "unknown" }), idle, "Its session is gone, so it can't be resumed"],
    ["busy", entry({ status: "stopped" }), busy, "Working…"],
  ])("resume: %s gives its reason", (_name, subject, ctx, reason) => {
    expect(resumeEligibility(subject, ctx)).toEqual({ enabled: false, reason });
  });

  it("resume: first match wins, so a shell that is also busy says shell", () => {
    expect(resumeEligibility(entry({ kind: "shell" }), busy).reason).toBe("A shell can't be resumed");
  });

  it("resume: a remote agent is refused even when online", () => {
    const subject = entry({ environment: "linux-server", environmentOnline: true, status: "stopped" });
    const online = { ...idle, environment: remoteEnvironment({ status: "online" }) };
    expect(resumeEligibility(subject, online).enabled).toBe(false);
  });
});

describe("remove eligibility", () => {
  it("remove: shell, unknown, bare remote session, nothing to remove and busy give their reasons", () => {
    expect(removeEligibility(entry({ kind: "shell" }), idle).reason).toBe("A shell is closed from its pane, not removed");
    expect(removeEligibility(entry({ kind: "unknown" }), idle).reason).toBe("This entry can't be removed here");
    expect(
      removeEligibility(
        entry({ environment: "linux-server", environmentOnline: true, workspaceId: null, sessionId: "s1" }),
        { ...idle, environment: remoteEnvironment({ status: "online" }) },
      ).reason,
    ).toBe("Deleting a bare session on linux-server isn't supported");
    expect(removeEligibility(entry({ workspaceId: null, sessionId: null }), idle).reason).toBe("Nothing to remove");
    expect(removeEligibility(entry(), busy).reason).toBe("Working…");
  });

  it("remove: an offline environment gives entryActions' reason", () => {
    const env = remoteEnvironment({ status: "offline", lastSeen: null });
    const subject = entry({ environment: "linux-server", environmentOnline: false });
    const expected = entryActions(subject, env, 0).remove;
    const state = removeEligibility(subject, { ...idle, environment: env });
    expect(expected.enabled).toBe(false);
    expect(state).toEqual({ enabled: false, reason: expected.reason });
    expect(state.reason).toBe("linux-server is offline");
  });

  it("remove: a hidden agent, a review, a ws runner and a pending workspace are allowed", () => {
    const review = entry({
      review: { repo: "r", ref: "abc", requester: "me", profiles: [], pr: null },
    });
    expect(removeEligibility(entry({ hidden: true, status: "idle" }), idle).enabled).toBe(true);
    expect(removeEligibility(review, idle).enabled).toBe(true);
    expect(removeEligibility(entry({ runner: "ws", status: "working" }), idle).enabled).toBe(true);
    expect(removeEligibility(entry({ kind: "pending", status: "pending" }), idle).enabled).toBe(true);
  });

  it("eligibility dispatches to the matching action", () => {
    const subject = entry({ kind: "shell" });
    expect(eligibility("remove", subject, idle)).toEqual(removeEligibility(subject, idle));
    expect(eligibility("resume", subject, idle)).toEqual(resumeEligibility(subject, idle));
  });
});

describe("planBulk", () => {
  const entries = treeEntries();

  it("plan: a selected child of a selected parent is covered, not planned", () => {
    const plan = planBulk("remove", entries, withDescendants(entries, ["orch", "t1"]), contextOf);
    expect(keysOf(plan.items)).toEqual(["orch"]);
    expect(plan.covered.map((c) => [c.entry.key, c.by.key])).toEqual([
      ["rev", "orch"],
      ["t1", "orch"],
      ["t1r", "orch"],
    ]);
  });

  it("plan: covered by the top-most selected ancestor", () => {
    const plan = planBulk("remove", entries, withDescendants(entries, ["orch", "t1", "t1r"]), contextOf);
    expect(keysOf(plan.items)).toEqual(["orch"]);
    expect(plan.covered.map((c) => [c.entry.key, c.by.key])).toEqual([
      ["rev", "orch"],
      ["t1", "orch"],
      ["t1r", "orch"],
    ]);
  });

  it("plan: an ineligible parent does not cover its child", () => {
    const plan = planBulk("remove", entries, ["orch", "t1"], (e) => (e.key === "orch" ? busy : idle));
    expect(plan.skipped.map((s) => [s.entry.key, s.reason])).toEqual([["orch", "Working…"]]);
    expect(keysOf(plan.items)).toEqual(["t1"]);
    expect(plan.covered).toEqual([]);
  });

  it("plan: included lists every descendant and total counts each once", () => {
    const single = planBulk("remove", entries, withDescendants(entries, ["orch"]), contextOf);
    expect(keysOf(single.items)).toEqual(["orch"]);
    expect(single.items[0]?.included.map((e) => e.key).sort()).toEqual(["rev", "t1", "t1r"]);
    expect(single.total).toBe(4);

    const withCovered = planBulk("remove", entries, withDescendants(entries, ["orch", "t1", "solo"]), contextOf);
    expect(withCovered.total).toBe(5);
  });

  it("plan: resume never covers or includes children, and lists the child first", () => {
    const parent = entry({ key: "p", workspaceId: "p", status: "stopped" });
    const child = entry({ key: "c", workspaceId: "c", parentId: "p", status: "stopped" });
    const plan = planBulk("resume", [parent, child], ["p", "c"], contextOf);
    expect(keysOf(plan.items)).toEqual(["c", "p"]);
    expect(plan.items.every((i) => i.included.length === 0)).toBe(true);
    expect(plan.covered).toEqual([]);
    expect(plan.total).toBe(2);
  });

  it("plan: keeps screen order and drops unknown and duplicate keys", () => {
    const plan = planBulk("remove", entries, ["solo", "ghost", "hid", "solo", "shell"], contextOf);
    expect(keysOf(plan.items)).toEqual(["solo", "hid"]);
    expect(plan.skipped.map((s) => s.entry.key)).toEqual(["shell"]);
    expect(plan.covered).toEqual([]);
  });
});

describe("plural", () => {
  it("plural: 1 agent, 2 agents", () => {
    expect(plural(1, "agent")).toBe("1 agent");
    expect(plural(2, "agent")).toBe("2 agents");
    expect(plural(0, "agent")).toBe("0 agents");
  });
});
