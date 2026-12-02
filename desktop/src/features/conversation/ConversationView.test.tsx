import { fireEvent, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { ConversationItem, Status } from "../../api";
import { fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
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
});
