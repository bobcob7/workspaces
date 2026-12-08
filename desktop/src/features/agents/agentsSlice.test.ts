import { lastNotice } from "../ui/uiSlice";
import { describe, expect, it, vi } from "vitest";
import type { Entry } from "../../api";
import { MAX_FOLLOW_UP_FETCHES } from "../../refetch";
import { entry, fakeApi, fakeHost, testStore, treeEntries } from "../../test/fixtures";
import { openTerminal } from "../terminals/terminalsSlice";
import { agentFocused, selected } from "../ui/uiSlice";
import {
  agentsReducer,
  createAgent,
  editorDir,
  fetchEntries,
  environmentFilterChanged,
  filtersCleared,
  hiddenShown,
  nodeToggled,
  openWorkspace,
  queryChanged,
  removeEntry,
  renameEntry,
  forgetRemovedSteps,
  setEntryHidden,
  stopAgent,
  statusFilterChanged,
  type AgentsState,
} from "./agentsSlice";

const repo = (path: string): Entry["repos"][number] => ({
  id: `github.com/bobcob7/${path}`,
  path,
  ref: "main",
  refKind: "branch",
});

const initial = (): AgentsState => agentsReducer(undefined, { type: "init" });

const withTree = (): AgentsState =>
  agentsReducer(initial(), fetchEntries.fulfilled({ entries: treeEntries(), warnings: [] }, "req"));

const withExpanded = (expanded: Readonly<Record<string, boolean>>): AgentsState => ({ ...initial(), expanded });

describe("agentsReducer", () => {
  it("stores the listing when a fetch succeeds", () => {
    const listing = { entries: [entry()], warnings: ["w"] };
    const state = agentsReducer(initial(), fetchEntries.fulfilled(listing, "req"));
    expect(state).toMatchObject({ entries: listing.entries, warnings: ["w"], loaded: true, loading: false });
  });

  it("keeps the last entries when a fetch fails", () => {
    const loaded = agentsReducer(initial(), fetchEntries.fulfilled({ entries: [entry()], warnings: [] }, "r1"));
    const error = { code: "ws_missing", message: "no ws" };
    const state = agentsReducer(loaded, fetchEntries.rejected(null, "r2", undefined, error));
    expect(state.entries).toHaveLength(1);
    expect(state.error).toEqual(error);
  });

  it("marks an entry busy while it is being stopped", () => {
    const e = entry();
    const state = agentsReducer(initial(), stopAgent.pending("req", e));
    expect(state.busy).toEqual([e.key]);
  });

  it("clears busy when removing finishes", () => {
    const e = entry();
    const busy = agentsReducer(initial(), removeEntry.pending("req", e));
    expect(agentsReducer(busy, removeEntry.fulfilled(undefined, "req", e)).busy).toEqual([]);
  });

  it("marks an entry busy while it is being renamed", () => {
    const e = entry();
    const busy = agentsReducer(initial(), renameEntry.pending("req", { entry: e, name: "x" }));
    expect(busy.busy).toEqual([e.key]);
    expect(agentsReducer(busy, renameEntry.fulfilled(undefined, "req", { entry: e, name: "x" })).busy).toEqual([]);
  });

  it("records a creation error", () => {
    const error = { code: "claude_untrusted", message: "not trusted" };
    const request = { name: "", specs: [], prompt: "", model: "", permissionMode: "", offline: false };
    const state = agentsReducer(initial(), createAgent.rejected(null, "req", request, error));
    expect(state.createError).toEqual(error);
  });
});

describe("thunks", () => {
  it("does not run two fetches at once", async () => {
    let running = 0;
    let most = 0;
    const listEntries = vi.fn(async () => {
      running += 1;
      most = Math.max(most, running);
      await Promise.resolve();
      running -= 1;
      return { entries: [], warnings: [] };
    });
    const store = testStore({ api: fakeApi({ listEntries }) });
    await Promise.all([store.dispatch(fetchEntries()), store.dispatch(fetchEntries())]);
    expect(most).toBe(1);
  });

  it("selects the new workspace after creating an agent", async () => {
    const store = testStore();
    await store.dispatch(createAgent({ name: "x", specs: [], prompt: "go", model: "", permissionMode: "", offline: false }));
    expect(store.getState().ui.selectedKey).toBe("new");
  });

  it("renames by workspace id and refreshes the list", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    await store.dispatch(renameEntry({ entry: entry({ workspaceId: "fix-login-d8efb24f" }), name: "Login fix" }));
    expect(api.renameWorkspace).toHaveBeenCalledWith("fix-login-d8efb24f", "Login fix", "local");
    expect(api.listEntries).toHaveBeenCalled();
    expect(lastNotice(store.getState())?.severity).toBe("success");
  });

  it("shows a failed rename as an error", async () => {
    const api = fakeApi({
      renameWorkspace: vi.fn(async () => {
        throw { code: "name_invalid", message: "a name can't be empty" };
      }),
    });
    const store = testStore({ api });
    await store.dispatch(renameEntry({ entry: entry(), name: " " }));
    expect(lastNotice(store.getState())).toMatchObject({ severity: "error", message: "a name can't be empty" });
  });

  it("removes by workspace id and session id", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    await store.dispatch(removeEntry(entry()));
    expect(api.removeEntry).toHaveBeenCalledWith("fix-login", "e8cdf5d8", false, "local");
  });

  it("removes keeping the workspaces it started", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    await store.dispatch(removeEntry({ ...entry(), keepChildren: true }));
    expect(api.removeEntry).toHaveBeenCalledWith("fix-login", "e8cdf5d8", true, "local");
  });

  it("closes the agent's terminal before removing it", async () => {
    const terminals = fakeHost();
    const store = testStore({ terminals });
    const spec = { kind: "attach", sessionId: "e8cdf5d8", cwd: "/w" } as const;
    await store.dispatch(openTerminal({ key: "attach:e8cdf5d8", title: "x", spec }));
    await store.dispatch(removeEntry(entry()));
    expect(terminals.close).toHaveBeenCalledWith("attach:e8cdf5d8");
  });

  it("deselects a removed entry", async () => {
    const store = testStore();
    store.dispatch(selected("fix-login"));
    await store.dispatch(removeEntry(entry()));
    expect(store.getState().ui.selectedKey).toBeNull();
  });

  it("stops a ws runner through the runner's workspace, and leaves Claude's stop alone", async () => {
    const runnerStop = vi.fn(async () => ({ id: "t1", session: "rn-1", stopped: true, warnings: [] }));
    const stopAgentApi = vi.fn(async () => undefined);
    const store = testStore({ api: fakeApi({ runnerStop, stopAgent: stopAgentApi }) });
    await store.dispatch(stopAgent(entry({ key: "t1", runner: "ws", workspaceId: "t1", sessionId: "rn-1", status: "working" })));
    expect(runnerStop).toHaveBeenCalledTimes(1);
    expect(runnerStop).toHaveBeenCalledWith("t1");
    expect(stopAgentApi).not.toHaveBeenCalled();
  });

  it("stops a claude-headless child through the daemon runner stop, and leaves Claude's stop alone", async () => {
    const runnerStop = vi.fn(async () => ({ id: "h1", session: "9f1c", stopped: true, warnings: [] }));
    const stopAgentApi = vi.fn(async () => undefined);
    const store = testStore({ api: fakeApi({ runnerStop, stopAgent: stopAgentApi }) });
    await store.dispatch(stopAgent(entry({ key: "h1", runner: "claude-headless", workspaceId: "h1", sessionId: "9f1c", status: "working" })));
    expect(runnerStop).toHaveBeenCalledWith("h1");
    expect(stopAgentApi).not.toHaveBeenCalled();
  });

  it("says so, and rejects, when a daemon runner has no workspace to stop through", async () => {
    const runnerStop = vi.fn(async () => ({ id: "h1", session: "9f1c", stopped: true, warnings: [] }));
    const store = testStore({ api: fakeApi({ runnerStop }) });
    const result = await store.dispatch(stopAgent(entry({ key: "h1", name: "h1", runner: "claude-headless", workspaceId: null, sessionId: "9f1c", status: "working" })));
    expect(result.meta.requestStatus).toBe("rejected");
    expect(runnerStop).not.toHaveBeenCalled();
    expect(lastNotice(store.getState())).toEqual({ severity: "error", message: "h1 has no local workspace to stop it through" });
  });

  it("never calls runner_stop or Claude's stop for a remote claude-headless child", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    await store.dispatch(
      stopAgent(entry({ runner: "claude-headless", environment: "linux-server", workspaceId: "h1", sessionId: "9f1c", status: "working" })),
    );
    expect(api.runnerStop).not.toHaveBeenCalled();
    expect(api.stopAgent).not.toHaveBeenCalled();
  });

  it.each(["ws", "claude-headless"] as const)("rejects a remote %s runner with the environment in the message", async (runner) => {
    const api = fakeApi();
    const store = testStore({ api });
    const result = await store.dispatch(
      stopAgent(entry({ name: "r1", runner, environment: "linux-server", workspaceId: "r1", sessionId: "9f1c", status: "working" })),
    );
    expect(result.meta.requestStatus).toBe("rejected");
    expect(api.runnerStop).not.toHaveBeenCalled();
    expect(lastNotice(store.getState())).toEqual({
      severity: "error",
      message: "r1 has no local workspace to stop it through (it runs on linux-server)",
    });
  });

  it("never calls runner_stop for a remote ws runner", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    await store.dispatch(
      stopAgent(entry({ runner: "ws", environment: "linux-server", workspaceId: "t1", sessionId: "rn-1", status: "working" })),
    );
    expect(api.runnerStop).not.toHaveBeenCalled();
    expect(api.stopAgent).not.toHaveBeenCalled();
  });

  it("stops a claude agent on its own environment", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    await store.dispatch(stopAgent(entry({ environment: "linux-server" })));
    expect(api.stopAgent).toHaveBeenCalledWith("e8cdf5d8", "fix-login", "linux-server");
  });

  it("stops a local agent on local", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    await store.dispatch(stopAgent(entry()));
    expect(api.stopAgent).toHaveBeenCalledWith("e8cdf5d8", "fix-login", "local");
  });

  it("removes on the entry's environment", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    await store.dispatch(removeEntry(entry({ environment: "linux-server" })));
    expect(api.removeEntry).toHaveBeenCalledWith("fix-login", "e8cdf5d8", false, "linux-server");
  });

  it("renames on the entry's environment", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    await store.dispatch(renameEntry({ entry: entry({ environment: "linux-server" }), name: "Login fix" }));
    expect(api.renameWorkspace).toHaveBeenCalledWith("fix-login", "Login fix", "linux-server");
  });

  it("hides and unhides on the entry's environment", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    await store.dispatch(setEntryHidden({ entry: entry({ environment: "linux-server" }), hidden: true }));
    expect(api.setWorkspaceHidden).toHaveBeenCalledWith("fix-login", true, "linux-server");
    await store.dispatch(setEntryHidden({ entry: entry(), hidden: false }));
    expect(api.setWorkspaceHidden).toHaveBeenLastCalledWith("fix-login", false, "local");
  });

  it("forgets removed steps on the entry's environment, announces them and refetches", async () => {
    const api = fakeApi({ resetProgress: vi.fn(async (id: string) => ({ id, reset: { own: false, forgotten: 4 } })) });
    const store = testStore({ api });
    const withRemoved = entry({ workspaceId: "fix-login", environment: "linux-server", rollup: { total: 16, done: 7, fraction: 7 / 16, retained: 4 } });
    await store.dispatch(forgetRemovedSteps({ entry: withRemoved }));
    expect(api.resetProgress).toHaveBeenCalledWith("fix-login", "linux-server");
    expect(api.listEntries).toHaveBeenCalled();
    expect(lastNotice(store.getState())).toEqual({ severity: "success", message: "Forgot 4 steps from removed agents" });
  });

  it("announces the count the API forgot, not the one the listing showed", async () => {
    const api = fakeApi({ resetProgress: vi.fn(async (id: string) => ({ id, reset: { own: false, forgotten: 2 } })) });
    const store = testStore({ api });
    await store.dispatch(forgetRemovedSteps({ entry: entry({ rollup: { total: 16, done: 7, fraction: 7 / 16, retained: 4 } }) }));
    expect(lastNotice(store.getState())).toEqual({ severity: "success", message: "Forgot 2 steps from removed agents" });
  });

  it("says step, not steps, for one forgotten step", async () => {
    const api = fakeApi({ resetProgress: vi.fn(async (id: string) => ({ id, reset: { own: false, forgotten: 1 } })) });
    const store = testStore({ api });
    await store.dispatch(forgetRemovedSteps({ entry: entry({ rollup: { total: 4, done: 1, fraction: 0.25, retained: 1 } }) }));
    expect(lastNotice(store.getState())).toEqual({ severity: "success", message: "Forgot 1 step from removed agents" });
  });

  it("says nothing was forgotten when the API forgot nothing", async () => {
    const store = testStore({ api: fakeApi() });
    await store.dispatch(forgetRemovedSteps({ entry: entry({ rollup: { total: 4, done: 1, fraction: 0.25, retained: 1 } }) }));
    expect(lastNotice(store.getState())).toEqual({ severity: "success", message: "No steps from removed agents to forget" });
  });

  it("tells the user when the entry has no workspace to forget steps for", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    await store.dispatch(forgetRemovedSteps({ entry: entry({ workspaceId: null }) }));
    expect(api.resetProgress).not.toHaveBeenCalled();
    expect(lastNotice(store.getState())).toEqual({ severity: "info", message: "This agent has no workspace to forget steps for" });
  });

  it("shows a failed forget as an error notice", async () => {
    const api = fakeApi({ resetProgress: vi.fn(async () => Promise.reject({ code: "local_only", message: "boom" })) });
    const store = testStore({ api });
    await store.dispatch(forgetRemovedSteps({ entry: entry({ rollup: { total: 4, done: 1, fraction: 0.25, retained: 1 } }) }));
    expect(lastNotice(store.getState())).toEqual({ severity: "error", message: "boom" });
    expect(api.listEntries).toHaveBeenCalled();
  });

  it("shows a failed stop as an error notice", async () => {
    const api = fakeApi({ stopAgent: vi.fn(async () => Promise.reject({ code: "claude_failed", message: "boom" })) });
    const store = testStore({ api });
    await store.dispatch(stopAgent(entry()));
    expect(lastNotice(store.getState())).toEqual({ severity: "error", message: "boom" });
  });
});

describe("editorDir", () => {
  it("opens the workspace when it has no repos", () => {
    expect(editorDir(entry({ path: "/w/fix-login", repos: [] }))).toBe("/w/fix-login");
  });

  it("opens the only repo when the workspace has one", () => {
    expect(editorDir(entry({ path: "/w/fix-login", repos: [repo("buff-bear")] }))).toBe("/w/fix-login/buff-bear");
  });

  it("opens the workspace when its one repo is at the root", () => {
    expect(editorDir(entry({ path: "/w/fix-login", repos: [repo(".")] }))).toBe("/w/fix-login");
  });

  it("opens the workspace when it has several repos", () => {
    expect(editorDir(entry({ path: "/w/fix-login", repos: [repo("buff-bear"), repo("api")] }))).toBe("/w/fix-login");
  });
});

describe("openWorkspace", () => {
  it("passes the workspace path and repo paths", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    await store.dispatch(openWorkspace({ entry: entry({ repos: [repo("buff-bear"), repo("api")] }), with: "editor" }));
    expect(api.workspaceOpen).toHaveBeenCalledWith("editor", "/w/fix-login", ["buff-bear", "api"]);
  });

  it("never opens the files of a remote workspace", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    await store.dispatch(openWorkspace({ entry: entry({ environment: "linux-server" }), with: "editor" }));
    expect(api.workspaceOpen).not.toHaveBeenCalled();
  });

  it("shows a failure as an error notice", async () => {
    const api = fakeApi({
      workspaceOpen: vi.fn(async () => Promise.reject({ code: "open_program_missing", message: "`code` isn't on the app's PATH." })),
    });
    const store = testStore({ api });
    await store.dispatch(openWorkspace({ entry: entry(), with: "editor" }));
    expect(lastNotice(store.getState())).toEqual({
      severity: "error",
      message: "Couldn't open fix-login: `code` isn't on the app's PATH.",
    });
  });
});

describe("tree state", () => {
  it("starts with nothing expanded, an empty query and every status", () => {
    expect(initial()).toMatchObject({ expanded: {}, query: "", statusFilter: "all", showHidden: false });
  });

  it("keeps the last open or closed choice for a node", () => {
    const opened = agentsReducer(initial(), nodeToggled({ key: "orch", open: true }));
    const closed = agentsReducer(opened, nodeToggled({ key: "orch", open: false }));
    expect(closed.expanded).toEqual({ orch: false });
  });

  it("opens the ancestors of a selected entry, even one the user closed", () => {
    const state = agentsReducer({ ...withTree(), expanded: { orch: false } }, selected("t1r"));
    expect(state.expanded).toEqual({ t1: true, orch: true });
  });

  it("opens the ancestors of a focused entry", () => {
    const state = agentsReducer(withTree(), agentFocused("hidkid"));
    expect(state.expanded.hid).toBe(true);
  });

  it("leaves the expanded choices alone when the selection is cleared", () => {
    const state = agentsReducer(withExpanded({ orch: false }), selected(null));
    expect(state.expanded).toEqual({ orch: false });
  });

  it("leaves the expanded choices alone when a root is selected", () => {
    const state = agentsReducer(withExpanded({ orch: false }), selected("solo"));
    expect(state.expanded).toEqual({ orch: false });
  });

  it("sets the query and drops the nodes the user closed", () => {
    const state = agentsReducer(withExpanded({ a: true, b: false }), queryChanged("x"));
    expect(state).toMatchObject({ query: "x", expanded: { a: true } });
  });

  it("sets the status filter and drops the nodes the user closed", () => {
    const state = agentsReducer(withExpanded({ a: true, b: false }), statusFilterChanged("done"));
    expect(state).toMatchObject({ statusFilter: "done", expanded: { a: true } });
  });

  it("clears the query and status filter but keeps Show hidden", () => {
    const shown = agentsReducer(
      { ...withExpanded({ a: true, b: false }), query: "x", statusFilter: "done", environmentFilter: "linux-server" },
      hiddenShown(true),
    );
    const state = agentsReducer(shown, filtersCleared());
    expect(state).toMatchObject({
      query: "",
      statusFilter: "all",
      environmentFilter: null,
      expanded: { a: true },
      showHidden: true,
    });
  });

  it("sets and clears the environment filter, dropping closed choices", () => {
    const closed = agentsReducer(withTree(), nodeToggled({ key: "t1", open: false }));
    const chosen = agentsReducer(closed, environmentFilterChanged("linux-server"));
    expect(chosen.environmentFilter).toBe("linux-server");
    expect(chosen.expanded).toEqual({});
    expect(agentsReducer(chosen, environmentFilterChanged(null)).environmentFilter).toBeNull();
  });

  it("shows every environment at first", () => {
    expect(agentsReducer(undefined, { type: "init" }).environmentFilter).toBeNull();
  });

  it("drops the expanded choice of an entry that is no longer listed", () => {
    const withT1 = agentsReducer(withTree(), nodeToggled({ key: "t1", open: true }));
    const without = agentsReducer(
      withT1,
      fetchEntries.fulfilled({ entries: treeEntries().filter((e) => e.key !== "t1"), warnings: [] }, "req"),
    );
    expect(without.expanded).toEqual({});
  });
});

describe("fetchEntries while a fetch is in flight", () => {
  const listing = (...keys: string[]): { entries: Entry[]; warnings: string[] } => ({
    entries: keys.map((key) => entry({ key, name: key })),
    warnings: [],
  });

  it("fetches again once the one in flight is done, so a change made meanwhile shows", async () => {
    let release: (value: ReturnType<typeof listing>) => void = () => undefined;
    const listEntries = vi
      .fn<() => Promise<ReturnType<typeof listing>>>()
      .mockImplementationOnce(() => new Promise((resolve) => (release = resolve)))
      .mockResolvedValue(listing("after"));
    const store = testStore({ api: fakeApi({ listEntries }) });
    const poll = store.dispatch(fetchEntries());
    await store.dispatch(fetchEntries());
    release(listing("before"));
    await poll;
    expect(listEntries).toHaveBeenCalledTimes(2);
    expect(store.getState().agents.entries.map((e) => e.key)).toEqual(["after"]);
    expect(store.getState().agents.loading).toBe(false);
  });

  it("fetches once more however many fetches were skipped", async () => {
    let release: (value: ReturnType<typeof listing>) => void = () => undefined;
    const listEntries = vi
      .fn<() => Promise<ReturnType<typeof listing>>>()
      .mockImplementationOnce(() => new Promise((resolve) => (release = resolve)))
      .mockResolvedValue(listing("after"));
    const store = testStore({ api: fakeApi({ listEntries }) });
    const poll = store.dispatch(fetchEntries());
    await store.dispatch(fetchEntries());
    await store.dispatch(fetchEntries());
    release(listing("before"));
    await poll;
    expect(listEntries).toHaveBeenCalledTimes(2);
  });

  it("stops after a bounded number of follow-ups when fetches keep being skipped", async () => {
    vi.useFakeTimers();
    try {
      const listEntries = vi.fn(async () => listing("a"));
      const store = testStore({ api: fakeApi({ listEntries }) });
      listEntries.mockImplementation(async () => {
        if (listEntries.mock.calls.length <= 1 + MAX_FOLLOW_UP_FETCHES) {
          await store.dispatch(fetchEntries());
        }
        return listing("a");
      });
      await store.dispatch(fetchEntries());
      expect(listEntries).toHaveBeenCalledTimes(1 + MAX_FOLLOW_UP_FETCHES);
      expect(store.getState().agents.loading).toBe(false);
    } finally {
      vi.useRealTimers();
    }
  });

  it("keeps the refresh queued at the cap and fetches once more on the next tick", async () => {
    vi.useFakeTimers();
    try {
      const listEntries = vi.fn(async () => listing("a"));
      const store = testStore({ api: fakeApi({ listEntries }) });
      listEntries.mockImplementation(async () => {
        if (listEntries.mock.calls.length <= 1 + MAX_FOLLOW_UP_FETCHES) {
          await store.dispatch(fetchEntries());
        }
        return listing("a");
      });
      await store.dispatch(fetchEntries());
      expect(listEntries).toHaveBeenCalledTimes(1 + MAX_FOLLOW_UP_FETCHES);
      expect(store.getState().agents.refreshQueued).toBe(true);
      await vi.advanceTimersByTimeAsync(0);
      expect(listEntries).toHaveBeenCalledTimes(2 + MAX_FOLLOW_UP_FETCHES);
      expect(store.getState().agents.refreshQueued).toBe(false);
      expect(store.getState().agents.loading).toBe(false);
      await vi.advanceTimersByTimeAsync(10);
      expect(listEntries).toHaveBeenCalledTimes(2 + MAX_FOLLOW_UP_FETCHES);
    } finally {
      vi.useRealTimers();
    }
  });

  it("fails the fetch when the follow-up rejects", async () => {
    let release: (value: ReturnType<typeof listing>) => void = () => undefined;
    const listEntries = vi
      .fn<() => Promise<ReturnType<typeof listing>>>()
      .mockImplementationOnce(() => new Promise((resolve) => (release = resolve)))
      .mockRejectedValue(new Error("boom"));
    const store = testStore({ api: fakeApi({ listEntries }) });
    const poll = store.dispatch(fetchEntries());
    await store.dispatch(fetchEntries());
    release(listing("before"));
    await poll;
    expect(listEntries).toHaveBeenCalledTimes(2);
    expect(store.getState().agents.loading).toBe(false);
    expect(store.getState().agents.error).not.toBeNull();
  });

  it("fails the fetch without a follow-up when the first fetch fails while one is queued", async () => {
    let fail: (error: Error) => void = () => undefined;
    const listEntries = vi
      .fn<() => Promise<ReturnType<typeof listing>>>()
      .mockImplementationOnce(() => new Promise((_resolve, reject) => (fail = reject)))
      .mockResolvedValue(listing("after"));
    const store = testStore({ api: fakeApi({ listEntries }) });
    const poll = store.dispatch(fetchEntries());
    await store.dispatch(fetchEntries());
    expect(store.getState().agents.refreshQueued).toBe(true);
    fail(new Error("boom"));
    await poll;
    expect(listEntries).toHaveBeenCalledTimes(1);
    expect(store.getState().agents.loading).toBe(false);
    expect(store.getState().agents.error).not.toBeNull();
    expect(store.getState().agents.refreshQueued).toBe(false);
  });

  it("does not fetch again when nothing was skipped", async () => {
    const listEntries = vi.fn(async () => listing("a"));
    const store = testStore({ api: fakeApi({ listEntries }) });
    await store.dispatch(fetchEntries());
    expect(listEntries).toHaveBeenCalledTimes(1);
  });
});

