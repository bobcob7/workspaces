import { afterEach, describe, expect, it, vi } from "vitest";
import type { AskStarted, ConversationItem, Listing, TranscriptChunk } from "../../api";
import { fakeApi, fakeHost, pullRequest, testStore } from "../../test/fixtures";
import { attachKey, submitDelay } from "../terminals/terminalsSlice";
import { attachSettle } from "./actionsSlice";
import { sectionChosen, selected } from "../ui/uiSlice";
import {
  askDialogClosed,
  askDialogOpened,
  askStartSucceeded,
  recordAskTimings,
  sendAskQuestion,
  watchFirstToken,
} from "./askSlice";
import { askAboutPr } from "./reviewsSlice";
import { fetchEntries } from "../agents/agentsSlice";

const started: AskStarted = { id: "ask-buff-bear-42-3f2a9c1-0a1b2c3d", session: "5f6e7d8c", path: "/w/a", already: false };
const about = "bobcob7/buff-bear#42";
const prKey = "github.com/bobcob7/buff-bear#42";

const open = (store: ReturnType<typeof testStore>, t0 = 1000): void => {
  store.dispatch(askDialogOpened({ prKey, about, t0 }));
};

const flush = async (): Promise<void> => {
  for (let i = 0; i < 10; i++) await Promise.resolve();
};

const transcript = (items: readonly ConversationItem[]): TranscriptChunk => ({
  items,
  next: items.length,
  reset: false,
  dropped: 0,
  found: true,
});

afterEach(() => {
  vi.useRealTimers();
});

describe("askAboutPr dialog", () => {
  it("opens the dialog before the start resolves", () => {
    const api = fakeApi({ reviewsAsk: vi.fn(() => new Promise<AskStarted>(() => undefined)) });
    const store = testStore({ api });
    void store.dispatch(askAboutPr(pullRequest()));
    const dialog = store.getState().ask.dialog;
    expect(dialog?.phase).toBe("starting");
    expect(dialog?.marks.t0).toBeTypeOf("number");
    expect(api.reviewsAsk).toHaveBeenCalledTimes(1);
  });

  it("resolves without waiting for an agent-list poll that is in flight", async () => {
    let calls = 0;
    let release: () => void = () => undefined;
    const api = fakeApi({
      listEntries: vi.fn((): Promise<Listing> => {
        calls += 1;
        if (calls > 1) return Promise.resolve({ entries: [], warnings: [] });
        return new Promise((resolve) => {
          release = () => resolve({ entries: [], warnings: [] });
        });
      }),
    });
    const store = testStore({ api });
    void store.dispatch(fetchEntries());
    await store.dispatch(askAboutPr(pullRequest()));
    expect(store.getState().ask.dialog?.phase).toBe("ready");
    release();
    await flush();
    expect(api.listEntries).toHaveBeenCalledTimes(2);
  });

  it("shows the failure in the dialog and drops a held question", async () => {
    const api = fakeApi({ reviewsAsk: vi.fn(() => Promise.reject({ code: "ws_timeout", message: "timed out" })) });
    const store = testStore({ api });
    const pending = store.dispatch(askAboutPr(pullRequest()));
    await store.dispatch(sendAskQuestion("held text"));
    await pending;
    const dialog = store.getState().ask.dialog;
    expect(dialog?.phase).toBe("failed");
    expect(dialog?.error).toEqual({ code: "ws_timeout", message: "timed out" });
    expect(dialog?.held).toBeNull();
  });
});

describe("sendAskQuestion", () => {
  it("holds a question during starting, then types it once the agent is ready", async () => {
    vi.useFakeTimers();
    let resolveStart: (value: AskStarted) => void = () => undefined;
    const api = fakeApi({ reviewsAsk: vi.fn(() => new Promise<AskStarted>((resolve) => (resolveStart = resolve))) });
    const host = fakeHost();
    const store = testStore({ api, terminals: host });
    store.dispatch(sectionChosen("reviews"));
    store.dispatch(selected("other-agent"));
    const pending = store.dispatch(askAboutPr(pullRequest()));
    expect((await store.dispatch(sendAskQuestion("what changed?"))).payload).toBe(false);
    expect(store.getState().ask.dialog?.held).toBe("what changed?");
    expect(host.send).not.toHaveBeenCalled();
    resolveStart(started);
    await vi.advanceTimersByTimeAsync(attachSettle + submitDelay + 100);
    await pending;
    const key = attachKey("5f6e7d8c");
    expect(host.open).toHaveBeenCalledWith(key, { kind: "attach", sessionId: "5f6e7d8c", cwd: "/w/a" }, expect.any(Function));
    expect(host.send).toHaveBeenNthCalledWith(1, key, "what changed?");
    expect(host.send).toHaveBeenNthCalledWith(2, key, "\r");
    expect(store.getState().ui.section).toBe("agents");
    expect(store.getState().ui.selectedKey).toBe(started.id);
    expect(store.getState().ask.dialog).toBeNull();
  });

  it("keeps the dialog open with the error when the terminal cannot attach", async () => {
    const host = fakeHost();
    vi.mocked(host.open).mockRejectedValueOnce(new Error("no pty"));
    const store = testStore({ terminals: host });
    open(store);
    store.dispatch(askStartSucceeded({ started, at: 2000 }));
    const result = await store.dispatch(sendAskQuestion("hi"));
    const failure = { code: "attach_failed", message: "Couldn't attach to ask-buff-bear-42-3f2a9c1-0a1b2c3d." };
    expect(result.type).toBe(sendAskQuestion.rejected.type);
    expect(result.payload).toEqual(failure);
    expect(store.getState().ask.dialog).not.toBeNull();
    expect(store.getState().ask.dialog?.error).toEqual(failure);
    expect(host.send).not.toHaveBeenCalled();
  });

  it("rejects with usage when the agent has no session to type into", async () => {
    const store = testStore();
    open(store);
    store.dispatch(askStartSucceeded({ started: { ...started, session: null }, at: 2000 }));
    expect((await store.dispatch(sendAskQuestion("hi"))).type).toBe(sendAskQuestion.rejected.type);
    expect(store.getState().ask.dialog?.error).toEqual({
      code: "usage",
      message: "This agent has no session to type into; open it in Agents.",
    });
    expect(store.getState().ask.dialog?.phase).toBe("ready");
  });
});

describe("recordAskTimings", () => {
  it("sends only the marks that are set", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    open(store, 1000);
    store.dispatch(askStartSucceeded({ started, at: 2000 }));
    await store.dispatch(recordAskTimings());
    expect(api.askTimingsRecord).toHaveBeenCalledWith(started.id, { t0: 1000, ipc_returned: 2000, ready_for_input: 2000 });
  });

  it("changes nothing when the record fails", async () => {
    const api = fakeApi({ askTimingsRecord: vi.fn(() => Promise.reject({ code: "internal", message: "disk" })) });
    const store = testStore({ api });
    open(store);
    store.dispatch(askStartSucceeded({ started, at: 2000 }));
    await store.dispatch(recordAskTimings());
    expect(store.getState().ask.dialog?.timings).toBeNull();
    expect(store.getState().ask.dialog?.phase).toBe("ready");
  });
});

describe("watchFirstToken", () => {
  it("marks first_token from the first assistant item, not a user item", async () => {
    vi.useFakeTimers();
    const assistantAt = "2026-12-14T16:30:05.250Z";
    const api = fakeApi({
      readTranscript: vi
        .fn()
        .mockResolvedValueOnce(transcript([{ kind: "user", id: "u1", at: "2026-12-14T16:30:03.000Z", text: "q" }]))
        .mockResolvedValueOnce(transcript([{ kind: "assistant", id: "a1", at: assistantAt, text: "a" }])),
    });
    const store = testStore({ api });
    open(store);
    store.dispatch(askStartSucceeded({ started, at: 2000 }));
    const watch = store.dispatch(watchFirstToken());
    await vi.advanceTimersByTimeAsync(1000);
    await watch;
    expect(store.getState().ask.dialog?.marks.first_token).toBe(Date.parse(assistantAt));
  });

  it("ignores assistant entries older than t0, as in a reused session", async () => {
    vi.useFakeTimers();
    const newer = "2026-12-14T16:30:09.000Z";
    const api = fakeApi({
      readTranscript: vi
        .fn()
        .mockResolvedValueOnce(transcript([{ kind: "assistant", id: "a0", at: "2026-12-14T16:00:00.000Z", text: "old" }]))
        .mockResolvedValueOnce(transcript([{ kind: "assistant", id: "a1", at: newer, text: "new" }])),
    });
    const store = testStore({ api });
    open(store, Date.parse("2026-12-14T16:30:00.000Z"));
    store.dispatch(askStartSucceeded({ started, at: Date.parse("2026-12-14T16:30:01.000Z") }));
    const watch = store.dispatch(watchFirstToken());
    await vi.advanceTimersByTimeAsync(1000);
    await watch;
    expect(store.getState().ask.dialog?.marks.first_token).toBe(Date.parse(newer));
  });

  it("stops polling when the dialog closes", async () => {
    vi.useFakeTimers();
    const api = fakeApi();
    const store = testStore({ api });
    open(store);
    store.dispatch(askStartSucceeded({ started, at: 2000 }));
    const watch = store.dispatch(watchFirstToken());
    await vi.advanceTimersByTimeAsync(1000);
    store.dispatch(askDialogClosed());
    const calls = vi.mocked(api.readTranscript).mock.calls.length;
    await vi.advanceTimersByTimeAsync(5000);
    await watch;
    expect(api.readTranscript).toHaveBeenCalledTimes(calls);
  });
});

describe("askAboutPr first-token watch", () => {
  it("starts reading the transcript once the agent is ready", async () => {
    vi.useFakeTimers();
    const assistantAt = new Date(Date.now() + 250).toISOString();
    const api = fakeApi({
      readTranscript: vi.fn().mockResolvedValue(transcript([{ kind: "assistant", id: "a1", at: assistantAt, text: "a" }])),
    });
    const store = testStore({ api });
    const pending = store.dispatch(askAboutPr(pullRequest()));
    await vi.advanceTimersByTimeAsync(1000);
    await pending;
    expect(api.readTranscript).toHaveBeenCalledWith(started.session, 0, started.id);
    expect(store.getState().ask.dialog?.marks.first_token).toBe(Date.parse(assistantAt));
  });

  it("does not read a transcript when the agent has no session", async () => {
    vi.useFakeTimers();
    const api = fakeApi({
      reviewsAsk: vi.fn(async () => ({ ...started, session: null })),
      readTranscript: vi.fn().mockResolvedValue(transcript([])),
    });
    const store = testStore({ api });
    await store.dispatch(askAboutPr(pullRequest()));
    await vi.advanceTimersByTimeAsync(5000);
    expect(api.readTranscript).not.toHaveBeenCalled();
  });
});

describe("askAboutPr timings", () => {
  it("records the marks once the agent is ready", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    await store.dispatch(askAboutPr(pullRequest()));
    expect(api.askTimingsRecord).toHaveBeenCalledWith(
      "ask-buff-bear-42-3f2a9c1-0a1b2c3d",
      expect.objectContaining({ t0: expect.any(Number), ipc_returned: expect.any(Number), ready_for_input: expect.any(Number) }),
    );
  });
});
