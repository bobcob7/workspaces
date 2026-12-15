import { afterEach, describe, expect, it, vi } from "vitest";
import type { AskSent, AskStarted, ConversationItem, Listing, TranscriptChunk } from "../../api";
import type { ToolResult } from "../conversation/rows";
import { fakeApi, fakeHost, pullRequest, testStore } from "../../test/fixtures";
import { sectionChosen } from "../ui/uiSlice";
import {
  askModeWarning,
  askStreamPoll,
  isDenial,
  streamAsk,
  type AskDialogState,
  askDialogClosed,
  askDialogOpened,
  askDialogShown,
  askDraftChanged,
  askStartFailed,
  askStartSucceeded,
  firstTokenPoll,
  firstTokenWindow,
  recordAskTimings,
  sendAskQuestion,
  watchFirstToken,
} from "./askSlice";
import { askAboutPr } from "./reviewsSlice";
import { fetchEntries } from "../agents/agentsSlice";

const started: AskStarted = { id: "ask-buff-bear-42-3f2a9c1-0a1b2c3d", session: "5f6e7d8c", path: "/w/a", already: false, context: true };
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
  permissionMode: null,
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
  it("holds a question during starting, then sends it with askSend once the agent is ready", async () => {
    let resolveStart: (value: AskStarted) => void = () => undefined;
    const api = fakeApi({ reviewsAsk: vi.fn(() => new Promise<AskStarted>((resolve) => (resolveStart = resolve))) });
    const host = fakeHost();
    const store = testStore({ api, terminals: host });
    store.dispatch(sectionChosen("reviews"));
    const pending = store.dispatch(askAboutPr(pullRequest()));
    expect((await store.dispatch(sendAskQuestion("what changed?"))).payload).toBe(false);
    expect(store.getState().ask.dialog?.held).toBe("what changed?");
    expect(api.askSend).not.toHaveBeenCalled();
    resolveStart(started);
    await pending;
    await flush();
    expect(api.askSend).toHaveBeenCalledWith(started.id, "what changed?");
    expect(host.open).not.toHaveBeenCalled();
    expect(host.send).not.toHaveBeenCalled();
    expect(store.getState().ui.section).toBe("reviews");
  });

  it("sends with askSend, clears the draft, keeps the dialog and touches no terminal", async () => {
    const api = fakeApi();
    const host = fakeHost();
    const store = testStore({ api, terminals: host });
    store.dispatch(sectionChosen("reviews"));
    open(store);
    store.dispatch(askStartSucceeded({ started, at: 2000 }));
    store.dispatch(askDraftChanged("what changed?"));
    const result = await store.dispatch(sendAskQuestion("what changed?"));
    expect(result.payload).toBe(true);
    expect(api.askSend).toHaveBeenCalledWith(started.id, "what changed?");
    const dialog = store.getState().ask.dialog;
    expect(dialog?.draft).toBe("");
    expect(dialog?.sending).toBe(false);
    expect(host.open).not.toHaveBeenCalled();
    expect(host.send).not.toHaveBeenCalled();
    expect(store.getState().ui.section).toBe("reviews");
  });

  it("keeps the dialog, the draft and the error when askSend rejects", async () => {
    const failure = { code: "send_failed", message: "Couldn't send" };
    const api = fakeApi({ askSend: vi.fn(() => Promise.reject(failure)) });
    const store = testStore({ api });
    open(store);
    store.dispatch(askStartSucceeded({ started, at: 2000 }));
    store.dispatch(askDraftChanged("what changed?"));
    const result = await store.dispatch(sendAskQuestion("what changed?"));
    expect(result.type).toBe(sendAskQuestion.rejected.type);
    const dialog = store.getState().ask.dialog;
    expect(dialog?.followError).toEqual(failure);
    expect(dialog?.draft).toBe("what changed?");
    expect(dialog?.sending).toBe(false);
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

  it("keeps polling after the dialog closes and records first_token", async () => {
    vi.useFakeTimers();
    const assistantAt = "2026-12-14T16:30:05.250Z";
    const api = fakeApi({
      readTranscript: vi
        .fn()
        .mockResolvedValueOnce(transcript([]))
        .mockResolvedValueOnce(transcript([{ kind: "assistant", id: "a1", at: assistantAt, text: "a" }])),
    });
    const store = testStore({ api });
    open(store);
    store.dispatch(askStartSucceeded({ started, at: 2000 }));
    const watch = store.dispatch(watchFirstToken());
    await vi.advanceTimersByTimeAsync(10);
    store.dispatch(askDialogClosed());
    expect(store.getState().ask.dialog).toBeNull();
    await vi.advanceTimersByTimeAsync(firstTokenPoll);
    await watch;
    expect(store.getState().ask.closed?.marks.first_token).toBe(Date.parse(assistantAt));
    expect(api.askTimingsRecord).toHaveBeenCalledWith(started.id, expect.objectContaining({ first_token: Date.parse(assistantAt) }));
  });

  it("stops polling when another ask opens", async () => {
    vi.useFakeTimers();
    const api = fakeApi();
    const store = testStore({ api });
    open(store);
    store.dispatch(askStartSucceeded({ started, at: 2000 }));
    const watch = store.dispatch(watchFirstToken());
    await vi.advanceTimersByTimeAsync(1000);
    store.dispatch(askDialogClosed());
    store.dispatch(askDialogOpened({ prKey: "other#1", about: "o/r#1", t0: 5 }));
    const calls = vi.mocked(api.readTranscript).mock.calls.length;
    await vi.advanceTimersByTimeAsync(5000);
    await watch;
    expect(api.readTranscript).toHaveBeenCalledTimes(calls);
  });

  it("stops polling an earlier agent once a later ask closes without one", async () => {
    vi.useFakeTimers();
    const api = fakeApi();
    const store = testStore({ api });
    open(store);
    store.dispatch(askStartSucceeded({ started, at: 2000 }));
    const watch = store.dispatch(watchFirstToken());
    await vi.advanceTimersByTimeAsync(10);
    store.dispatch(askDialogClosed());
    store.dispatch(askDialogOpened({ prKey: "other#1", about: "o/r#1", t0: 5 }));
    store.dispatch(askStartFailed({ code: "ws_timeout", message: "slow" }));
    store.dispatch(askDialogClosed());
    expect(store.getState().ask.dialog).toBeNull();
    const calls = vi.mocked(api.readTranscript).mock.calls.length;
    await vi.advanceTimersByTimeAsync(5000);
    await watch;
    expect(api.readTranscript).toHaveBeenCalledTimes(calls);
  });

  it("retries after a transcript read fails", async () => {
    vi.useFakeTimers();
    const assistantAt = "2026-12-14T16:30:05.250Z";
    const api = fakeApi({
      readTranscript: vi
        .fn()
        .mockRejectedValueOnce({ code: "internal", message: "not yet" })
        .mockResolvedValueOnce(transcript([{ kind: "assistant", id: "a1", at: assistantAt, text: "a" }])),
    });
    const store = testStore({ api });
    open(store);
    store.dispatch(askStartSucceeded({ started, at: 2000 }));
    const watch = store.dispatch(watchFirstToken());
    await vi.advanceTimersByTimeAsync(firstTokenPoll);
    await watch;
    expect(api.readTranscript).toHaveBeenCalledTimes(2);
    expect(store.getState().ask.dialog?.marks.first_token).toBe(Date.parse(assistantAt));
  });

  it("stops polling once the window has passed", async () => {
    vi.useFakeTimers();
    const api = fakeApi({ readTranscript: vi.fn().mockResolvedValue(transcript([])) });
    const store = testStore({ api });
    open(store);
    store.dispatch(askStartSucceeded({ started, at: 2000 }));
    const watch = store.dispatch(watchFirstToken());
    await vi.advanceTimersByTimeAsync(firstTokenWindow + 5 * firstTokenPoll);
    await watch;
    const calls = vi.mocked(api.readTranscript).mock.calls.length;
    expect(calls).toBeLessThanOrEqual(firstTokenWindow / firstTokenPoll + 1);
    await vi.advanceTimersByTimeAsync(10 * firstTokenPoll);
    expect(api.readTranscript).toHaveBeenCalledTimes(calls);
    expect(store.getState().ask.dialog?.marks.first_token).toBeUndefined();
  });

  it("accepts an assistant item stamped exactly at t0", async () => {
    vi.useFakeTimers();
    const at = "2026-12-14T16:30:00.000Z";
    const api = fakeApi({ readTranscript: vi.fn().mockResolvedValue(transcript([{ kind: "assistant", id: "a1", at, text: "a" }])) });
    const store = testStore({ api });
    open(store, Date.parse(at));
    store.dispatch(askStartSucceeded({ started, at: Date.parse(at) + 1 }));
    await store.dispatch(watchFirstToken());
    expect(store.getState().ask.dialog?.marks.first_token).toBe(Date.parse(at));
  });
});

describe("sendAskQuestion failures and repeats", () => {
  it("shows a failed held send again when the dialog was closed meanwhile, keeping the question", async () => {
    let resolveStart: (value: AskStarted) => void = () => undefined;
    const api = fakeApi({
      reviewsAsk: vi.fn(() => new Promise<AskStarted>((resolve) => (resolveStart = resolve))),
      askSend: vi.fn(() => Promise.reject({ code: "send_failed", message: "Couldn't send" })),
    });
    const store = testStore({ api });
    const pending = store.dispatch(askAboutPr(pullRequest()));
    store.dispatch(askDraftChanged("what changed?"));
    await store.dispatch(sendAskQuestion("what changed?"));
    store.dispatch(askDialogClosed());
    expect(store.getState().ask.dialog?.hidden).toBe(true);
    resolveStart(started);
    await pending;
    await flush();
    const dialog = store.getState().ask.dialog;
    expect(dialog?.hidden).toBe(false);
    expect(dialog?.followError?.code).toBe("send_failed");
    expect(dialog?.draft).toBe("what changed?");
  });

  it("sends a question once when Send is pressed twice while it is on its way", async () => {
    let release: () => void = () => undefined;
    const api = fakeApi({
      askSend: vi.fn(() => new Promise<AskSent>((resolve) => (release = () => resolve({ workspace: started.id, session: "5f6e7d8c", sent: true })))),
    });
    const store = testStore({ api });
    open(store);
    store.dispatch(askStartSucceeded({ started, at: 2000 }));
    const first = store.dispatch(sendAskQuestion("hi"));
    expect(store.getState().ask.dialog?.sending).toBe(true);
    const second = store.dispatch(sendAskQuestion("hi"));
    release();
    await Promise.all([first, second]);
    expect(api.askSend).toHaveBeenCalledTimes(1);
  });

  it("allows another send after a failed one", async () => {
    const api = fakeApi({ askSend: vi.fn().mockRejectedValueOnce({ code: "send_failed", message: "no" }) });
    const store = testStore({ api });
    open(store);
    store.dispatch(askStartSucceeded({ started, at: 2000 }));
    await store.dispatch(sendAskQuestion("hi"));
    expect(store.getState().ask.dialog?.sending).toBe(false);
    await store.dispatch(sendAskQuestion("hi"));
    expect(api.askSend).toHaveBeenCalledTimes(2);
    expect(store.getState().ask.dialog?.followError).toBeNull();
  });
});

describe("streamAsk", () => {
  it("polls every askStreamPoll ms, records the mode and the first answer, and stops when the dialog closes", async () => {
    vi.useFakeTimers();
    const readTranscript = vi.fn(async () => ({
      ...transcript([{ kind: "assistant", id: "a1", at: null, text: "hi" }]),
      permissionMode: "auto",
    }));
    const store = testStore({ api: fakeApi({ readTranscript }) });
    open(store);
    store.dispatch(askStartSucceeded({ started, at: 2000 }));
    void store.dispatch(streamAsk());
    await vi.advanceTimersByTimeAsync(0);
    expect(readTranscript).toHaveBeenCalledTimes(1);
    expect(store.getState().ask.dialog?.mode).toBe("auto");
    expect(store.getState().ask.dialog?.sawAssistant).toBe(true);
    await vi.advanceTimersByTimeAsync(askStreamPoll - 1);
    expect(readTranscript).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(1);
    expect(readTranscript).toHaveBeenCalledTimes(2);
    store.dispatch(askDialogClosed());
    await vi.advanceTimersByTimeAsync(askStreamPoll * 4);
    expect(readTranscript).toHaveBeenCalledTimes(2);
  });

  it("keeps the last mode when a chunk has none, and notes no assistant before one answers", async () => {
    vi.useFakeTimers();
    const chunks = [{ ...transcript([]), permissionMode: "default" }, transcript([])];
    const readTranscript = vi.fn(async () => chunks.shift() ?? transcript([]));
    const store = testStore({ api: fakeApi({ readTranscript }) });
    open(store);
    store.dispatch(askStartSucceeded({ started, at: 2000 }));
    void store.dispatch(streamAsk());
    await vi.advanceTimersByTimeAsync(askStreamPoll);
    expect(readTranscript).toHaveBeenCalledTimes(2);
    expect(store.getState().ask.dialog?.mode).toBe("default");
    expect(store.getState().ask.dialog?.sawAssistant).toBe(false);
    store.dispatch(askDialogClosed());
  });

  it("does not poll for a dialog that was hidden while starting", async () => {
    vi.useFakeTimers();
    const readTranscript = vi.fn(async () => transcript([]));
    const store = testStore({ api: fakeApi({ readTranscript }) });
    open(store);
    store.dispatch(askDialogClosed());
    expect(store.getState().ask.dialog?.hidden).toBe(true);
    store.dispatch(askStartSucceeded({ started, at: 2000 }));
    void store.dispatch(streamAsk());
    await vi.advanceTimersByTimeAsync(askStreamPoll * 4);
    expect(readTranscript).not.toHaveBeenCalled();
  });

  it("stops when the dialog shows another agent", async () => {
    vi.useFakeTimers();
    const readTranscript = vi.fn(async () => transcript([]));
    const store = testStore({ api: fakeApi({ readTranscript }) });
    open(store);
    store.dispatch(askStartSucceeded({ started, at: 2000 }));
    void store.dispatch(streamAsk());
    await vi.advanceTimersByTimeAsync(0);
    expect(readTranscript).toHaveBeenCalledTimes(1);
    open(store, 3000);
    store.dispatch(askStartSucceeded({ started: { ...started, id: "ask-other", session: "other" }, at: 3500 }));
    await vi.advanceTimersByTimeAsync(askStreamPoll * 4);
    expect(readTranscript).toHaveBeenCalledTimes(1);
    store.dispatch(askDialogClosed());
  });

  it("starts polling when a dialog hidden during the start is shown again", async () => {
    vi.useFakeTimers();
    const readTranscript = vi.fn(async () => transcript([]));
    const store = testStore({ api: fakeApi({ readTranscript }) });
    open(store);
    store.dispatch(askDialogClosed());
    store.dispatch(askStartSucceeded({ started, at: 2000 }));
    void store.dispatch(streamAsk());
    await vi.advanceTimersByTimeAsync(askStreamPoll * 2);
    expect(readTranscript).not.toHaveBeenCalled();
    store.dispatch(askDialogShown());
    await vi.advanceTimersByTimeAsync(askStreamPoll);
    expect(readTranscript).toHaveBeenCalled();
    store.dispatch(askDialogClosed());
  });

  it("stops the old loop when a newer Ask for the same agent replaces the dialog", async () => {
    vi.useFakeTimers();
    const readTranscript = vi.fn(async () => transcript([]));
    const store = testStore({ api: fakeApi({ readTranscript }) });
    open(store);
    store.dispatch(askStartSucceeded({ started, at: 2000 }));
    void store.dispatch(streamAsk());
    await vi.advanceTimersByTimeAsync(0);
    expect(readTranscript).toHaveBeenCalledTimes(1);
    open(store, 3000);
    store.dispatch(askStartSucceeded({ started: { ...started, already: true }, at: 3500 }));
    void store.dispatch(streamAsk());
    await vi.advanceTimersByTimeAsync(0);
    readTranscript.mockClear();
    await vi.advanceTimersByTimeAsync(askStreamPoll * 4);
    expect(readTranscript).toHaveBeenCalledTimes(4);
    store.dispatch(askDialogClosed());
  });

  it("does not mark a replacing dialog as answered by a fetch still in flight for the old one", async () => {
    vi.useFakeTimers();
    let resolveOld: (chunk: TranscriptChunk) => void = () => undefined;
    const readTranscript = vi.fn(() => new Promise<TranscriptChunk>((resolve) => (resolveOld = resolve)));
    const store = testStore({ api: fakeApi({ readTranscript }) });
    open(store);
    store.dispatch(askStartSucceeded({ started, at: 2000 }));
    void store.dispatch(streamAsk());
    await vi.advanceTimersByTimeAsync(0);
    expect(readTranscript).toHaveBeenCalledTimes(1);
    open(store, 3000);
    store.dispatch(askStartSucceeded({ started: { ...started, already: true }, at: 3500 }));
    resolveOld({ ...transcript([{ kind: "assistant", id: "a1", at: null, text: "old" }]), permissionMode: "default" });
    await vi.advanceTimersByTimeAsync(0);
    expect(store.getState().ask.dialog?.sawAssistant).toBe(false);
    expect(store.getState().ask.dialog?.mode).toBeNull();
    store.dispatch(askDialogClosed());
  });

  it("starts when the agent is ready", async () => {
    vi.useFakeTimers();
    const readTranscript = vi.fn(async () => transcript([]));
    const store = testStore({ api: fakeApi({ readTranscript }) });
    await store.dispatch(askAboutPr(pullRequest()));
    await vi.advanceTimersByTimeAsync(0);
    expect(readTranscript).toHaveBeenCalledWith("5f6e7d8c", 0, null);
    store.dispatch(askDialogClosed());
  });
});

describe("askModeWarning", () => {
  const dialogWith = (mode: string | null, sawAssistant: boolean): AskDialogState => {
    const store = testStore();
    open(store);
    store.dispatch(askStartSucceeded({ started, at: 2000 }));
    const dialog = store.getState().ask.dialog as AskDialogState;
    return { ...dialog, mode, sawAssistant };
  };

  it("is silent in auto mode", () => {
    expect(askModeWarning(dialogWith("auto", true))).toBeNull();
  });

  it("names another mode", () => {
    expect(askModeWarning(dialogWith("default", false))).toBe("Not in auto mode (default), may wait for permission");
  });

  it("says the mode is unconfirmed once the agent has answered without one", () => {
    expect(askModeWarning(dialogWith(null, true))).toBe("Couldn't confirm auto mode, may wait for permission");
  });

  it("is silent while nothing is known", () => {
    expect(askModeWarning(dialogWith(null, false))).toBeNull();
  });
});

describe("isDenial", () => {
  const result = (text: string, isError = true): ToolResult => ({ id: "r", at: null, kind: "toolResult", toolUseId: "t", text, isError });

  it.each([
    "Permission to use Bash with command x has been denied.",
    "The tool call was denied.",
    "Action denied by the Claude Code auto mode classifier: nope",
    "There is no approval surface here",
    "Permission for this action was denied by the Claude Code auto mode classifier. Reason: [Destructive or Unwanted Actions].",
    "Permission for this action was denied by the Claude Code auto mode classifier. Reason: [Undermining Oversight].",
    "Permission for this tool use was denied. It requires approval, and this session has no approval surface ... so it was denied automatically.",
    "Permission to use Bash with command bash <<'EOF'\ngit push\nEOF has been denied.",
    "\nPermission to use Bash has been denied.",
  ])("recognises %s", (text) => {
    expect(isDenial(result(text))).toBe(true);
  });

  it("ignores a denial phrase in a successful result, and other errors", () => {
    expect(isDenial(result("has been denied", false))).toBe(false);
    expect(isDenial(result("file not found"))).toBe(false);
    expect(isDenial(result("Permission to use Bash with command ls has been denied", false))).toBe(false);
  });

  it("ignores other errors that merely contain the words", () => {
    expect(isDenial(result("git push: update to refs/heads/x was denied by the remote"))).toBe(false);
    expect(isDenial(result("Access to /etc/shadow has been denied"))).toBe(false);
    expect(isDenial(result("open f: the request was denied"))).toBe(false);
  });

  it("ignores denial texts that appear mid-text (the patterns are anchored, including the classifier one)", () => {
    expect(isDenial(result("cat: f: Permission to use Bash has been denied", true))).toBe(false);
    expect(isDenial(result("Error: Permission for this action was denied by the Claude Code auto mode classifier.", true))).toBe(false);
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
