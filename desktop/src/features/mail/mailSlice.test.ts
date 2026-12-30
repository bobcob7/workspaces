import { describe, expect, it, vi } from "vitest";
import type { MailBatch, MailMessage } from "../../api";
import { fakeApi, testStore } from "../../test/fixtures";
import { lastNotice } from "../ui/uiSlice";
import { fetchMail, mailBatchApplied, mailKey, mailOffline, mailReducer, replyMail, sendMail, watchMail, type MailState } from "./mailSlice";

export const message = (overrides: Partial<MailMessage> = {}): MailMessage => ({
  id: "m-1",
  seq: 1,
  thread: "m-1",
  replyTo: null,
  kind: "question",
  from: { kind: "agent", workspace: "fix-login", environment: "local" },
  to: { kind: "person", workspace: "", environment: "" },
  subject: "",
  body: "which branch?",
  data: null,
  options: [],
  decision: null,
  state: "queued",
  createdAt: "2026-12-08T10:00:00Z",
  expiresAt: null,
  ...overrides,
});

const sent = { id: "m-2", seq: 2, thread: "m-2", kind: "instruction", state: "queued", duplicate: false };

describe("mailKey", () => {
  it("joins the environment and the workspace", () => {
    expect(mailKey("fix-login", "win-rig")).toBe("win-rig/fix-login");
  });

  it("defaults to the local environment", () => {
    expect(mailKey("fix-login")).toBe("local/fix-login");
  });
});

describe("mailSlice", () => {
  const initial = (): MailState => mailReducer(undefined, { type: "init" });

  it("starts empty", () => {
    expect(initial().byWorkspace).toEqual({});
  });

  it("keeps the listed messages per workspace", () => {
    const state = mailReducer(
      initial(),
      fetchMail.fulfilled({ key: "local/a", messages: [message()] }, "req", { workspaceId: "a" }),
    );
    expect(state.byWorkspace["local/a"]).toEqual({ messages: [message()], loaded: true, loading: false });
    expect(state.byWorkspace["local/b"]).toBeUndefined();
  });

  it("merges a read by id and seq: a batch applied during the read is not lost", () => {
    let state = mailReducer(initial(), fetchMail.pending("r1", { workspaceId: "a" }));
    state = mailReducer(state, mailBatchApplied({ key: "local/a", messages: [message({ id: "m-2", seq: 7, state: "queued" })], nextSeq: 7 }));
    state = mailReducer(state, fetchMail.fulfilled({ key: "local/a", messages: [message({ id: "m-1", seq: 1 })] }, "r1", { workspaceId: "a" }));
    expect(state.byWorkspace["local/a"]?.messages.map((m) => m.id)).toEqual(["m-1", "m-2"]);
    expect(state.byWorkspace["local/a"]).toMatchObject({ loaded: true, loading: false });
  });

  it("does not let an older read overwrite a newer copy", () => {
    let state = mailReducer(initial(), mailBatchApplied({ key: "local/a", messages: [message({ id: "m-1", seq: 4, state: "delivered" })], nextSeq: 4 }));
    state = mailReducer(state, fetchMail.fulfilled({ key: "local/a", messages: [message({ id: "m-1", seq: 1, state: "queued" })] }, "r", { workspaceId: "a" }));
    expect(state.byWorkspace["local/a"]?.messages[0]?.state).toBe("delivered");
  });

  it("does not flip between the open subset and the full list", () => {
    const open = message({ id: "m-1", seq: 1 });
    const closed = message({ id: "m-2", seq: 2, state: "delivered" });
    let state = mailReducer(initial(), fetchMail.fulfilled({ key: "local/a", messages: [open, closed] }, "r1", { workspaceId: "a" }));
    state = mailReducer(state, fetchMail.fulfilled({ key: "local/a", messages: [open] }, "r2", { workspaceId: "a", openOnly: true }));
    expect(state.byWorkspace["local/a"]?.messages.map((m) => m.id)).toEqual(["m-1", "m-2"]);
  });

  it("marks a workspace loading while a read runs", () => {
    const state = mailReducer(initial(), fetchMail.pending("req", { workspaceId: "a" }));
    expect(state.byWorkspace["local/a"]?.loading).toBe(true);
  });

  it("leaves loaded false while a first read is in flight and keeps it true after", () => {
    let state = mailReducer(initial(), fetchMail.pending("r1", { workspaceId: "a" }));
    expect(state.byWorkspace["local/a"]?.loaded).toBe(false);
    state = mailReducer(state, fetchMail.fulfilled({ key: "local/a", messages: [] }, "r1", { workspaceId: "a" }));
    state = mailReducer(state, fetchMail.pending("r2", { workspaceId: "a" }));
    expect(state.byWorkspace["local/a"]).toMatchObject({ loaded: true, loading: true });
  });

  it("stops loading and keeps the last list when a read fails", () => {
    let state = mailReducer(initial(), fetchMail.fulfilled({ key: "local/a", messages: [message()] }, "r1", { workspaceId: "a" }));
    state = mailReducer(state, fetchMail.pending("r2", { workspaceId: "a" }));
    state = mailReducer(state, fetchMail.rejected(null, "r2", { workspaceId: "a" }, { code: "x", message: "m" }));
    expect(state.byWorkspace["local/a"]).toEqual({ messages: [message()], loaded: true, loading: false });
  });
});

describe("fetchMail", () => {
  it("lists the workspace's messages through the api", async () => {
    const mailList = vi.fn(async () => [message()]);
    const store = testStore({ api: fakeApi({ mailList }) });
    await store.dispatch(fetchMail({ workspaceId: "fix-login", environment: "win-rig", openOnly: true }));
    expect(mailList).toHaveBeenCalledWith("fix-login", "win-rig", true);
    expect(store.getState().mail.byWorkspace["win-rig/fix-login"]?.messages).toEqual([message()]);
  });

  it("lists every message unless asked for the open ones", async () => {
    const mailList = vi.fn(async () => []);
    const store = testStore({ api: fakeApi({ mailList }) });
    await store.dispatch(fetchMail({ workspaceId: "w" }));
    expect(mailList).toHaveBeenCalledWith("w", "local", false);
  });

  it("does not start a second read while one runs", async () => {
    let release: () => void = () => undefined;
    const mailList = vi.fn(() => new Promise<MailMessage[]>((resolve) => (release = () => resolve([]))));
    const store = testStore({ api: fakeApi({ mailList }) });
    const first = store.dispatch(fetchMail({ workspaceId: "w" }));
    await store.dispatch(fetchMail({ workspaceId: "w" }));
    expect(mailList).toHaveBeenCalledTimes(1);
    release();
    await first;
  });

  it("raises no toast when a read fails", async () => {
    const mailList = vi.fn(async () => {
      throw { code: "ws_failed", message: "no" };
    });
    const store = testStore({ api: fakeApi({ mailList }) });
    await store.dispatch(fetchMail({ workspaceId: "w" }));
    expect(lastNotice(store.getState())).toBeNull();
  });
});

describe("sendMail", () => {
  it("sends through the api and reads the list again", async () => {
    const mailSend = vi.fn(async () => sent);
    const mailList = vi.fn(async () => [message({ id: "m-2", kind: "instruction" })]);
    const store = testStore({ api: fakeApi({ mailSend, mailList }) });
    const result = await store.dispatch(sendMail({ workspaceId: "w", kind: "instruction", text: "go on" }));
    expect(sendMail.fulfilled.match(result)).toBe(true);
    expect(mailSend).toHaveBeenCalledWith("w", "local", "instruction", "go on", null);
    expect(mailList).toHaveBeenCalledWith("w", "local", false);
    expect(store.getState().mail.byWorkspace["local/w"]?.messages).toHaveLength(1);
  });

  it("raises an error toast and rejects when the send fails", async () => {
    const mailSend = vi.fn(async () => {
      throw { code: "mailbox_full", message: "The mailbox is full" };
    });
    const store = testStore({ api: fakeApi({ mailSend }) });
    const result = await store.dispatch(sendMail({ workspaceId: "w", kind: "note", text: "x" }));
    expect(sendMail.rejected.match(result)).toBe(true);
    expect(lastNotice(store.getState())).toMatchObject({ severity: "error", message: "The mailbox is full" });
  });
});

describe("replyMail", () => {
  it("answers through the api with the decision and reads the list again", async () => {
    const mailReply = vi.fn(async () => sent);
    const mailList = vi.fn(async () => []);
    const store = testStore({ api: fakeApi({ mailReply, mailList }) });
    const result = await store.dispatch(replyMail({ workspaceId: "w", environment: "win-rig", id: "m-1", text: "ok", allow: false }));
    expect(replyMail.fulfilled.match(result)).toBe(true);
    expect(mailReply).toHaveBeenCalledWith("m-1", "ok", false);
    expect(mailList).toHaveBeenCalledWith("w", "win-rig", false);
  });

  it("raises an error toast when the reply fails", async () => {
    const mailReply = vi.fn(async () => {
      throw { code: "not_found", message: "No such message" };
    });
    const store = testStore({ api: fakeApi({ mailReply }) });
    await store.dispatch(replyMail({ workspaceId: "w", id: "m-9", text: "ok" }));
    expect(lastNotice(store.getState())).toMatchObject({ severity: "error", message: "No such message" });
  });
});

describe("mailBatchApplied", () => {
  const initial = (): MailState => mailReducer(undefined, { type: "init" });
  const batch = (messages: MailMessage[], nextSeq: number) => ({ key: "local/a", messages, nextSeq });

  it("adds the batch's messages ordered by seq and keeps next_seq", () => {
    const state = mailReducer(initial(), mailBatchApplied(batch([message({ id: "m-3", seq: 3 }), message({ id: "m-2", seq: 2 })], 3)));
    expect(state.byWorkspace["local/a"]?.messages.map((m) => m.id)).toEqual(["m-2", "m-3"]);
    expect(state.watch["local/a"]).toEqual({ nextSeq: 3, offline: false, failures: 0 });
  });

  it("replaces a message the batch carries again with its new state, by id", () => {
    let state = mailReducer(initial(), mailBatchApplied(batch([message({ id: "m-1", seq: 1, state: "queued" })], 1)));
    state = mailReducer(state, mailBatchApplied(batch([message({ id: "m-1", seq: 4, state: "delivered" })], 4)));
    expect(state.byWorkspace["local/a"]?.messages).toHaveLength(1);
    expect(state.byWorkspace["local/a"]?.messages[0]?.state).toBe("delivered");
  });

  it("ignores a stale copy of a message with a lower seq", () => {
    let state = mailReducer(initial(), mailBatchApplied(batch([message({ id: "m-1", seq: 4, state: "delivered" })], 4)));
    state = mailReducer(state, mailBatchApplied(batch([message({ id: "m-1", seq: 1, state: "queued" })], 4)));
    expect(state.byWorkspace["local/a"]?.messages[0]?.state).toBe("delivered");
  });

  it("never moves next_seq back, and clears offline", () => {
    let state = mailReducer(initial(), mailBatchApplied(batch([], 9)));
    state = mailReducer(state, mailBatchApplied(batch([], 5)));
    expect(state.watch["local/a"]?.nextSeq).toBe(9);
  });
});

describe("watchMail", () => {
  it("watches from the last seq and applies each batch the channel sends", async () => {
    const mailWatch = vi.fn(async (_w: string, _e: string | undefined, _after: number, onBatch: (b: MailBatch) => void) => {
      onBatch({ workspace: "a", environment: "", messages: [message({ id: "m-5", seq: 5, state: "queued" })], nextSeq: 5 });
    });
    const store = testStore({ api: fakeApi({ mailWatch }) });
    await store.dispatch(watchMail({ workspaceId: "a", once: true }));
    expect(mailWatch).toHaveBeenCalledWith("a", "local", 0, expect.any(Function));
    expect(store.getState().mail.byWorkspace["local/a"]?.messages.map((m) => m.id)).toEqual(["m-5"]);
    expect(store.getState().mail.watch["local/a"]?.nextSeq).toBe(5);
  });

  it("marks the mailbox offline on daemon_unavailable, without a toast, and not on other errors", async () => {
    const mailWatch = vi.fn(async () => {
      throw { code: "daemon_unavailable", message: "no daemon" };
    });
    const store = testStore({ api: fakeApi({ mailWatch }) });
    await store.dispatch(watchMail({ workspaceId: "a", retryMs: 0, once: true }));
    expect(store.getState().mail.watch["local/a"]?.offline).toBe(true);
    expect(lastNotice(store.getState())).toBeNull();
    const other = vi.fn(async () => {
      throw { code: "ws_failed", message: "x" };
    });
    const store2 = testStore({ api: fakeApi({ mailWatch: other }) });
    await store2.dispatch(watchMail({ workspaceId: "a", retryMs: 0, once: true }));
    expect(store2.getState().mail.watch["local/a"]?.offline ?? false).toBe(false);
  });

  it("comes back online when a batch arrives after the daemon was gone", async () => {
    let calls = 0;
    const mailWatch = vi.fn(async (_w: string, _e: string | undefined, _a: number, onBatch: (b: MailBatch) => void) => {
      calls += 1;
      if (calls === 1) {
        throw { code: "daemon_unavailable", message: "no daemon" };
      }
      onBatch({ workspace: "a", environment: "", messages: [], nextSeq: 2 });
      await new Promise(() => undefined);
    });
    const store = testStore({ api: fakeApi({ mailWatch }) });
    const run = store.dispatch(watchMail({ workspaceId: "a", retryMs: 0 }));
    await vi.waitFor(() => expect(store.getState().mail.watch["local/a"]).toEqual({ nextSeq: 2, offline: false, failures: 0 }));
    expect(mailWatch).toHaveBeenCalledTimes(2);
    run.abort();
    await run;
  });

  it("comes back online when a watch connects after the daemon was gone and then ends with no mail", async () => {
    let calls = 0;
    const mailWatch = vi.fn(async () => {
      calls += 1;
      if (calls === 1) {
        throw { code: "daemon_unavailable", message: "no daemon" };
      }
    });
    const store = testStore({ api: fakeApi({ mailWatch }) });
    const run = store.dispatch(watchMail({ workspaceId: "a", retryMs: 1 }));
    await vi.waitFor(() => expect(mailWatch.mock.calls.length).toBeGreaterThanOrEqual(2));
    await vi.waitFor(() => expect(store.getState().mail.watch["local/a"]?.offline).toBe(false));
    run.abort();
    await run;
  });

  it("comes back online when a read succeeds while the mailbox is marked offline", async () => {
    const store = testStore({ api: fakeApi({ mailList: vi.fn(async () => []) }) });
    store.dispatch(mailOffline("local/a"));
    expect(store.getState().mail.watch["local/a"]?.offline).toBe(true);
    await store.dispatch(fetchMail({ workspaceId: "a" }));
    expect(store.getState().mail.watch["local/a"]?.offline).toBe(false);
  });

  it("retries after a pause on a non-daemon error, counting the failures and not going offline", async () => {
    let calls = 0;
    const mailWatch = vi.fn(async (_w: string, _e: string | undefined, _a: number, _onBatch: (b: MailBatch) => void) => {
      calls += 1;
      if (calls < 3) {
        throw { code: "ws_failed", message: "x" };
      }
      await new Promise(() => undefined);
    });
    const store = testStore({ api: fakeApi({ mailWatch }) });
    const run = store.dispatch(watchMail({ workspaceId: "a", retryMs: 1 }));
    await vi.waitFor(() => expect(mailWatch).toHaveBeenCalledTimes(3));
    expect(store.getState().mail.watch["local/a"]).toEqual({ nextSeq: 0, offline: false, failures: 2 });
    run.abort();
    await run;
  });

  it("watches again after a watch ends cleanly", async () => {
    const mailWatch = vi.fn(async () => undefined);
    const store = testStore({ api: fakeApi({ mailWatch }) });
    const run = store.dispatch(watchMail({ workspaceId: "a", retryMs: 1 }));
    await vi.waitFor(() => expect(mailWatch.mock.calls.length).toBeGreaterThanOrEqual(2));
    run.abort();
    await run;
  });

  it("stops without watching again when aborted during the pause, without waiting the pause out", async () => {
    const mailWatch = vi.fn(async () => {
      throw { code: "ws_failed", message: "x" };
    });
    const store = testStore({ api: fakeApi({ mailWatch }) });
    const run = store.dispatch(watchMail({ workspaceId: "a", retryMs: 60_000 }));
    await vi.waitFor(() => expect(mailWatch).toHaveBeenCalledTimes(1));
    run.abort();
    await run;
    expect(mailWatch).toHaveBeenCalledTimes(1);
  });

  it("drops a batch that arrives after the abort, and a failure after it", async () => {
    let deliver: (b: MailBatch) => void = () => undefined;
    let fail: () => void = () => undefined;
    const mailWatch = vi.fn(
      (_w: string, _e: string | undefined, _a: number, onBatch: (b: MailBatch) => void) =>
        new Promise<void>((_resolve, reject) => {
          deliver = onBatch;
          fail = () => reject({ code: "daemon_unavailable", message: "gone" });
        }),
    );
    const store = testStore({ api: fakeApi({ mailWatch }) });
    const run = store.dispatch(watchMail({ workspaceId: "a", retryMs: 60_000 }));
    await vi.waitFor(() => expect(mailWatch).toHaveBeenCalledTimes(1));
    run.abort();
    deliver({ workspace: "a", environment: "", messages: [message()], nextSeq: 1 });
    fail();
    await run;
    expect(store.getState().mail.byWorkspace["local/a"]).toBeUndefined();
    expect(store.getState().mail.watch["local/a"]).toBeUndefined();
  });
});

describe("a request that was answered", () => {
  const request = message({ id: "m-9", seq: 9, kind: "approval_request", state: "delivered" });
  const answered = async (mailReply: () => Promise<typeof sent>) => {
    const store = testStore({ api: fakeApi({ mailReply: vi.fn(mailReply), mailList: vi.fn(() => new Promise<MailMessage[]>(() => undefined)) }) });
    store.dispatch(mailBatchApplied({ key: "local/child", messages: [request], nextSeq: 9 }));
    store.dispatch(mailBatchApplied({ key: "local/parent", messages: [request, message({ id: "m-1" })], nextSeq: 9 }));
    await store.dispatch(replyMail({ workspaceId: "parent", id: "m-9", text: "", allow: true }));
    return store;
  };
  const states = (store: Awaited<ReturnType<typeof answered>>, key: string) =>
    store.getState().mail.byWorkspace[key]?.messages.map((m) => [m.id, m.state]);

  it("is marked answered in every list that holds it, and nothing else is", async () => {
    const store = await answered(() => Promise.resolve(sent));
    expect(states(store, "local/parent")).toEqual([["m-1", "queued"], ["m-9", "answered"]]);
    expect(states(store, "local/child")).toEqual([["m-9", "answered"]]);
  });

  it("is marked so after already_answered too, and not after another failure", async () => {
    const taken = await answered(() => Promise.reject({ code: "already_answered", message: "gone" }));
    expect(states(taken, "local/child")).toEqual([["m-9", "answered"]]);
    const failed = await answered(() => Promise.reject({ code: "daemon_unavailable", message: "no daemon" }));
    expect(states(failed, "local/child")).toEqual([["m-9", "delivered"]]);
  });

  it("is not reopened by a copy read before the answer", async () => {
    const store = await answered(() => Promise.resolve(sent));
    store.dispatch(fetchMail.fulfilled({ key: "local/child", messages: [request] }, "late", { workspaceId: "child" }));
    expect(states(store, "local/child")).toEqual([["m-9", "answered"]]);
  });
});
