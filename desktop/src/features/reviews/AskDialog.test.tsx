import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, onTestFinished, vi } from "vitest";
import type { Api, AskSent, AskStarted, ConversationItem } from "../../api";
import { fakeApi, pullRequest, reviewsView, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { AskDialog } from "./AskDialog";
import { sectionChosen } from "../ui/uiSlice";
import { askDialogClosed, askDialogOpened, askMarked, askSent, askStartSucceeded, askTimingsLoaded, streamAsk } from "./askSlice";
import { askAboutPr, fetchReviews } from "./reviewsSlice";

const started: AskStarted = { id: "ask-buff-bear-42-3f2a9c1-0a1b2c3d", session: "5f6e7d8c", path: "/w/a", already: false, context: true };
const about = "bobcob7/buff-bear#42";

type Store = ReturnType<typeof testStore>;

const openDialog = (store: Store, t0: number): void => {
  store.dispatch(askDialogOpened({ prKey: pullRequest().key, about, t0 }));
};

const deferredStart = (): { api: Api; resolve: (value: AskStarted) => void } => {
  let resolve: (value: AskStarted) => void = () => undefined;
  const api = fakeApi({ reviewsAsk: vi.fn(() => new Promise<AskStarted>((done) => (resolve = done))) });
  return { api, resolve: (value) => resolve(value) };
};

afterEach(() => {
  vi.useRealTimers();
});

describe("AskDialog", () => {
  it("holds a question while starting and sends it once Claude is ready", async () => {
    const { api, resolve } = deferredStart();
    const store = testStore({ api });
    renderWithStore(<AskDialog />, store);
    act(() => {
      void store.dispatch(askAboutPr(pullRequest()));
    });
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    await userEvent.type(screen.getByLabelText("Your question"), "what changed?");
    await userEvent.click(screen.getByRole("button", { name: "Send when ready" }));
    expect(screen.getByText("Claude is starting; your question is sent as soon as it's ready.")).toBeInTheDocument();
    expect(api.askSend).not.toHaveBeenCalled();
    resolve(started);
    await waitFor(() => expect(api.askSend).toHaveBeenCalledWith(started.id, "what changed?"));
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  it("disables Send while a question is on its way, so Ctrl+Enter cannot send it twice", async () => {
    let release: () => void = () => undefined;
    const api = fakeApi({
      askSend: vi.fn(() => new Promise<AskSent>((resolve) => (release = () => resolve({ workspace: started.id, session: "5f6e7d8c", sent: true })))),
    });
    const store = testStore({ api });
    openDialog(store, 1000);
    store.dispatch(askStartSucceeded({ started, at: 1040 }));
    renderWithStore(<AskDialog />, store);
    await userEvent.type(screen.getByLabelText("Your question"), "what changed?");
    await userEvent.keyboard("{Control>}{Enter}{/Control}");
    await waitFor(() => expect(screen.getByRole("button", { name: "Send" })).toBeDisabled());
    await userEvent.keyboard("{Control>}{Enter}{/Control}");
    expect(api.askSend).toHaveBeenCalledTimes(1);
    release();
  });

  it("sends a question with Ctrl+Enter once Claude is ready, and stays open with an empty box", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    openDialog(store, 1000);
    store.dispatch(askStartSucceeded({ started, at: 1040 }));
    renderWithStore(<AskDialog />, store);
    await userEvent.type(screen.getByLabelText("Your question"), "what changed?");
    await userEvent.keyboard("{Control>}{Enter}{/Control}");
    await waitFor(() => expect(api.askSend).toHaveBeenCalledWith(started.id, "what changed?"));
    await waitFor(() => expect(screen.getByLabelText("Your question")).toHaveValue(""));
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  it("sends a question with Cmd+Enter once Claude is ready", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    openDialog(store, 1000);
    store.dispatch(askStartSucceeded({ started, at: 1040 }));
    renderWithStore(<AskDialog />, store);
    await userEvent.type(screen.getByLabelText("Your question"), "what changed?");
    await userEvent.keyboard("{Meta>}{Enter}{/Meta}");
    await waitFor(() => expect(api.askSend).toHaveBeenCalledWith(started.id, "what changed?"));
  });

  it("shows a failed follow-up inline and keeps the question", async () => {
    const api = fakeApi({ askSend: vi.fn(() => Promise.reject({ code: "send_failed", message: "Couldn't send the follow-up" })) });
    const store = testStore({ api });
    openDialog(store, 1000);
    store.dispatch(askStartSucceeded({ started, at: 1040 }));
    renderWithStore(<AskDialog />, store);
    await userEvent.type(screen.getByLabelText("Your question"), "what changed?");
    await userEvent.click(screen.getByRole("button", { name: "Send" }));
    expect(await screen.findByText("Couldn't send the follow-up")).toBeInTheDocument();
    expect(screen.getByLabelText("Your question")).toHaveValue("what changed?");
  });

  it("cuts a long denial at 120 characters", async () => {
    const text = `Permission to use Bash has been denied. ${"x".repeat(300)}`;
    const items: readonly ConversationItem[] = [
      { id: "tu1", at: null, kind: "toolUse", toolUseId: "x1", name: "Bash", summary: "gh", input: "{}" },
      { id: "tr1", at: null, kind: "toolResult", toolUseId: "x1", text, isError: true },
    ];
    const api = fakeApi({ readTranscript: vi.fn(async () => ({ items, next: items.length, reset: false, dropped: 0, found: true, permissionMode: "auto" })) });
    const store = testStore({ api });
    openDialog(store, 1000);
    store.dispatch(askStartSucceeded({ started, at: 1040 }));
    renderWithStore(<AskDialog />, store);
    void store.dispatch(streamAsk());
    const row = await screen.findByText(/^Denied: gh — /);
    expect(row.textContent).toBe(`Denied: gh — ${text.slice(0, 120)}`);
    store.dispatch(askDialogClosed());
  });

  it("shows the answer, one tool line and a one-line denial, and hides results and thinking", async () => {
    const items: readonly ConversationItem[] = [
      { id: "u1", at: null, kind: "user", text: "You are answering questions about a pull request. Long preamble." },
      { id: "t0", at: null, kind: "thinking", text: "secret thoughts" },
      { id: "a1", at: null, kind: "assistant", text: "The PR renames the **parser**." },
      { id: "tu1", at: null, kind: "toolUse", toolUseId: "x1", name: "Bash", summary: "gh pr view 42", input: "{}" },
      { id: "tr1", at: null, kind: "toolResult", toolUseId: "x1", text: "Permission to use Bash with command gh pr view 42 has been denied.", isError: true },
      { id: "tu2", at: null, kind: "toolUse", toolUseId: "x2", name: "Read", summary: "src/parser.rs", input: "{}" },
      { id: "tr2", at: null, kind: "toolResult", toolUseId: "x2", text: "file contents that stay hidden", isError: false },
    ];
    const api = fakeApi({ readTranscript: vi.fn(async () => ({ items, next: items.length, reset: false, dropped: 0, found: true, permissionMode: "auto" })) });
    const store = testStore({ api });
    openDialog(store, 1000);
    store.dispatch(askStartSucceeded({ started, at: 1040 }));
    renderWithStore(<AskDialog />, store);
    void store.dispatch(streamAsk());
    const log = await screen.findByRole("log", { name: "Conversation" });
    expect(within(log).getByText(`Asked Claude about ${about}`)).toBeInTheDocument();
    expect(within(log).getByText("parser").tagName).toBe("STRONG");
    expect(within(log).getByText(/^Denied: gh pr view 42 — Permission to use Bash/)).toBeInTheDocument();
    expect(within(log).getByText("Read")).toBeInTheDocument();
    expect(within(log).queryByText(/file contents that stay hidden/)).not.toBeInTheDocument();
    expect(within(log).queryByText(/secret thoughts/)).not.toBeInTheDocument();
    expect(within(log).queryByText(/Long preamble/)).not.toBeInTheDocument();
    expect(log.children).toHaveLength(4);
    expect(screen.queryByText(/Not in auto mode/)).not.toBeInTheDocument();
    store.dispatch(askDialogClosed());
  });

  const streamed = async (items: readonly ConversationItem[], agent: AskStarted = started): Promise<HTMLElement> => {
    const api = fakeApi({ readTranscript: vi.fn(async () => ({ items, next: items.length, reset: false, dropped: 0, found: true, permissionMode: "auto" })) });
    const store = testStore({ api });
    openDialog(store, 1000);
    store.dispatch(askStartSucceeded({ started: agent, at: 1040 }));
    renderWithStore(<AskDialog />, store);
    void store.dispatch(streamAsk());
    const log = await screen.findByRole("log", { name: "Conversation" });
    // The stream loop runs until the dialog closes: stop it once the test is done.
    onTestFinished(() => void store.dispatch(askDialogClosed()));
    return log;
  };

  it("keeps the startup 'ready' reply out of the answer area, and shows the answer after it", async () => {
    const log = await streamed([
      { id: "u1", at: null, kind: "user", text: "prompt" },
      { id: "a1", at: null, kind: "assistant", text: " Ready. " },
      { id: "t1", at: null, kind: "turnEnd" },
      { id: "u2", at: null, kind: "user", text: "what changed?" },
      { id: "a2", at: null, kind: "assistant", text: "Two files." },
    ]);
    expect(within(log).queryByText(/^Ready\.$/)).not.toBeInTheDocument();
    expect(within(log).getByText("Two files.")).toBeInTheDocument();
    expect(within(log).getByText("what changed?")).toBeInTheDocument();
  });

  it("still shows any other startup text, and a 'ready' that follows a question", async () => {
    const log = await streamed([
      { id: "u1", at: null, kind: "user", text: "prompt" },
      { id: "a1", at: null, kind: "assistant", text: "Ready to help with the parser change." },
      { id: "t1", at: null, kind: "turnEnd" },
      { id: "u2", at: null, kind: "user", text: "q" },
      { id: "a2", at: null, kind: "assistant", text: "ready" },
    ]);
    expect(within(log).getByText("Ready to help with the parser change.")).toBeInTheDocument();
    expect(within(log).getByText("ready")).toBeInTheDocument();
  });

  it("shows a later answer that is exactly 'Ready', after the startup turn ended", async () => {
    const log = await streamed([
      { id: "u1", at: null, kind: "user", text: "prompt" },
      { id: "a1", at: null, kind: "assistant", text: "ready" },
      { id: "t1", at: null, kind: "turnEnd" },
      { id: "u2", at: null, kind: "user", text: "are you set?" },
      { id: "a2", at: null, kind: "assistant", text: "Ready" },
    ]);
    expect(within(log).queryByText("ready")).not.toBeInTheDocument();
    expect(within(log).getByText("Ready")).toBeInTheDocument();
  });

  it("shows a 'ready' answer from a reused agent, which has no startup turn", async () => {
    const log = await streamed(
      [
        { id: "u1", at: null, kind: "user", text: "set?" },
        { id: "a1", at: null, kind: "assistant", text: "Ready" },
      ],
      { ...started, already: true },
    );
    expect(within(log).getByText("Ready")).toBeInTheDocument();
  });

  it("hides a 'ready' reply that follows a question queued in the startup turn, and shows the answer", async () => {
    const log = await streamed([
      { id: "u1", at: null, kind: "user", text: "prompt" },
      { id: "u2", at: null, kind: "user", text: "what changed?" },
      { id: "a1", at: null, kind: "assistant", text: "ready" },
      { id: "t1", at: null, kind: "turnEnd" },
      { id: "a2", at: null, kind: "assistant", text: "Two files." },
    ]);
    expect(within(log).queryByText("ready")).not.toBeInTheDocument();
    expect(within(log).getByText("Two files.")).toBeInTheDocument();
  });

  it("shows no row for a turn end", async () => {
    const log = await streamed([
      { id: "u1", at: null, kind: "user", text: "prompt" },
      { id: "t1", at: null, kind: "turnEnd" },
    ]);
    expect(log.children).toHaveLength(1);
  });

  it("warns when the agent is not in auto mode", async () => {
    const store = testStore({
      api: fakeApi({ readTranscript: vi.fn(async () => ({ items: [], next: 0, reset: false, dropped: 0, found: true, permissionMode: "default" })) }),
    });
    openDialog(store, 1000);
    store.dispatch(askStartSucceeded({ started, at: 1040 }));
    renderWithStore(<AskDialog />, store);
    expect(screen.queryByText(/Not in auto mode/)).not.toBeInTheDocument();
    void store.dispatch(streamAsk());
    expect(await screen.findByText("Not in auto mode (default), may wait for permission")).toBeInTheDocument();
    store.dispatch(askDialogClosed());
  });

  it("folds the finished phases into one closed line once Claude is ready, and keeps the message box in the sticky area", () => {
    const store = testStore();
    openDialog(store, 1000);
    store.dispatch(askStartSucceeded({ started, at: 1040 }));
    renderWithStore(<AskDialog />, store);
    const summary = screen.getByText("Ready for your question");
    const details = summary.closest("details") as HTMLDetailsElement;
    expect(details.open).toBe(false);
    expect(within(details).getByText("First answer to your question")).toBeInTheDocument();
    expect(within(details).getByText("Ready for a question (session idle)")).toBeInTheDocument();
    expect((screen.getByLabelText("Your question").closest("[class*=compose]") as HTMLElement).contains(screen.getByRole("button", { name: "Send" }))).toBe(true);
  });

  it("lists the workspace and session steps when the timings have them", () => {
    const store = testStore();
    openDialog(store, 1000);
    store.dispatch(askStartSucceeded({ started, at: 1040 }));
    store.dispatch(
      askTimingsLoaded({
        v: 1,
        workspace: started.id,
        ws: { ws_started: 1000, workspace_ready: 1250, session_started: 1300 },
        desktop: {},
      }),
    );
    renderWithStore(<AskDialog />, store);
    expect(within(screen.getByText("Workspace ready").closest("li") as HTMLElement).getByText("250 ms")).toBeInTheDocument();
    expect(
      within(screen.getByText("Claude accepted the session").closest("li") as HTMLElement).getByText("50 ms"),
    ).toBeInTheDocument();
  });

  it("shows the first answer token with its time once Claude has answered", () => {
    const store = testStore();
    openDialog(store, 1000);
    store.dispatch(askStartSucceeded({ started, at: 1040 }));
    store.dispatch(askMarked({ mark: "ready_for_input", at: 1900 }));
    store.dispatch(askMarked({ mark: "first_answer", at: 2500 }));
    renderWithStore(<AskDialog />, store);
    const row = screen.getByText("First answer to your question").closest("li") as HTMLElement;
    expect(within(row).getByText("+1500 ms")).toBeInTheDocument();
    expect(within(row).queryByRole("progressbar", { hidden: true })).not.toBeInTheDocument();
    expect(screen.queryByText("waiting for Claude")).not.toBeInTheDocument();
  });

  it("never shows a negative duration", () => {
    const store = testStore();
    openDialog(store, 1000);
    store.dispatch(askStartSucceeded({ started, at: 1040 }));
    store.dispatch(askMarked({ mark: "first_answer", at: 400 }));
    renderWithStore(<AskDialog />, store);
    const row = screen.getByText("First answer to your question").closest("li") as HTMLElement;
    expect(within(row).getByText("+0 ms")).toBeInTheDocument();
  });

  it("shows the session start and the idle mark as separate rows, the idle one waiting for Claude until the first turn ends", () => {
    const store = testStore();
    openDialog(store, 1000);
    store.dispatch(askStartSucceeded({ started, at: 1040 }));
    renderWithStore(<AskDialog />, store);
    const started_ = screen.getByText("Creating the workspace and starting Claude").closest("li") as HTMLElement;
    expect(within(started_).getByText("40 ms")).toBeInTheDocument();
    const idleRow = screen.getByText("Ready for a question (session idle)").closest("li") as HTMLElement;
    expect(within(idleRow).getByText("waiting for Claude")).toBeInTheDocument();
    act(() => {
      store.dispatch(askMarked({ mark: "ready_for_input", at: 13000 }));
    });
    expect(within(idleRow).getByText("+12000 ms")).toBeInTheDocument();
    expect(within(idleRow).queryByText("waiting for Claude")).not.toBeInTheDocument();
    // The raw Timings pane lists both marks.
    expect(screen.getByText("ipc_returned")).toBeInTheDocument();
    expect(screen.getByText("ready_for_input")).toBeInTheDocument();
  });

  it("says it waits for the question until one is sent, then for Claude", () => {
    const store = testStore();
    openDialog(store, 1000);
    store.dispatch(askStartSucceeded({ started, at: 1040 }));
    renderWithStore(<AskDialog />, store);
    const row = screen.getByText("First answer to your question").closest("li") as HTMLElement;
    expect(within(row).getByText("waiting for your question")).toBeInTheDocument();
    act(() => {
      store.dispatch(askSent());
    });
    expect(within(row).getByText("waiting for Claude")).toBeInTheDocument();
  });

  it("waits for Claude's first answer before marking it done", () => {
    const store = testStore();
    openDialog(store, 1000);
    store.dispatch(askStartSucceeded({ started, at: 1040 }));
    renderWithStore(<AskDialog />, store);
    const row = screen.getByText("First answer to your question").closest("li") as HTMLElement;
    expect(within(row).getByText("waiting for your question")).toBeInTheDocument();
    expect(within(row).getByRole("progressbar", { hidden: true })).toBeInTheDocument();
  });

  it("shows the start failure with a working Try again", async () => {
    const api = fakeApi({
      reviewsAsk: vi
        .fn()
        .mockRejectedValueOnce({ code: "ws_timeout", message: "ws did not answer in 30 s" })
        .mockResolvedValueOnce(started),
    });
    const store = testStore({ api });
    const view = reviewsView({ prs: [pullRequest()] });
    store.dispatch(fetchReviews.fulfilled(view, "req"));
    renderWithStore(<AskDialog />, store);
    await act(async () => {
      await store.dispatch(askAboutPr(pullRequest()));
    });
    expect(screen.getByText("ws did not answer in 30 s")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Try again" }));
    await waitFor(() => expect(store.getState().ask.dialog?.phase).toBe("ready"));
    expect(api.reviewsAsk).toHaveBeenCalledTimes(2);
  });

  it("lists the known timing marks as +N ms from t0", () => {
    const store = testStore();
    openDialog(store, 1000);
    store.dispatch(askMarked({ mark: "dialog_painted", at: 1005 }));
    store.dispatch(askStartSucceeded({ started, at: 1040 }));
    renderWithStore(<AskDialog />, store);
    expect(within(screen.getByText("t0").closest("li") as HTMLElement).getByText("+0 ms")).toBeInTheDocument();
    expect(within(screen.getByText("dialog_painted").closest("li") as HTMLElement).getByText("+5 ms")).toBeInTheDocument();
    expect(within(screen.getByText("ipc_returned").closest("li") as HTMLElement).getByText("+40 ms")).toBeInTheDocument();
  });

  it("lists the ws timing marks in the Timings pane", () => {
    const store = testStore();
    openDialog(store, 1000);
    store.dispatch(askStartSucceeded({ started, at: 1040 }));
    store.dispatch(
      askTimingsLoaded({
        v: 1,
        workspace: started.id,
        ws: { ws_started: 1010, workspace_ready: 1250, session_started: 1300 },
        desktop: {},
      }),
    );
    renderWithStore(<AskDialog />, store);
    expect(within(screen.getByText("ws_started").closest("li") as HTMLElement).getByText("+10 ms")).toBeInTheDocument();
    expect(within(screen.getByText("workspace_ready").closest("li") as HTMLElement).getByText("+250 ms")).toBeInTheDocument();
    expect(within(screen.getByText("session_started").closest("li") as HTMLElement).getByText("+300 ms")).toBeInTheDocument();
  });

  it("marks dialog_painted once the dialog has been drawn", async () => {
    const store = testStore();
    openDialog(store, 1000);
    renderWithStore(<AskDialog />, store);
    await waitFor(() => expect(store.getState().ask.dialog?.marks.dialog_painted).toBeTypeOf("number"));
  });

  it("counts elapsed seconds while Claude starts", () => {
    vi.useFakeTimers();
    const store = testStore();
    openDialog(store, Date.now());
    renderWithStore(<AskDialog />, store);
    expect(screen.getByText("0 s")).toBeInTheDocument();
    act(() => {
      vi.advanceTimersByTime(3000);
    });
    expect(screen.getByText("3 s")).toBeInTheDocument();
  });

  it("opens the conversation in Agents once ready", async () => {
    const store = testStore();
    store.dispatch(sectionChosen("reviews"));
    openDialog(store, 1000);
    store.dispatch(askStartSucceeded({ started, at: 1040 }));
    renderWithStore(<AskDialog />, store);
    await userEvent.click(screen.getByRole("button", { name: "Open conversation" }));
    expect(store.getState().ui.section).toBe("agents");
    expect(store.getState().ui.selectedKey).toBe(started.id);
    expect(store.getState().ask.dialog).toBeNull();
  });
});
