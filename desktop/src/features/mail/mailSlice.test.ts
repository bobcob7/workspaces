import { describe, expect, it, vi } from "vitest";
import type { MailMessage } from "../../api";
import { fakeApi, testStore } from "../../test/fixtures";
import { lastNotice } from "../ui/uiSlice";
import { fetchMail, mailKey, mailReducer, replyMail, sendMail, type MailState } from "./mailSlice";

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
