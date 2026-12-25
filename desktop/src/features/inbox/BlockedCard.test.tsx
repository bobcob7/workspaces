import { act, fireEvent, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Api, FeedBlocked, FeedItem } from "../../api";
import { entry, fakeApi, feedItem, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { fetchEntries } from "../agents/agentsSlice";
import { BlockedCard } from "./BlockedCard";
import { InboxPane } from "./InboxPane";
import { fetchFeed, itemOpened } from "./inboxSlice";

const ID = "m-01ARZ3NDEKTSV4RRFFQ69G5FAV";
const SHA = "a".repeat(64);

/** jsdom lays nothing out: the box is 100 high, and the command ends at `commandEnd`. */
let commandEnd = 50;
let boxHeight = 100;

beforeEach(() => {
  commandEnd = 50;
  boxHeight = 100;
  vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
    const isCommand = this.getAttribute("aria-label") === "Blocked command";
    return { top: 0, bottom: isCommand ? commandEnd : boxHeight, height: isCommand ? commandEnd : boxHeight } as DOMRect;
  });
});

afterEach(() => {
  vi.restoreAllMocks();
});

const blocked = (overrides: Partial<FeedBlocked> = {}): FeedBlocked => ({
  tool: "Bash",
  command: "git push --force",
  command_sha256: SHA,
  reason: "It rewrites the remote branch.",
  allow: true,
  allow_refused: "",
  delivery: "",
  held_reason: "",
  question: "",
  answer: "",
  ...overrides,
});

const item = (overrides: Partial<FeedItem> = {}, of: Partial<FeedBlocked> = {}): FeedItem =>
  feedItem({ type: "blocked_action", title: "Action blocked", body: "", blocked: blocked(of), ...overrides });

const show = (shown: FeedItem, api: Partial<Api> = {}) => {
  const calls = fakeApi(api);
  const store = testStore({ api: calls });
  const view = renderWithStore(<BlockedCard item={shown} />, store);
  return { store, view, api: calls };
};

const allowButton = (): HTMLElement => screen.getByRole("button", { name: "Allow this action" });
const command = (): HTMLElement => screen.getByLabelText("Blocked command");
const details = (): HTMLElement => screen.getByRole("group", { name: "Details" });

describe("BlockedCard", () => {
  it("sends the hash that came with the command shown", async () => {
    const { api } = show(item());
    await userEvent.click(allowButton());
    expect(api.feedAllow).toHaveBeenCalledWith(ID, SHA);
    expect(await screen.findByText("You allowed this action.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Allow this action" })).not.toBeInTheDocument();
  });

  it("shows the reason, and the agent's last question with the answer", () => {
    show(item({}, { question: "Push to main?", answer: "Not yet" }));
    expect(screen.getByText("It rewrites the remote branch.")).toBeInTheDocument();
    expect(screen.getByText("Push to main?")).toBeInTheDocument();
    expect(screen.getByText("Not yet")).toBeInTheDocument();
  });

  it("stays inactive until the end of a command that scrolls has been reached", () => {
    commandEnd = 4000;
    show(item({}, { command: `ls${"\n".repeat(200)}rm -rf /` }));
    expect(command().textContent).toBe(`ls${"\n".repeat(200)}rm -rf /`);
    expect(allowButton()).toBeDisabled();
    expect(screen.getByText("Scroll to the end of the command to allow it.")).toBeInTheDocument();
    commandEnd = 300;
    fireEvent.scroll(details());
    expect(allowButton()).toBeDisabled();
    commandEnd = 100;
    fireEvent.scroll(details());
    expect(allowButton()).toBeEnabled();
  });

  it("doesn't count a jump past the end of the command, to what follows it", () => {
    commandEnd = 4000;
    show(item());
    commandEnd = -300;
    fireEvent.scroll(details());
    expect(allowButton()).toBeDisabled();
  });

  it("keeps a 32 KiB command with one long line whole", () => {
    commandEnd = 4000;
    const long = `${"x".repeat(32000)}\n${"y".repeat(767)}`;
    show(item({}, { command: long }));
    expect(command().textContent).toBe(long);
    expect(allowButton()).toBeDisabled();
  });

  it("is inactive while the card is not on the screen, and looks again when the window changes", () => {
    boxHeight = 0;
    commandEnd = 0;
    show(item());
    expect(allowButton()).toBeDisabled();
    boxHeight = 100;
    commandEnd = 50;
    act(() => void window.dispatchEvent(new Event("resize")));
    expect(allowButton()).toBeEnabled();
  });

  it("is inactive for a cut item, and without a hash", () => {
    const { view } = show(item({ truncated: true }));
    expect(allowButton()).toBeDisabled();
    expect(screen.queryByLabelText("Blocked command")).not.toBeInTheDocument();
    view.unmount();
    show(item({}, { command_sha256: undefined }));
    expect(allowButton()).toBeDisabled();
  });

  it("names a hidden character", () => {
    show(item({}, { command: "echo \u202Egnp.exe" }));
    expect(command().textContent).toBe("echo U+202Egnp.exe");
  });

  it.each([
    ["blocked_again", "It was blocked again after you allowed it. Open the session to decide there."],
    ["not_bash", "Only a shell command can be allowed from here. Open the session to decide there."],
    ["subagent", "A subagent ran this, so it can't be allowed from here. Open the session to decide there."],
    ["too_long", "The command is too long to show whole, so it can't be allowed from here. Open the session to decide there."],
    ["hidden_characters", "The command has hidden characters, so it can't be allowed from here. Open the session to decide there."],
    ["no_reviewer", "Claude Code couldn't check this action, so it can't be allowed from here. Open the session to decide there."],
    ["something_new", "It can't be allowed from here. Open the session to decide there."],
  ])("says why %s can't be allowed, and offers no button", (reason, text) => {
    show(item({}, { allow: false, allow_refused: reason }));
    expect(screen.getByText(text)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Allow this action" })).not.toBeInTheDocument();
  });

  it("says that an approval is held, and why, with no second button", () => {
    show(item({}, { delivery: "held", held_reason: "Claude is showing a dialog." }));
    expect(screen.getByText("Not delivered yet")).toBeInTheDocument();
    expect(screen.getByText("Claude is showing a dialog.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Allow this action" })).not.toBeInTheDocument();
  });

  it("offers the button again once ws gives up on a waiting approval", async () => {
    const store = testStore();
    const feed = (delivery: string, request: string) =>
      store.dispatch(fetchFeed.fulfilled({ status: "ready", items: [item({}, { delivery })] }, request));
    feed("", "req");
    store.dispatch(itemOpened(ID));
    renderWithStore(<InboxPane />, store);
    await userEvent.click(allowButton());
    act(() => void feed("held", "req2"));
    act(() => void feed("", "req3"));
    expect(await screen.findByRole("button", { name: "Allow this action" })).toBeEnabled();
  });

  it("says why an approval was refused", async () => {
    show(item(), { feedAllow: vi.fn(async () => Promise.reject({ code: "not_a_question", message: "a newer action was blocked" })) });
    await userEvent.click(allowButton());
    expect(await screen.findByText("Couldn't allow the action: a newer action was blocked")).toBeInTheDocument();
    expect(allowButton()).toBeEnabled();
  });

  it("opens the agent's terminal and attaches", async () => {
    const store = testStore({ api: fakeApi({ listEntries: vi.fn(async () => ({ entries: [entry({ workspaceId: "fix-login" })], warnings: [] })) }) });
    await store.dispatch(fetchEntries());
    renderWithStore(<BlockedCard item={item()} />, store);
    await userEvent.click(screen.getByRole("button", { name: "Open session" }));
    expect(store.getState().ui.agentView).toBe("terminal");
    expect(store.getState().terminals.items).toHaveLength(1);
  });

  it("takes the command from the whole item, and what waits from the feed", async () => {
    const whole = item({}, { question: "Long question" });
    const store = testStore({ api: fakeApi({ feedItem: vi.fn(async () => whole) }) });
    const cut = item({ truncated: true }, { question: "Long" });
    store.dispatch(fetchFeed.fulfilled({ status: "ready", items: [cut] }, "req"));
    store.dispatch(itemOpened(ID));
    renderWithStore(<InboxPane />, store);
    expect(await screen.findByText("Long question")).toBeInTheDocument();
    act(() => void store.dispatch(fetchFeed.fulfilled({ status: "ready", items: [item({ truncated: true }, { delivery: "held" })] }, "req2")));
    expect(await screen.findByText("Not delivered yet")).toBeInTheDocument();
  });
});
