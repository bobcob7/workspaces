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
