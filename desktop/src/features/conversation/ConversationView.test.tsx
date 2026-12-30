import { fireEvent, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi, type Mock } from "vitest";
import type { ConversationItem, Status } from "../../api";
import { REDUCED_MOTION_QUERY } from "../../styles/breakpoints";
import { entry, fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { fetchEntries } from "../agents/agentsSlice";
import { ConversationView } from "./ConversationView";

const items: readonly ConversationItem[] = [
  { kind: "user", id: "u", at: null, text: "Fix the login" },
  { kind: "assistant", id: "a", at: null, text: "Running the **tests**." },
  { kind: "toolUse", id: "t", at: null, toolUseId: "t1", name: "Bash", summary: "Run tests", input: "go test ./..." },
  { kind: "toolResult", id: "r", at: null, toolUseId: "t1", text: "ok", isError: false },
];

const show = (status: Status = "idle", onShowTerminal = vi.fn()): ReturnType<typeof testStore> => {
  const readTranscript = vi
    .fn()
    .mockResolvedValueOnce({ items, next: 100, reset: false, dropped: 0, found: true })
    .mockResolvedValue({ items: [], next: 100, reset: false, dropped: 0, found: true });
  const store = testStore({ api: fakeApi({ readTranscript }) });
  renderWithStore(
    <ConversationView sessionId="s1" workspaceId={null} status={status} detail="Running tests" onShowTerminal={onShowTerminal} />,
    store,
  );
  return store;
};

describe("ConversationView", () => {
  it("shows the user's message", async () => {
    show();
    expect(await screen.findByText("Fix the login")).toBeInTheDocument();
  });

  it("renders the agent's reply as markdown", async () => {
    show();
    expect(await screen.findByText("tests", { selector: "strong" })).toBeInTheDocument();
  });

  it("shows a tool call with its result", async () => {
    show();
    await userEvent.click(await screen.findByText("Run tests"));
    expect(screen.getByText("ok")).toBeVisible();
  });

  it("says what a working agent is doing", async () => {
    show("working");
    expect(await screen.findByText("Running tests")).toBeInTheDocument();
  });

  it("points to the terminal when the agent needs input", async () => {
    const onShowTerminal = vi.fn();
    show("needsInput", onShowTerminal);
    await userEvent.click(await screen.findByRole("button", { name: "Attach" }));
    expect(onShowTerminal).toHaveBeenCalled();
  });
});

describe("ConversationView disclosures and states", () => {
  const renderWith = (
    readTranscript: NonNullable<Parameters<typeof fakeApi>[0]>["readTranscript"],
    overrides: { readonly status?: Status; readonly onShowTerminal?: () => void } = {},
  ): void => {
    const store = testStore({ api: fakeApi({ readTranscript }) });
    renderWithStore(
      <ConversationView
        sessionId="s1"
        workspaceId={null}
        status={overrides.status ?? "idle"}
        detail={null}
        onShowTerminal={overrides.onShowTerminal ?? vi.fn()}
      />,
      store,
    );
  };
  const page = (list: readonly ConversationItem[]) =>
    vi.fn().mockResolvedValue({ items: list, next: 100, reset: false, dropped: 0, found: true });

  it("opens and closes a tool row from the keyboard", async () => {
    renderWith(page(items));
    const row = await screen.findByRole("button", { name: /Run tests/ });
    expect(row).toHaveAttribute("aria-expanded", "false");
    row.focus();
    await userEvent.keyboard("{Enter}");
    expect(row).toHaveAttribute("aria-expanded", "true");
    await userEvent.keyboard("{Enter}");
    expect(row).toHaveAttribute("aria-expanded", "false");
  });

  it("shows a thinking disclosure, closed by default, that opens to its text", async () => {
    renderWith(page([{ kind: "thinking", id: "k", at: null, text: "Checking the redirect" }]));
    const thinking = await screen.findByRole("button", { name: "Thinking" });
    expect(thinking).toHaveAttribute("aria-expanded", "false");
    await userEvent.click(thinking);
    expect(thinking).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByText("Checking the redirect")).toBeVisible();
  });

  it("shows a spinner labelled Loading conversation until the first read", async () => {
    renderWith(vi.fn(() => new Promise<never>(() => undefined)));
    expect(await screen.findByRole("progressbar", { name: "Loading conversation" })).toBeInTheDocument();
  });

  it("shows an error with Retry, and Retry reads the transcript again", async () => {
    const readTranscript = vi.fn().mockRejectedValue(new Error("transcript moved"));
    renderWith(readTranscript);
    expect(await screen.findByText("Couldn't load the conversation")).toBeInTheDocument();
    const calls = readTranscript.mock.calls.length;
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    await vi.waitFor(() => expect(readTranscript.mock.calls.length).toBeGreaterThan(calls));
  });

  it("shows an empty state when the transcript has no messages", async () => {
    renderWith(page([]));
    expect(await screen.findByText("No messages yet")).toBeInTheDocument();
  });

  it("says the agent needs input in a warning banner, with Attach to open the terminal", async () => {
    const onShowTerminal = vi.fn();
    renderWith(page(items), { status: "needsInput", onShowTerminal });
    expect(await screen.findByText("This agent needs input.")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Attach" }));
    expect(onShowTerminal).toHaveBeenCalled();
  });

  it("names the agent in the needs-input banner when its entry is listed", async () => {
    const listEntries = vi.fn(async () => ({ entries: [entry({ key: "fix-login", sessionId: "s1", name: "fix-login" })], warnings: [] }));
    const store = testStore({ api: fakeApi({ readTranscript: page(items), listEntries }) });
    await store.dispatch(fetchEntries());
    renderWithStore(
      <ConversationView sessionId="s1" workspaceId={null} status="needsInput" detail={null} onShowTerminal={vi.fn()} />,
      store,
    );
    expect(await screen.findByText("fix-login needs input.")).toBeInTheDocument();
    expect(screen.queryByText("This agent needs input.")).toBeNull();
  });

  it("keeps the rows and shows a warning banner with Terminal when a later read fails", async () => {
    const onShowTerminal = vi.fn();
    const readTranscript = vi
      .fn()
      .mockResolvedValueOnce({ items, next: 100, reset: false, dropped: 0, found: true })
      .mockRejectedValue(new Error("transcript moved"));
    renderWith(readTranscript, { onShowTerminal });
    expect(await screen.findByText("Fix the login")).toBeInTheDocument();
    expect(await screen.findByText("transcript moved", undefined, { timeout: 3000 })).toBeInTheDocument();
    expect(screen.queryByText("Couldn't load the conversation")).toBeNull();
    expect(screen.getByText("Fix the login")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Terminal" }));
    expect(onShowTerminal).toHaveBeenCalled();
  });
});

describe("ConversationView jump to latest", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  const stubReducedMotion = (reduce: boolean): void => {
    vi.stubGlobal("matchMedia", (query: string) => ({
      matches: reduce && query === REDUCED_MOTION_QUERY,
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
    }));
  };

  /** Scrolls the log up, lets a new reply arrive, and clicks Jump to latest; returns the scrollTo spy. */
  const jumpAfterNewReply = async (reduce: boolean): Promise<Mock> => {
    stubReducedMotion(reduce);
    const readTranscript = vi
      .fn()
      .mockResolvedValueOnce({ items, next: 100, reset: false, dropped: 0, found: true })
      .mockResolvedValue({
        items: [{ kind: "assistant", id: "n", at: null, text: "A newer reply" }],
        next: 101,
        reset: false,
        dropped: 0,
        found: true,
      });
    const store = testStore({ api: fakeApi({ readTranscript }) });
    renderWithStore(
      <ConversationView sessionId="s1" workspaceId={null} status="idle" detail={null} onShowTerminal={vi.fn()} />,
      store,
    );
    const log = await screen.findByRole("log", { name: "Conversation" });
    Object.defineProperties(log, {
      scrollHeight: { value: 1000, configurable: true },
      clientHeight: { value: 100, configurable: true },
    });
    const scrollTo = vi.fn();
    Object.defineProperty(log, "scrollTo", { value: scrollTo, configurable: true });
    fireEvent.scroll(log);
    await screen.findByText("A newer reply", undefined, { timeout: 3000 });
    await userEvent.click(await screen.findByRole("button", { name: "Jump to latest" }));
    return scrollTo;
  };

  it("scrolls with behavior auto when the reader prefers reduced motion", async () => {
    const scrollTo = await jumpAfterNewReply(true);
    expect(scrollTo).toHaveBeenCalledWith({ top: 1000, behavior: "auto" });
  });

  it("scrolls smoothly when the reader doesn't prefer reduced motion", async () => {
    const scrollTo = await jumpAfterNewReply(false);
    expect(scrollTo).toHaveBeenCalledWith({ top: 1000, behavior: "smooth" });
  });
});

describe("ConversationView stays on the latest message", () => {
  it("keeps following when its pane shrinks, instead of reading the browser's scroll event as scrolling up", async () => {
    const readTranscript = vi.fn().mockResolvedValue({ items, next: 100, reset: false, dropped: 0, found: true });
    renderWithStore(
      <ConversationView sessionId="s1" workspaceId={null} status="idle" detail={null} onShowTerminal={vi.fn()} />,
      testStore({ api: fakeApi({ readTranscript }) }),
    );
    const log = await screen.findByRole("log", { name: "Conversation" });
    let top = 0;
    let client = 200;
    Object.defineProperties(log, {
      scrollHeight: { value: 1000, configurable: true },
      clientHeight: { get: () => client, configurable: true },
      scrollTop: { get: () => top, set: (value: number) => void (top = value), configurable: true },
    });
    top = 800;
    fireEvent.scroll(log);
    // The pane gets shorter: the browser nudges scrollTop and fires a scroll event nobody caused.
    client = 112;
    top = 800;
    fireEvent.scroll(log);
    expect(top).toBe(1000);
    expect(screen.queryByRole("button", { name: "Jump to latest" })).not.toBeInTheDocument();
  });
});

describe("ConversationView messages and approvals", () => {
  const messageItem: ConversationItem = {
    kind: "message",
    id: "mi",
    at: null,
    direction: "in",
    from: "parent plan-1",
    messageKind: "instruction",
    messageId: "m-1",
    text: "Use the cache",
  };
  const outItem: ConversationItem = { ...messageItem, id: "mo", direction: "out", from: "person", messageKind: "answer", text: "Done it" };
  const approval = {
    id: "m-9",
    seq: 9,
    thread: "m-9",
    replyTo: null,
    kind: "approval_request",
    from: { kind: "agent", workspace: "w1", environment: "" },
    to: { kind: "person", workspace: "", environment: "" },
    subject: "Edit a.go",
    body: "",
    data: { tool: "Edit", input: "{\"file\":\"a.go\"}", request_id: "r1" } as { tool: string; input: string; request_id: string; input_clipped?: boolean },
    options: [],
    decision: null,
    state: "delivered",
    createdAt: "2026-12-08T10:00:00Z",
    expiresAt: null,
  };
  const renderRunner = (list: readonly ConversationItem[], mail: readonly (typeof approval)[] = []) => {
    const api = fakeApi({
      readTranscript: vi.fn().mockResolvedValue({ items: list, next: 100, reset: false, dropped: 0, found: true }),
      mailList: vi.fn().mockResolvedValue(mail),
    });
    renderWithStore(
      <ConversationView sessionId="s1" workspaceId="w1" status="idle" detail={null} onShowTerminal={vi.fn()} mailWorkspaceId="w1" />,
      testStore({ api }),
    );
    return api;
  };

  it("labels a message row with its direction, sender and kind", async () => {
    renderRunner([messageItem, outItem]);
    const incoming = await screen.findByRole("group", { name: "Message from parent plan-1" });
    expect(incoming).toHaveTextContent("instruction");
    expect(incoming).toHaveTextContent("Use the cache");
    const outgoing = screen.getByRole("group", { name: "Message to person" });
    expect(outgoing).toHaveTextContent("Done it");
  });

  it("heads a message row with its direction, sender and kind", async () => {
    renderRunner([messageItem, outItem]);
    const incoming = await screen.findByRole("group", { name: "Message from parent plan-1" });
    expect(incoming).toHaveTextContent("From parent plan-1 · instruction");
    expect(screen.getByRole("group", { name: "Message to person" })).toHaveTextContent("To person · answer");
  });

  it("disables both buttons while a decision is being sent, and sends it once", async () => {
    const api = renderRunner([], [approval]);
    vi.mocked(api.mailReply).mockImplementation(() => new Promise(() => undefined));
    const allow = await screen.findByRole("button", { name: "Allow" });
    await userEvent.click(allow);
    expect(allow).toBeDisabled();
    expect(screen.getByRole("button", { name: "Deny" })).toBeDisabled();
    await userEvent.setup({ pointerEventsCheck: 0 }).click(allow);
    expect(api.mailReply).toHaveBeenCalledTimes(1);
  });

  it("shows an approval card and allows it", async () => {
    const api = renderRunner([], [approval]);
    const card = await screen.findByRole("group", { name: "Approval requested" });
    expect(card).toHaveTextContent("Edit");
    expect(card).toHaveTextContent("a.go");
    await userEvent.click(screen.getByRole("button", { name: "Allow" }));
    expect(api.mailReply).toHaveBeenCalledWith("m-9", "", true);
  });

  // The parent's list holds its child's request and never the decision, which goes from the person to the child.
  it.each([
    ["Allow", () => Promise.resolve({ id: "m-10", seq: 10, thread: "m-9", kind: "decision", state: "queued", duplicate: false })],
    ["Deny", () => Promise.resolve({ id: "m-10", seq: 10, thread: "m-9", kind: "decision", state: "queued", duplicate: false })],
    ["Allow", () => Promise.reject({ code: "already_answered", message: "decided already" })],
  ])("removes the parent's card after %s, though the list still holds the request", async (button, answer) => {
    const request = { ...approval, from: { kind: "agent", workspace: "child", environment: "" }, to: { kind: "agent", workspace: "w1", environment: "" } };
    const api = renderRunner([], [request]);
    vi.mocked(api.mailReply).mockImplementation(answer);
    await userEvent.click(await screen.findByRole("button", { name: button }));
    await vi.waitFor(() => expect(screen.queryByRole("group", { name: "Approval requested" })).not.toBeInTheDocument());
  });

  it("keeps the card when the decision could not be sent", async () => {
    const api = renderRunner([], [approval]);
    vi.mocked(api.mailReply).mockRejectedValue({ code: "daemon_unavailable", message: "no daemon" });
    await userEvent.click(await screen.findByRole("button", { name: "Allow" }));
    await vi.waitFor(() => expect(screen.getByRole("button", { name: "Allow" })).toBeEnabled());
    expect(screen.getByRole("group", { name: "Approval requested" })).toBeInTheDocument();
  });

  it("denies an approval", async () => {
    const api = renderRunner([], [approval]);
    await userEvent.click(await screen.findByRole("button", { name: "Deny" }));
    expect(api.mailReply).toHaveBeenCalledWith("m-9", "", false);
  });

  it("offers only Deny for an approval whose input was cut, and says so", async () => {
    const api = renderRunner([], [{ ...approval, data: { ...approval.data, input_clipped: true } }]);
    const card = await screen.findByRole("group", { name: "Approval requested" });
    expect(card).toHaveTextContent("The input was cut, so this request can't be allowed.");
    expect(card).toHaveTextContent("a.go");
    expect(screen.queryByRole("button", { name: "Allow" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Deny" }));
    expect(api.mailReply).toHaveBeenCalledWith("m-9", "", false);
  });

  it("says nothing about a cut for a whole input", async () => {
    renderRunner([], [{ ...approval, data: { ...approval.data, input_clipped: false } }]);
    const card = await screen.findByRole("group", { name: "Approval requested" });
    expect(card).not.toHaveTextContent("was cut");
    expect(screen.getByRole("button", { name: "Allow" })).toBeInTheDocument();
  });

  it("lets the keyboard scroll a long approval input, all of it shown", async () => {
    const input = `${"x".repeat(64 * 1024)}END`;
    renderRunner([], [{ ...approval, data: { ...approval.data, input } }]);
    const box = await screen.findByRole("region", { name: "Tool input" });
    expect(box).toHaveAttribute("tabindex", "0");
    expect(box.textContent).toBe(input);
  });

  it("shows no card for an answered approval", async () => {
    renderRunner([messageItem], [{ ...approval, state: "answered" }]);
    await screen.findByText("Use the cache");
    expect(screen.queryByRole("group", { name: "Approval requested" })).not.toBeInTheDocument();
  });

  it("reads only the open mail of the runner's workspace", async () => {
    const api = renderRunner([messageItem]);
    await vi.waitFor(() => expect(api.mailList).toHaveBeenCalled());
    expect(api.mailList).toHaveBeenCalledWith("w1", "local", true);
  });

  it("shows the message box for a runner", async () => {
    renderRunner([messageItem]);
    expect(await screen.findByRole("textbox", { name: "Message" })).toBeInTheDocument();
  });

  const queued = {
    ...approval,
    id: "m-q",
    seq: 3,
    kind: "instruction",
    from: { kind: "person", workspace: "", environment: "" },
    to: { kind: "agent", workspace: "w1", environment: "" },
    subject: "",
    body: "Please rebase",
    data: null,
    state: "queued",
  };
  const arrivedItem: ConversationItem = {
    kind: "message",
    id: "row-q",
    at: null,
    direction: "in",
    from: "person",
    messageKind: "instruction",
    messageId: "m-q",
    text: "Please rebase",
  };

  it("shows a queued message as a pending row, and the transcript row replaces it once delivered", async () => {
    const readTranscript = vi
      .fn()
      .mockResolvedValueOnce({ items: [], next: 1, reset: false, dropped: 0, found: true })
      .mockResolvedValue({ items: [arrivedItem], next: 2, reset: false, dropped: 0, found: true });
    const mailList = vi.fn().mockResolvedValueOnce([queued]).mockResolvedValue([{ ...queued, state: "delivered" }]);
    const api = fakeApi({ readTranscript, mailList });
    renderWithStore(
      <ConversationView sessionId="s1" workspaceId="w1" status="idle" detail={null} onShowTerminal={vi.fn()} mailWorkspaceId="w1" />,
      testStore({ api }),
    );
    const pending = await screen.findByRole("group", { name: "Pending message to w1" });
    expect(pending).toHaveTextContent("Please rebase");
    expect(pending).toHaveTextContent("queued");
    expect(await screen.findByRole("group", { name: "Message from person" })).toBeInTheDocument();
    expect(screen.queryByRole("group", { name: "Pending message to w1" })).not.toBeInTheDocument();
  });

  it("shows the offline banner and disables the message box with a hint when the watch says daemon_unavailable", async () => {
    const mailWatch = vi.fn().mockRejectedValue({ code: "daemon_unavailable", message: "no daemon" });
    const api = fakeApi({
      readTranscript: vi.fn().mockResolvedValue({ items: [messageItem], next: 100, reset: false, dropped: 0, found: true }),
      mailWatch,
      // `ws message list` reads through the daemon too, so it fails while the daemon is down.
      mailList: vi.fn().mockRejectedValue({ code: "daemon_unavailable", message: "no daemon" }),
    });
    renderWithStore(
      <ConversationView sessionId="s1" workspaceId="w1" status="idle" detail={null} onShowTerminal={vi.fn()} mailWorkspaceId="w1" />,
      testStore({ api }),
    );
    expect(await screen.findByText(/the ws daemon is not running/i)).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Message" })).toBeDisabled();
    expect(screen.getByText("The mailbox is offline: start the ws daemon, then send your message.")).toBeInTheDocument();
  });

  it("watches the runner's mailbox from the start", async () => {
    const api = renderRunner([messageItem]);
    await vi.waitFor(() => expect(api.mailWatch).toHaveBeenCalledWith("w1", "local", 0, expect.any(Function)));
  });

  it("shows no message box and reads no mail without a mail workspace", async () => {
    const readTranscript = vi.fn().mockResolvedValue({ items, next: 100, reset: false, dropped: 0, found: true });
    const api = fakeApi({ readTranscript });
    renderWithStore(<ConversationView sessionId="s1" workspaceId={null} status="idle" detail={null} onShowTerminal={vi.fn()} />, testStore({ api }));
    await screen.findByText("Fix the login");
    expect(screen.queryByRole("textbox", { name: "Message" })).not.toBeInTheDocument();
    expect(api.mailList).not.toHaveBeenCalled();
  });
});
