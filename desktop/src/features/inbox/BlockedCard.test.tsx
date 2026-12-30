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
    const waiting = vi.fn(async () => ({ status: "ready" as const, items: [item({}, { delivery: "waiting" })] }));
    const api = fakeApi({ feedGet: waiting });
    const store = testStore({ api });
    store.dispatch(fetchFeed.fulfilled({ status: "ready", items: [item()] }, "req"));
    store.dispatch(itemOpened(ID));
    renderWithStore(<InboxPane />, store);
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
    ["unreadable_record", "ws couldn't read this agent's session record, so it can't be allowed from here. Open the session to decide there."],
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

  it("gives no refusal for an approval that waits while it can't be offered", () => {
    show(item({}, { allow: false, delivery: "waiting" }));
    expect(screen.getByText("Not typed yet")).toBeInTheDocument();
    expect(screen.queryByText(/can't be allowed from here/)).not.toBeInTheDocument();
  });

  const unsure: Partial<FeedBlocked> = {
    allow: false,
    allow_refused: "maybe_sent",
    delivery: "held",
    held_reason: "it may have been typed already: the session stopped",
  };

  it("tells the person to check the session when the approval may have reached Claude", async () => {
    const { api } = show(item({}, unsure));
    expect(screen.getByText(/may already have reached Claude.*Check the session before doing anything/)).toBeInTheDocument();
    expect(screen.getByText("it may have been typed already: the session stopped")).toBeInTheDocument();
    expect(screen.queryByText("You allowed this action.")).not.toBeInTheDocument();
    expect(screen.queryByText("Not delivered yet")).not.toBeInTheDocument();
    expect(screen.queryByText(/It can't be allowed from here/)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Allow this action" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(api.feedRead).toHaveBeenCalledWith([ID]);
  });

  it("takes from the feed, over the whole item read before, that an approval may have reached Claude", async () => {
    const store = testStore({ api: fakeApi({ feedItem: vi.fn(async () => item()) }) });
    store.dispatch(fetchFeed.fulfilled({ status: "ready", items: [item({ truncated: true })] }, "req"));
    store.dispatch(itemOpened(ID));
    renderWithStore(<InboxPane />, store);
    expect(await screen.findByRole("button", { name: "Allow this action" })).toBeInTheDocument();
    act(() => void store.dispatch(fetchFeed.fulfilled({ status: "ready", items: [item({ truncated: true }, unsure)] }, "req2")));
    expect(await screen.findByText(/may already have reached Claude/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Allow this action" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Dismiss" })).toBeInTheDocument();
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

  it("offers the button again when the approval is dropped before any read showed it waiting", async () => {
    const api = fakeApi({ feedGet: vi.fn(async () => ({ status: "ready" as const, items: [item()] })) });
    const store = testStore({ api });
    store.dispatch(fetchFeed.fulfilled({ status: "ready", items: [item()] }, "req"));
    store.dispatch(itemOpened(ID));
    renderWithStore(<InboxPane />, store);
    await userEvent.click(allowButton());
    expect(api.feedAllow).toHaveBeenCalledTimes(1);
    expect(await screen.findByRole("button", { name: "Allow this action" })).toBeEnabled();
    expect(screen.queryByText("You allowed this action.")).not.toBeInTheDocument();
  });

  it("keeps saying it was allowed until the feed is read again", async () => {
    const { api } = show(item(), { feedGet: vi.fn(async () => Promise.reject({ code: "ws_failed", message: "no" })) });
    await userEvent.click(allowButton());
    expect(api.feedAllow).toHaveBeenCalledTimes(1);
    expect(await screen.findByText("You allowed this action.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Allow this action" })).not.toBeInTheDocument();
  });

  it.each([true, false])("offers no Allow on an action older than another of its workspace, open: %s", (open) => {
    const older = item({ createdAt: "2026-10-18T08:00:00Z" });
    const newer = item({ id: "m-01ARZ3NDEKTSV4RRFFQ69G5FA9", createdAt: "2026-10-18T09:00:00Z", open });
    const store = testStore();
    store.dispatch(fetchFeed.fulfilled({ status: "ready", items: [older, newer] }, "req"));
    renderWithStore(<BlockedCard item={older} />, store);
    expect(screen.getByText("A newer action was blocked since, so this one can't be allowed from here.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Allow this action" })).not.toBeInTheDocument();
    expect(screen.queryByText("Scroll to the end of the command to allow it.")).not.toBeInTheDocument();
  });

  it("allows the newest, whatever is older or in another workspace", () => {
    const shown = item({ createdAt: "2026-10-18T09:00:00Z" });
    const older = item({ id: "m-01ARZ3NDEKTSV4RRFFQ69G5FA8", createdAt: "2026-10-18T08:00:00Z" });
    const elsewhere = item({ id: "m-01ARZ3NDEKTSV4RRFFQ69G5FA9", workspace: "other", createdAt: "2026-10-18T10:00:00Z" });
    const question = feedItem({ id: "m-01ARZ3NDEKTSV4RRFFQ69G5FA7", workspace: shown.workspace, createdAt: "2026-10-18T10:00:00Z" });
    const store = testStore();
    store.dispatch(fetchFeed.fulfilled({ status: "ready", items: [older, shown, elsewhere, question] }, "req"));
    renderWithStore(<BlockedCard item={shown} />, store);
    expect(allowButton()).toBeEnabled();
    expect(screen.queryByText(/A newer action was blocked since/)).not.toBeInTheDocument();
  });

  it.each([
    ["allowed", "You allowed this action."],
    ["read", "This action is no longer waiting."],
  ] as const)("says how an action closed as %s ended, and offers nothing to decide", (closed, text) => {
    show(item({ open: false, closed }));
    expect(screen.getByText(text)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Allow this action" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Dismiss" })).not.toBeInTheDocument();
  });

  it.each([true, false])("marks the item read on Dismiss, allowable: %s", async (allow) => {
    const { api } = show(item({}, { allow }));
    await userEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(api.feedRead).toHaveBeenCalledWith([ID]);
    expect(api.feedGet).toHaveBeenCalled();
    expect(api.feedAllow).not.toHaveBeenCalled();
  });

  it("says why a dismissal failed, and keeps the button", async () => {
    show(item(), { feedRead: vi.fn(async () => Promise.reject({ code: "ws_failed", message: "the daemon is down" })) });
    await userEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(await screen.findByText("Couldn't dismiss the action: the daemon is down")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Dismiss" })).toBeEnabled();
  });

  it("offers no Dismiss while an approval waits to be typed", () => {
    show(item({}, { delivery: "waiting" }));
    expect(screen.queryByRole("button", { name: "Dismiss" })).not.toBeInTheDocument();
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
