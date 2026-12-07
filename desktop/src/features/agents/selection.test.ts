import { describe, expect, it } from "vitest";
import type { Entry } from "../../api";
import { entry, remoteEnvironment, treeEntries } from "../../test/fixtures";
import { entryActions } from "./remote";
import {
  eligibility,
  planBulk,
  plural,
  retainedKeys,
  subtreeKeys,
  treeOrder,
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
    ["claude-headless child", entry({ runner: "claude-headless", status: "stopped" }), idle, "A headless Claude child is held by the ws daemon and can't be resumed from here"],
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

/** A stopped local agent; sibling order follows updatedAt (most recent first). */
const agent = (key: string, parent: string | null = null, updatedAt = "2026-11-11T00:00:00Z"): Entry =>
  entry({ key, workspaceId: key, name: key, parentId: parent, status: "stopped", updatedAt });

describe("tree helpers", () => {
  const entries = treeEntries();

  it("treeOrder: parents before children, siblings most recent first, hidden ones included", () => {
    expect(treeOrder(entries)).toEqual(["orch", "rev", "t1", "t1r", "solo", "hid", "hidkid", "shell"]);
  });

  it("subtreeKeys: every descendant at every level, in tree order, hidden included; a leaf or unknown key has none", () => {
    expect(subtreeKeys(entries, "orch")).toEqual(["rev", "t1", "t1r"]);
    expect(subtreeKeys(entries, "t1")).toEqual(["t1r"]);
    expect(subtreeKeys(entries, "t1r")).toEqual([]);
    expect(subtreeKeys(entries, "ghost")).toEqual([]);
  });

  it("withDescendants: adds the subtrees once, in tree order, and keeps keys no entry has at the end", () => {
    expect(withDescendants(entries, ["solo", "t1", "t1r"])).toEqual(["t1", "t1r", "solo"]);
    expect(withDescendants(entries, ["hid", "orch"])).toEqual(["orch", "rev", "t1", "t1r", "hid", "hidkid"]);
    expect(withDescendants(entries, ["ghost", "solo"])).toEqual(["solo", "ghost"]);
  });
});

describe("retainedKeys", () => {
  const entries = treeEntries();

  it("a hidden child selected through its visible parent stays", () => {
    expect(retainedKeys(entries, ["orch", "rev"], ["orch"])).toEqual(["orch", "rev"]);
  });

  it("an agent selected on its own and filtered out is dropped", () => {
    expect(retainedKeys(entries, ["solo", "orch"], ["orch"])).toEqual(["orch"]);
  });

  it("a hidden child whose selected parent is dropped is dropped with it", () => {
    expect(retainedKeys(entries, ["orch", "rev"], [])).toEqual([]);
    expect(retainedKeys(entries, ["hid", "hidkid"], [])).toEqual([]);
  });

  it("a child stays only when its parent is selected: an unselected parent does not keep it", () => {
    expect(retainedKeys(entries, ["rev"], ["orch"])).toEqual([]);
  });

  it("a grandchild stays through a chain of selected, kept ancestors, in the order given", () => {
    expect(retainedKeys(entries, ["t1r", "t1", "orch"], ["orch"])).toEqual(["t1r", "t1", "orch"]);
    expect(retainedKeys(entries, ["orch", "t1r"], ["orch"])).toEqual(["orch", "t1r"]);
  });
});

describe("planBulk with children in the selection", () => {
  const keysIn = (items: readonly { readonly entry: Entry }[]): string[] => items.map((i) => i.entry.key);

  it("resume: a deep chain goes deepest first", () => {
    const entries = [agent("a"), agent("b", "a"), agent("c", "b"), agent("d", "c")];
    expect(keysIn(planBulk("resume", entries, ["a", "b", "c", "d"], contextOf).items)).toEqual(["d", "c", "b", "a"]);
  });

  it("resume: siblings keep tree order and each parent follows its children; the caller's order does not matter", () => {
    const entries = [
      agent("p"),
      agent("old", "p", "2026-11-11T01:00:00Z"),
      agent("new", "p", "2026-11-11T02:00:00Z"),
      agent("kid", "new", "2026-11-11T03:00:00Z"),
    ];
    const plan = planBulk("resume", entries, ["kid", "p", "old", "new"], contextOf);
    expect(keysIn(plan.items)).toEqual(["kid", "new", "old", "p"]);
    expect(plan.items.every((i) => i.dependsOn.length === 0 && !i.keepChildren && i.kept.length === 0)).toBe(true);
  });

  it("resume: two roots keep tree order, each subtree children first", () => {
    const entries = [
      agent("r1", null, "2026-11-11T05:00:00Z"),
      agent("r1k", "r1"),
      agent("r2", null, "2026-11-11T04:00:00Z"),
      agent("r2k", "r2"),
    ];
    expect(keysIn(planBulk("resume", entries, ["r2", "r2k", "r1", "r1k"], contextOf).items)).toEqual(["r1k", "r1", "r2k", "r2"]);
  });

  it("resume: a skipped middle node keeps its reason and does not block the others", () => {
    const entries = [agent("a"), agent("busy", "a"), agent("c", "busy")];
    const plan = planBulk("resume", entries, ["a", "busy", "c"], contextOf);
    expect(keysIn(plan.items)).toEqual(["c", "a"]);
    expect(plan.skipped.map((s) => [s.entry.key, s.reason])).toEqual([["busy", "Working…"]]);
  });

  it("remove: a fully selected subtree is one item with keepChildren false; every selected child is covered once, never also an item", () => {
    const entries = [agent("p"), agent("c", "p"), agent("g", "c")];
    const plan = planBulk("remove", entries, ["g", "c", "p"], contextOf);
    expect(keysIn(plan.items)).toEqual(["p"]);
    expect(plan.items[0]).toMatchObject({ keepChildren: false, kept: [], dependsOn: [] });
    expect(plan.items[0]?.included.map((e) => e.key)).toEqual(["c", "g"]);
    expect(plan.covered.map((c) => [c.entry.key, c.by.key])).toEqual([
      ["c", "p"],
      ["g", "p"],
    ]);
    expect(plan.total).toBe(3);
  });

  it("remove: a partly selected subtree removes the children first and the parent keeps its unselected child", () => {
    const entries = [agent("p"), agent("c", "p", "2026-11-11T02:00:00Z"), agent("u", "p", "2026-11-11T01:00:00Z"), agent("g", "c")];
    const plan = planBulk("remove", entries, ["p", "c"], contextOf);
    expect(keysIn(plan.items)).toEqual(["c", "p"]);
    const [child, parent] = plan.items;
    expect(child).toMatchObject({ keepChildren: true, dependsOn: [] });
    expect(child?.kept.map((e) => e.key)).toEqual(["g"]);
    expect(parent).toMatchObject({ keepChildren: true, dependsOn: ["c"] });
    expect(parent?.kept.map((e) => e.key)).toEqual(["u"]);
    expect(parent?.included).toEqual([]);
    expect(plan.covered).toEqual([]);
    expect(plan.total).toBe(2);
  });

  it("remove: a grandchild under an unselected child is removed on its own, before the parent", () => {
    const entries = [agent("p"), agent("u", "p"), agent("w", "u")];
    const plan = planBulk("remove", entries, ["p", "w"], contextOf);
    expect(keysIn(plan.items)).toEqual(["w", "p"]);
    expect(plan.items[0]).toMatchObject({ keepChildren: false, dependsOn: [] });
    expect(plan.items[1]).toMatchObject({ keepChildren: true, dependsOn: ["w"] });
    expect(plan.items[1]?.kept.map((e) => e.key)).toEqual(["u"]);
    expect(plan.covered).toEqual([]);
  });

  it("remove: an unselected cross-environment child is swept, so it is included and not kept", () => {
    const remote = entry({
      key: "win-rig:x",
      workspaceId: "x",
      name: "x",
      environment: "win-rig",
      status: "stopped",
      scopeParent: { environment: "local", workspaceId: "p" },
    });
    const entries = [agent("p"), agent("c", "p"), agent("u", "p"), remote];
    const plan = planBulk("remove", entries, ["p", "c"], contextOf);
    const parent = plan.items.find((i) => i.entry.key === "p");
    expect(parent?.keepChildren).toBe(true);
    expect(parent?.included.map((e) => e.key)).toEqual(["win-rig:x"]);
    expect(parent?.kept.map((e) => e.key)).toEqual(["u"]);
    expect(plan.total).toBe(3);
  });

  it("remove: an ineligible selected descendant is covered when the whole subtree goes, and skipped when its parent keeps children", () => {
    const entries = [agent("p"), agent("busy", "p")];
    const all = planBulk("remove", entries, ["p", "busy"], contextOf);
    expect(all.items[0]).toMatchObject({ keepChildren: false });
    expect(all.items[0]?.included.map((e) => e.key)).toEqual(["busy"]);
    expect(all.skipped).toEqual([]);
    expect(all.covered).toEqual([]);

    const more = [...entries, agent("u", "p")];
    const some = planBulk("remove", more, ["p", "busy"], contextOf);
    expect(some.items[0]).toMatchObject({ keepChildren: true });
    expect(some.skipped.map((s) => [s.entry.key, s.reason])).toEqual([["busy", "Working…"]]);
    expect(some.items[0]?.kept.map((e) => e.key).sort()).toEqual(["busy", "u"]);
  });

  it("remove: a selected cross-environment child that can't be removed is kept, not swept with its parent", () => {
    const remote = entry({
      key: "win-rig:busy",
      workspaceId: "busy",
      name: "busy",
      environment: "win-rig",
      status: "stopped",
      scopeParent: { environment: "local", workspaceId: "p" },
    });
    const entries = [agent("p"), agent("u", "p"), remote];
    const plan = planBulk("remove", entries, ["p", "win-rig:busy"], (e) => (e.environment === "local" ? idle : busy));
    expect(plan.items[0]?.included).toEqual([]);
    expect(plan.items[0]?.kept.map((e) => e.key).sort()).toEqual(["u", "win-rig:busy"]);
    expect(plan.skipped.map((s) => s.entry.key)).toEqual(["win-rig:busy"]);
  });

  it("remove: orders by the tree whatever order the keys come in", () => {
    const entries = [agent("p"), agent("c", "p"), agent("u", "p")];
    expect(keysIn(planBulk("remove", entries, ["p", "c"], contextOf).items)).toEqual(
      keysIn(planBulk("remove", entries, ["c", "p"], contextOf).items),
    );
  });
});
