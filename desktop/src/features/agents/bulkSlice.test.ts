import { describe, expect, it, vi } from "vitest";
import type { Entry, Listing } from "../../api";
import { entry, fakeApi, fakeHost, remoteEnvironment, testStore, treeEntries } from "../../test/fixtures";
import { sectionChosen, selected } from "../ui/uiSlice";
import {
  eligibilityContextFor,
  removeConfirmOpened,
  runBulk,
  stopRequested,
  undoRetryBulk,
  type BulkRun,
} from "./bulkSlice";
import { selectionStarted } from "./selectionSlice";
import { eligibilityContext, planBulk, withDescendants, type BulkPlan } from "./selection";
import { runBounded, summarize } from "./bulk";
import type { RootState } from "../../store";

vi.mock("./bulk", async (importOriginal) => {
  const actual = await importOriginal<typeof import("./bulk")>();
  return { ...actual, runBounded: vi.fn(actual.runBounded), summarize: vi.fn(actual.summarize) };
});

/** A promise a test settles by hand. */
const deferred = (): { promise: Promise<void>; resolve: () => void; reject: (reason: unknown) => void } => {
  let resolve: () => void = () => undefined;
  let reject: (reason: unknown) => void = () => undefined;
  const promise = new Promise<void>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
};

/** Lets pending work (the runner, the list refresh) finish. */
const settle = (): Promise<void> => new Promise((resolve) => setTimeout(resolve, 0));

const stopped = (key: string, workspaceId = key): Entry =>
  entry({ key, workspaceId, name: key, sessionId: `s-${key}`, status: "stopped" });

const planResume = (store: { getState: () => RootState }, entries: readonly Entry[], keys: readonly string[]) =>
  planBulk("resume", entries, keys, eligibilityContextFor(store.getState()));

const planRemove = (store: { getState: () => RootState }, entries: readonly Entry[], keys: readonly string[]) =>
  planBulk("remove", entries, keys, eligibilityContextFor(store.getState()));

const listingOf = (entries: readonly Entry[]): Listing => ({ entries, warnings: [] });

const lastToast = (store: { getState: () => RootState }) => store.getState().ui.toasts.at(-1);

describe("bulk slice", () => {
  it("resume calls resumeAgent once per item, one at a time", async () => {
    let inflight = 0;
    let peak = 0;
    const resumeAgent = vi.fn(async (workspaceId: string) => {
      inflight += 1;
      peak = Math.max(peak, inflight);
      await settle();
      inflight -= 1;
      return { id: workspaceId, restored: true, state: "stopped" };
    });
    const entries = [stopped("a"), stopped("b")];
    const api = fakeApi({ resumeAgent, listEntries: vi.fn(async () => listingOf(entries)) });
    const store = testStore({ api });

    await store.dispatch(runBulk({ plan: planResume(store, entries, ["a", "b"]) }));

    expect(resumeAgent.mock.calls).toEqual([
      ["a", "local"],
      ["b", "local"],
    ]);
    expect(peak).toBe(1);
  });

  it("remove closes the attach terminal, then removes with keepChildren false", async () => {
    const terminals = fakeHost();
    const api = fakeApi({ listEntries: vi.fn(async () => listingOf([])) });
    const store = testStore({ api, terminals });
    const target = entry();

    await store.dispatch(runBulk({ plan: planRemove(store, [target], [target.key]) }));

    expect(terminals.close).toHaveBeenCalledWith("attach:e8cdf5d8");
    expect(api.removeEntry).toHaveBeenCalledWith("fix-login", "e8cdf5d8", false, "local");
    const closedAt = vi.mocked(terminals.close).mock.invocationCallOrder[0] ?? Infinity;
    const removedAt = vi.mocked(api.removeEntry).mock.invocationCallOrder[0] ?? -Infinity;
    expect(closedAt).toBeLessThan(removedAt);
  });

  it("partial failure: an error toast with Retry and Details, failed keys stay selected", async () => {
    const entries = [stopped("a"), stopped("b")];
    const api = fakeApi({
      resumeAgent: vi.fn(async (workspaceId: string) => {
        if (workspaceId === "a") {
          throw new Error("no respawn");
        }
        return { id: workspaceId, restored: true, state: "stopped" };
      }),
      listEntries: vi.fn(async () => listingOf(entries)),
    });
    const store = testStore({ api });

    await store.dispatch(runBulk({ plan: planResume(store, entries, ["a", "b"]) }));
    await settle();

    const runId = store.getState().bulk.run?.id;
    expect(runId).toMatch(/^bulk-\d+$/);
    expect(lastToast(store)).toMatchObject({
      severity: "error",
      message: "Couldn't resume 1 of 2 agents: a",
      detail: "a: no respawn",
      action: { label: "Retry", command: { kind: "retryBulk", target: runId } },
    });
    expect(store.getState().selection.keys).toEqual(["a"]);
    const items = store.getState().bulk.run?.items ?? [];
    expect(items.find((item) => item.key === "a")).toMatchObject({
      status: "failed",
      error: { code: "internal", message: "no respawn" },
    });
    expect(items.find((item) => item.key === "b")).toMatchObject({ status: "done", error: null });
  });

  it("success: one success toast, one refresh, selection mode ends", async () => {
    const entries = [stopped("a"), stopped("b")];
    const api = fakeApi({ listEntries: vi.fn(async () => listingOf(entries)) });
    const store = testStore({ api });
    store.dispatch(selectionStarted(["a", "b"]));

    await store.dispatch(runBulk({ plan: planResume(store, entries, ["a", "b"]) }));
    await settle();

    const toasts = store.getState().ui.toasts;
    expect(toasts).toHaveLength(1);
    expect(toasts[0]).toMatchObject({ severity: "success", message: "Resumed 2 agents" });
    expect(toasts[0]).not.toHaveProperty("action");
    expect(toasts[0]).not.toHaveProperty("detail");
    expect(api.listEntries).toHaveBeenCalledTimes(1);
    expect(store.getState().selection.active).toBe(false);
  });

  it("remove toast counts the agents it started with, and a skipped entry is reported", async () => {
    const entries = treeEntries();
    const api = fakeApi({ listEntries: vi.fn(async () => listingOf([])) });

    const single = testStore({ api });
    await single.dispatch(runBulk({ plan: planRemove(single, entries, withDescendants(entries, ["orch"])) }));
    await settle();
    expect(lastToast(single)).toMatchObject({ severity: "success", message: "Removed 1 agent and 3 it started" });

    const withSkipped = testStore({ api });
    await withSkipped.dispatch(runBulk({ plan: planRemove(withSkipped, entries, withDescendants(entries, ["orch", "solo", "shell"])) }));
    await settle();
    expect(lastToast(withSkipped)).toMatchObject({ severity: "success", message: "Removed 2 agents and 3 they started; skipped 1" });
    expect(withSkipped.getState().bulk.run?.skipped).toBe(1);
  });

  it("removing the open agent or one included under a removed parent selects nothing", async () => {
    const entries = treeEntries();
    const api = fakeApi({ listEntries: vi.fn(async () => listingOf([])) });

    const openParent = testStore({ api });
    openParent.dispatch(selected("orch"));
    await openParent.dispatch(runBulk({ plan: planRemove(openParent, entries, withDescendants(entries, ["orch"])) }));
    expect(openParent.getState().ui.selectedKey).toBeNull();

    const openChild = testStore({ api });
    openChild.dispatch(selected("t1"));
    await openChild.dispatch(runBulk({ plan: planRemove(openChild, entries, withDescendants(entries, ["orch"])) }));
    expect(openChild.getState().ui.selectedKey).toBeNull();
  });

  it("a failed remove of the open agent keeps it selected", async () => {
    const entries = treeEntries();
    const api = fakeApi({
      removeEntry: vi.fn(async () => {
        throw new Error("busy");
      }),
      listEntries: vi.fn(async () => listingOf([])),
    });
    const store = testStore({ api });
    store.dispatch(selected("orch"));

    await store.dispatch(runBulk({ plan: planRemove(store, entries, ["orch"]) }));

    expect(store.getState().bulk.run?.items[0]).toMatchObject({ key: "orch", status: "failed" });
    expect(store.getState().ui.selectedKey).toBe("orch");
  });

  it("a remove item records the keys removed with it", async () => {
    const entries = treeEntries();
    const api = fakeApi({ listEntries: vi.fn(async () => listingOf([])) });
    const store = testStore({ api });

    await store.dispatch(runBulk({ plan: planRemove(store, entries, withDescendants(entries, ["orch"])) }));

    const included = store.getState().bulk.run?.items[0]?.included ?? [];
    expect([...included].sort()).toEqual(["rev", "t1", "t1r"]);
  });

  it("starting a run closes the remove confirmation", async () => {
    const entries = [stopped("a")];
    const store = testStore({ api: fakeApi({ listEntries: vi.fn(async () => listingOf(entries)) }) });
    store.dispatch(removeConfirmOpened(["x"]));

    await store.dispatch(runBulk({ plan: planResume(store, entries, ["a"]) }));

    expect(store.getState().bulk.confirmKeys).toBeNull();
  });

  it("a second run is refused while one is unfinished", async () => {
    const gate = deferred();
    const entries = [stopped("a"), stopped("b")];
    const resumeAgent = vi.fn(async (workspaceId: string) => {
      await gate.promise;
      return { id: workspaceId, restored: true, state: "stopped" };
    });
    const store = testStore({ api: fakeApi({ resumeAgent, listEntries: vi.fn(async () => listingOf(entries)) }) });

    const first = store.dispatch(runBulk({ plan: planResume(store, entries, ["a"]) }));
    await settle();
    await store.dispatch(runBulk({ plan: planResume(store, entries, ["b"]) }));
    expect(resumeAgent).toHaveBeenCalledTimes(1);

    gate.resolve();
    await first;
    expect(resumeAgent).toHaveBeenCalledTimes(1);
  });

  it("an empty plan does not start a run", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    await store.dispatch(runBulk({ plan: planResume(store, [], []) }));
    expect(store.getState().bulk.run).toBeNull();
    expect(api.resumeAgent).not.toHaveBeenCalled();
  });

  it("Stop: stopRequested cancels the queued items", async () => {
    const gate = deferred();
    const entries = [stopped("a"), stopped("b"), stopped("c")];
    const resumeAgent = vi.fn(async (workspaceId: string) => {
      await gate.promise;
      return { id: workspaceId, restored: true, state: "stopped" };
    });
    const store = testStore({ api: fakeApi({ resumeAgent, listEntries: vi.fn(async () => listingOf(entries)) }) });

    store.dispatch(selectionStarted(["a", "b", "c"]));

    const running = store.dispatch(runBulk({ plan: planResume(store, entries, ["a", "b", "c"]) }));
    await settle();
    store.dispatch(stopRequested());
    expect(store.getState().bulk.run?.items.map((item) => item.status)).toEqual(["running", "cancelled", "cancelled"]);
    gate.resolve();
    await running;
    await settle();

    expect(resumeAgent).toHaveBeenCalledTimes(1);
    expect(store.getState().bulk.run?.items.map((item) => item.status)).toEqual(["done", "cancelled", "cancelled"]);
    expect(lastToast(store)).toMatchObject({ severity: "warning", message: "Stopped after resuming 1 of 3 agents" });
    expect(store.getState().selection).toMatchObject({ active: true, keys: ["b", "c"] });
  });

  it("Stop after the run has finished changes nothing", async () => {
    const entries = [stopped("a")];
    const store = testStore({ api: fakeApi({ listEntries: vi.fn(async () => listingOf(entries)) }) });

    await store.dispatch(runBulk({ plan: planResume(store, entries, ["a"]) }));
    const before = store.getState().bulk.run;
    store.dispatch(stopRequested());

    expect(store.getState().bulk.run).toBe(before);
    expect(store.getState().bulk.run).toMatchObject({ stopping: false, finished: true });
  });

  it("Retry after Stop re-runs the items Stop cancelled", async () => {
    const gate = deferred();
    const entries = [stopped("a"), stopped("b"), stopped("c")];
    const resumeAgent = vi.fn(async (workspaceId: string) => {
      await gate.promise;
      return { id: workspaceId, restored: true, state: "stopped" };
    });
    const store = testStore({ api: fakeApi({ resumeAgent, listEntries: vi.fn(async () => listingOf(entries)) }) });

    const running = store.dispatch(runBulk({ plan: planResume(store, entries, ["a", "b", "c"]) }));
    await settle();
    store.dispatch(stopRequested());
    gate.resolve();
    await running;
    await settle();
    expect(store.getState().bulk.run?.items.map((item) => item.status)).toEqual(["done", "cancelled", "cancelled"]);

    const runId = store.getState().bulk.run?.id ?? "";
    store.dispatch(undoRetryBulk({ kind: "retryBulk", target: runId }));
    await settle();
    await settle();

    expect(resumeAgent.mock.calls).toEqual([
      ["a", "local"],
      ["b", "local"],
      ["c", "local"],
    ]);
  });

  it("Retry of a resume re-runs only the failed ones", async () => {
    const entries = [stopped("a"), stopped("b")];
    const resumeAgent = vi
      .fn(async (workspaceId: string, _environment?: string) => ({ id: workspaceId, restored: true, state: "stopped" }))
      .mockRejectedValueOnce(new Error("first try"));
    const store = testStore({ api: fakeApi({ resumeAgent, listEntries: vi.fn(async () => listingOf(entries)) }) });

    await store.dispatch(runBulk({ plan: planResume(store, entries, ["a", "b"]) }));
    await settle();
    const runId = store.getState().bulk.run?.id ?? "";
    store.dispatch(undoRetryBulk({ kind: "retryBulk", target: runId }));
    await settle();
    await settle();

    expect(resumeAgent.mock.calls).toEqual([
      ["a", "local"],
      ["b", "local"],
      ["a", "local"],
    ]);
  });

  it("Retry of a remove reopens the confirmation for the failed ones instead of removing", async () => {
    const entries = [entry({ key: "a", workspaceId: "a", sessionId: "s-a", name: "a" })];
    const api = fakeApi({
      removeEntry: vi.fn(async () => {
        throw new Error("busy");
      }),
      listEntries: vi.fn(async () => listingOf(entries)),
    });
    const store = testStore({ api });

    await store.dispatch(runBulk({ plan: planRemove(store, entries, ["a"]) }));
    await settle();
    const runId = store.getState().bulk.run?.id ?? "";
    expect(api.removeEntry).toHaveBeenCalledTimes(1);

    store.dispatch(sectionChosen("loops"));
    store.dispatch(undoRetryBulk({ kind: "retryBulk", target: runId }));

    expect(api.removeEntry).toHaveBeenCalledTimes(1);
    expect(store.getState().bulk.confirmKeys).toEqual(["a"]);
    expect(store.getState().selection).toMatchObject({ active: true, keys: ["a"] });
    expect(store.getState().ui.section).toBe("agents");
  });

  it("Retry of an old run says Nothing to retry", async () => {
    const entries = [stopped("a"), stopped("b")];
    const store = testStore({ api: fakeApi({ listEntries: vi.fn(async () => listingOf(entries)) }) });

    await store.dispatch(runBulk({ plan: planResume(store, entries, ["a"]) }));
    const oldId = store.getState().bulk.run?.id ?? "";
    await store.dispatch(runBulk({ plan: planResume(store, entries, ["b"]) }));

    store.dispatch(undoRetryBulk({ kind: "retryBulk", target: oldId }));

    expect(lastToast(store)).toMatchObject({ severity: "info", message: "Nothing to retry" });
  });

  it("eligibilityContext marks keys of a running item busy and finds a remote entry's environment", () => {
    const item = (key: string, status: BulkRun["items"][number]["status"]) => ({
      key,
      name: key,
      status,
      error: null,
      included: [],
      keepChildren: false,
      kept: [],
    });
    const run: BulkRun = {
      id: "bulk-9",
      action: "resume",
      items: [item("a", "running"), item("b", "queued"), item("c", "done")],
      skipped: 0,
      stopping: false,
      finished: false,
    };
    const environment = remoteEnvironment();
    const contextFor = eligibilityContext({ busy: [], environments: [environment], run, now: 0 });

    expect(contextFor(entry({ key: "a" })).busy).toBe(true);
    expect(contextFor(entry({ key: "b" })).busy).toBe(true);
    expect(contextFor(entry({ key: "c" })).busy).toBe(false);
    expect(contextFor(entry({ key: "r", environment: "linux-server" })).environment).toBe(environment);
    expect(contextFor(entry({ key: "l" })).environment).toBeUndefined();
    expect(eligibilityContext({ busy: ["c"], environments: [], run: null, now: 0 })(entry({ key: "c" })).busy).toBe(true);
  });

  it("eligibilityContext picks the environment whose name matches the entry, not the first one", () => {
    const first = remoteEnvironment({ id: "env_7f3a", name: "linux-server" });
    const second = remoteEnvironment({ id: "env_9b2c", name: "mac-box" });
    const contextFor = eligibilityContext({ busy: [], environments: [first, second], run: null, now: 0 });

    expect(contextFor(entry({ key: "m", environment: "mac-box" })).environment).toBe(second);
    expect(contextFor(entry({ key: "f", environment: "linux-server" })).environment).toBe(first);
    expect(contextFor(entry({ key: "u", environment: "unknown-box" })).environment).toBeUndefined();
  });

  it("eligibilityContextFor reads busy agents, the remote environment and the clock from the store", () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    try {
      vi.setSystemTime(new Date("2026-12-03T10:00:00Z"));
      const base = testStore().getState();
      const offline = remoteEnvironment({ status: "offline" });
      const store = testStore({
        state: {
          agents: { ...base.agents, busy: ["fix-login"] },
          environments: { ...base.environments, items: [offline] },
        },
      });

      const contextFor = eligibilityContextFor(store.getState());

      expect(contextFor(entry({ key: "fix-login" })).busy).toBe(true);
      expect(contextFor(entry({ key: "other" })).busy).toBe(false);
      const remote = contextFor(entry({ key: "r", environment: "linux-server" }));
      expect(remote.environment).toEqual(offline);
      expect(remote.now).toBe(Date.parse("2026-12-03T10:00:00Z"));
    } finally {
      vi.useRealTimers();
    }
  });

  it("Retry with no run at all says Nothing to retry", () => {
    const store = testStore();

    store.dispatch(undoRetryBulk({ kind: "retryBulk", target: "bulk-1" }));

    expect(lastToast(store)).toMatchObject({ severity: "info", message: "Nothing to retry" });
  });

  it("a remove of a remote entry passes its environment to removeEntry", async () => {
    const environment = remoteEnvironment();
    const base = testStore().getState();
    const remote = entry({ key: "r", workspaceId: "r", sessionId: "s-r", name: "r", environment: environment.name });
    const api = fakeApi({ listEntries: vi.fn(async () => listingOf([])) });
    const store = testStore({ api, state: { environments: { ...base.environments, items: [environment] } } });

    await store.dispatch(runBulk({ plan: planRemove(store, [remote], ["r"]) }));

    expect(api.removeEntry).toHaveBeenCalledWith("r", "s-r", false, environment.name);
  });

  it("remove runs three at a time, and starts the fourth when one settles", async () => {
    const gates = new Map<string, ReturnType<typeof deferred>>();
    const removeEntry = vi.fn(async (workspaceId: string | null) => {
      const gate = deferred();
      gates.set(String(workspaceId), gate);
      await gate.promise;
    });
    const keys = ["k0", "k1", "k2", "k3"];
    const entries = keys.map((key) => entry({ key, workspaceId: key, sessionId: null, name: key }));
    const store = testStore({ api: fakeApi({ removeEntry, listEntries: vi.fn(async () => listingOf([])) }) });

    const running = store.dispatch(runBulk({ plan: planRemove(store, entries, keys) }));
    await settle();
    expect(removeEntry).toHaveBeenCalledTimes(3);

    gates.get("k0")?.resolve();
    await settle();
    expect(removeEntry).toHaveBeenCalledTimes(4);
    expect(removeEntry).toHaveBeenLastCalledWith("k3", null, false, "local");

    for (const gate of gates.values()) {
      gate.resolve();
    }
    await running;
  });

  /** Runs four removes with three gated in flight, then Stops: k3 is the queued item. */
  const stopWithQueuedRemove = async (open: string) => {
    const gates = new Map<string, ReturnType<typeof deferred>>();
    const removeEntry = vi.fn(async (workspaceId: string | null) => {
      const gate = deferred();
      gates.set(String(workspaceId), gate);
      await gate.promise;
    });
    const entries = [
      ...["k0", "k1", "k2", "k3"].map((key) => entry({ key, workspaceId: key, sessionId: null, name: key })),
      entry({ key: "k3c", workspaceId: "k3c", sessionId: null, name: "k3c", parentId: "k3" }),
    ];
    const store = testStore({ api: fakeApi({ removeEntry, listEntries: vi.fn(async () => listingOf([])) }) });
    store.dispatch(selected(open));

    const running = store.dispatch(runBulk({ plan: planRemove(store, entries, ["k0", "k1", "k2", "k3"]) }));
    await settle();
    store.dispatch(stopRequested());
    for (const key of ["k0", "k1", "k2"]) {
      gates.get(key)?.resolve();
    }
    await running;
    await settle();
    return store;
  };

  it("Stop cancels a queued open agent and leaves it selected", async () => {
    const store = await stopWithQueuedRemove("k3");

    expect(store.getState().bulk.run?.items.map((item) => item.status)).toEqual(["done", "done", "done", "cancelled"]);
    expect(store.getState().ui.selectedKey).toBe("k3");
  });

  it("Stop cancels the queued parent of the open agent, which stays selected", async () => {
    const store = await stopWithQueuedRemove("k3c");

    expect(store.getState().bulk.run?.items[3]).toMatchObject({ key: "k3", status: "cancelled" });
    expect(store.getState().ui.selectedKey).toBe("k3c");
  });

  it("removeConfirmOpened and removeConfirmClosed set the confirmation keys", () => {
    const store = testStore();
    store.dispatch(removeConfirmOpened(["a", "b"]));
    expect(store.getState().bulk.confirmKeys).toEqual(["a", "b"]);
    store.dispatch({ type: "bulk/removeConfirmClosed" });
    expect(store.getState().bulk.confirmKeys).toBeNull();
  });
});

describe("bulk slice: internal errors, ids and plans built by hand", () => {
  it("a throwing summary still finishes the run, so the next run is accepted", async () => {
    const entries = [stopped("a"), stopped("b")];
    const resumeAgent = vi.fn(async (workspaceId: string) => ({ id: workspaceId, restored: true, state: "stopped" }));
    const store = testStore({ api: fakeApi({ resumeAgent, listEntries: vi.fn(async () => listingOf(entries)) }) });
    vi.mocked(summarize).mockImplementationOnce(() => {
      throw new Error("boom");
    });

    await store.dispatch(runBulk({ plan: planResume(store, entries, ["a"]) }));

    expect(store.getState().bulk.run?.finished).toBe(true);
    expect(lastToast(store)).toMatchObject({ severity: "error" });
    expect(lastToast(store)?.message).toContain("Internal error: boom");
    await store.dispatch(runBulk({ plan: planResume(store, entries, ["b"]) }));
    expect(resumeAgent).toHaveBeenCalledTimes(2);
  });

  it("an error escaping the runner fails the items still queued or running", async () => {
    const entries = [stopped("a"), stopped("b")];
    const store = testStore({ api: fakeApi({ listEntries: vi.fn(async () => listingOf(entries)) }) });
    vi.mocked(runBounded).mockImplementationOnce(async (_tasks, options) => {
      options.onStart?.("a");
      throw new Error("boom");
    });

    await store.dispatch(runBulk({ plan: planResume(store, entries, ["a", "b"]) }));

    const run = store.getState().bulk.run;
    expect(run?.finished).toBe(true);
    expect(run?.items.map((item) => [item.key, item.status, item.error?.message])).toEqual([
      ["a", "failed", "Internal error: boom"],
      ["b", "failed", "Internal error: boom"],
    ]);
    expect(lastToast(store)).toMatchObject({ severity: "error" });
    expect(lastToast(store)?.message).toContain("Internal error");
    expect(store.getState().selection.keys).toEqual(["a", "b"]);
  });

  it("run ids come from the store: each store starts at bulk-1", async () => {
    const entries = [stopped("a")];
    const api = (): ReturnType<typeof fakeApi> => fakeApi({ listEntries: vi.fn(async () => listingOf(entries)) });
    const first = testStore({ api: api() });
    const second = testStore({ api: api() });

    await first.dispatch(runBulk({ plan: planResume(first, entries, ["a"]) }));
    await first.dispatch(runBulk({ plan: planResume(first, entries, ["a"]) }));
    await second.dispatch(runBulk({ plan: planResume(second, entries, ["a"]) }));

    expect(first.getState().bulk.run?.id).toBe("bulk-2");
    expect(second.getState().bulk.run?.id).toBe("bulk-1");
  });

  it("a hand-built resume plan with no workspace id fails that item without calling the backend", async () => {
    const orphan = entry({ key: "x", workspaceId: null, name: "x", sessionId: "s-x", status: "stopped" });
    const plan: BulkPlan = { action: "resume", items: [{ entry: orphan, included: [], keepChildren: false, kept: [], dependsOn: [] }], skipped: [], covered: [], total: 1 };
    const resumeAgent = vi.fn(async (workspaceId: string) => ({ id: workspaceId, restored: true, state: "stopped" }));
    const store = testStore({ api: fakeApi({ resumeAgent, listEntries: vi.fn(async () => listingOf([orphan])) }) });

    await store.dispatch(runBulk({ plan }));

    expect(resumeAgent).not.toHaveBeenCalled();
    const item = store.getState().bulk.run?.items[0];
    expect(item?.status).toBe("failed");
    expect(item?.error?.message).toContain("no workspace");
  });

  describe("children in the run", () => {
    const family = (): Entry[] => [
      stopped("p"),
      entry({ key: "c", workspaceId: "c", name: "c", sessionId: "s-c", parentId: "p", status: "stopped", updatedAt: "2026-11-11T02:00:00Z" }),
      entry({ key: "u", workspaceId: "u", name: "u", sessionId: "s-u", parentId: "p", status: "stopped", updatedAt: "2026-11-11T01:00:00Z" }),
    ];

    it("remove passes keepChildren per item and removes the child before its parent", async () => {
      const entries = family();
      const api = fakeApi({ listEntries: vi.fn(async () => listingOf([])) });
      const store = testStore({ api, state: { agents: { ...testStore().getState().agents, entries } } });

      await store.dispatch(runBulk({ plan: planRemove(store, entries, ["p", "c"]) }));

      expect(vi.mocked(api.removeEntry).mock.calls).toEqual([
        ["c", "s-c", false, "local"],
        ["p", "s-p", true, "local"],
      ]);
      const items = store.getState().bulk.run?.items ?? [];
      expect(items.map((i) => [i.key, i.keepChildren, i.kept])).toEqual([
        ["c", false, []],
        ["p", true, ["u"]],
      ]);
    });

    it("a parent waits for its child even when three removes could run at once", async () => {
      const entries = family();
      const gate = deferred();
      const removeEntry = vi.fn(async (workspaceId: string | null) => {
        if (workspaceId === "c") {
          await gate.promise;
        }
      });
      const api = fakeApi({ removeEntry, listEntries: vi.fn(async () => listingOf([])) });
      const store = testStore({ api, state: { agents: { ...testStore().getState().agents, entries } } });

      const run = store.dispatch(runBulk({ plan: planRemove(store, entries, ["p", "c"]) }));
      await settle();
      expect(removeEntry.mock.calls.map((call) => call[0])).toEqual(["c"]);
      gate.resolve();
      await run;
      expect(removeEntry.mock.calls.map((call) => call[0])).toEqual(["c", "p"]);
    });

    it("a failed child does not stop its parent; the toast says the child is now a top-level agent", async () => {
      const entries = family();
      const removeEntry = vi.fn(async (workspaceId: string | null) => {
        if (workspaceId === "c") {
          throw new Error("busy");
        }
      });
      const api = fakeApi({ removeEntry, listEntries: vi.fn(async () => listingOf([])) });
      const store = testStore({ api, state: { agents: { ...testStore().getState().agents, entries } } });

      await store.dispatch(runBulk({ plan: planRemove(store, entries, ["p", "c"]) }));

      expect(removeEntry).toHaveBeenCalledWith("p", "s-p", true, "local");
      expect(lastToast(store)?.detail).toBe("c: busy\nc could not be removed and is now a top-level agent");
    });

    it("no top-level note for a failed grandchild that stays under an unselected middle agent", async () => {
      const entries = [
        stopped("p"),
        entry({ key: "m", workspaceId: "m", name: "m", sessionId: "s-m", parentId: "p", status: "stopped" }),
        entry({ key: "g", workspaceId: "g", name: "g", sessionId: "s-g", parentId: "m", status: "stopped" }),
      ];
      const removeEntry = vi.fn(async (workspaceId: string | null) => {
        if (workspaceId === "g") {
          throw new Error("busy");
        }
      });
      const api = fakeApi({ removeEntry, listEntries: vi.fn(async () => listingOf([])) });
      const store = testStore({ api, state: { agents: { ...testStore().getState().agents, entries } } });

      await store.dispatch(runBulk({ plan: planRemove(store, entries, ["p", "g"]) }));

      expect(lastToast(store)?.detail).toBe("g: busy");
    });

    it("no top-level note when the parent failed to be removed too", async () => {
      const entries = family();
      const removeEntry = vi.fn(async () => {
        throw new Error("busy");
      });
      const api = fakeApi({ removeEntry, listEntries: vi.fn(async () => listingOf(entries)) });
      const store = testStore({ api, state: { agents: { ...testStore().getState().agents, entries } } });

      await store.dispatch(runBulk({ plan: planRemove(store, entries, ["p", "c"]) }));

      expect(lastToast(store)?.detail).toBe("c: busy\np: busy");
    });

    it("resume runs the child first, continues past its failure and says so in the detail", async () => {
      const entries = family();
      const resumeAgent = vi.fn(async (workspaceId: string) => {
        if (workspaceId === "c") {
          throw new Error("no respawn");
        }
        return { id: workspaceId, restored: true, state: "stopped" };
      });
      const api = fakeApi({ resumeAgent, listEntries: vi.fn(async () => listingOf(entries)) });
      const store = testStore({ api, state: { agents: { ...testStore().getState().agents, entries } } });

      await store.dispatch(runBulk({ plan: planResume(store, entries, ["p", "c"]) }));

      expect(resumeAgent.mock.calls.map((call) => call[0])).toEqual(["c", "p"]);
      expect(lastToast(store)?.detail).toBe("c: no respawn\nc failed before its parent p was resumed");
    });

    it("no child line when the parent was not resumed either", async () => {
      const entries = family();
      const resumeAgent = vi.fn(async () => {
        throw new Error("no respawn");
      });
      const api = fakeApi({ resumeAgent, listEntries: vi.fn(async () => listingOf(entries)) });
      const store = testStore({ api, state: { agents: { ...testStore().getState().agents, entries } } });

      await store.dispatch(runBulk({ plan: planResume(store, entries, ["p", "c"]) }));

      expect(lastToast(store)?.detail).toBe("c: no respawn\np: no respawn");
    });

    it("Retry of a resume plans the failed keys children first again", async () => {
      const entries = family();
      const resumeAgent = vi.fn(async () => {
        throw new Error("no respawn");
      });
      const api = fakeApi({ resumeAgent, listEntries: vi.fn(async () => listingOf(entries)) });
      const store = testStore({ api, state: { agents: { ...testStore().getState().agents, entries } } });
      await store.dispatch(runBulk({ plan: planResume(store, entries, ["p", "c"]) }));
      resumeAgent.mockClear();

      store.dispatch(undoRetryBulk({ kind: "retryBulk", target: "bulk-1" }));
      await settle();

      expect(resumeAgent.mock.calls.map((call) => (call as unknown as [string])[0])).toEqual(["c", "p"]);
    });
  });
});
