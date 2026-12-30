import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { Api, Entry, FeedAnswer, FeedBlocked, FeedItem } from "../../api";
import { entry, fakeApi, feedItem, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { fetchEntries } from "../agents/agentsSlice";
import { BlockedCard } from "./BlockedCard";
import { hasTerminal } from "./openSession";
import { QuestionCard } from "./QuestionCard";
import { UntrustedCard } from "./UntrustedCard";

/** The rows of the feed's table in the design's section 4, for each kind of agent. */
const kinds = [
  { runner: "", terminal: true },
  { runner: "claude", terminal: true },
  { runner: "claude-headless", terminal: false },
  { runner: "ws", terminal: false },
];

const ENDED = "This agent has ended. It won't see an answer.";
const UNREAD = "This agent has ended. It won't see your answer.";

const listed = (runner: string): Entry => entry({ runner: runner === "" ? "claude" : (runner as Entry["runner"]) });

const storeWith = (runner: string, api: Partial<Api> = {}) => {
  const calls = fakeApi(api);
  const store = testStore({ api: calls });
  store.dispatch(fetchEntries.fulfilled({ entries: [listed(runner)], warnings: [] }, "req"));
  return { store, api: calls };
};

const question = (item: FeedItem, store = testStore()) =>
  renderWithStore(<QuestionCard item={item} onAnswer={vi.fn(async () => undefined)} />, store);

const answer = (delivery: FeedAnswer["delivery"]): FeedAnswer => ({
  text: "Wait",
  at: "2026-10-18T08:13:00Z",
  by: "person",
  delivery,
  held_reason: "",
});

const answered = (runner: string, delivery: FeedAnswer["delivery"], agentEnded: boolean): FeedItem =>
  feedItem({ runner, agentEnded, open: false, closed: "answered", answer: answer(delivery) });

const blocked = (overrides: Partial<FeedBlocked> = {}): FeedBlocked => ({
  tool: "Bash",
  command: "git push --force",
  command_sha256: "a".repeat(64),
  reason: "It rewrites the remote branch.",
  allow: false,
  allow_refused: "no_terminal",
  delivery: "",
  held_reason: "",
  question: "",
  answer: "",
  ...overrides,
});

describe.each(kinds)("an item of a $runner agent", ({ runner, terminal }) => {
  const label = terminal ? "Open session" : "Open agent";

  it("has a terminal only for Claude Code", () => {
    expect(hasTerminal(runner)).toBe(terminal);
  });

  it("offers no answer to the question of an ended agent, only Dismiss", async () => {
    const { store, api } = storeWith(runner);
    const item = feedItem({ runner, agentEnded: true, options: ["Yes", "Wait"] });
    question(item, store);
    expect(screen.getByRole("status")).toHaveTextContent(ENDED);
    expect(screen.queryByRole("button", { name: "Yes" })).not.toBeInTheDocument();
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Send" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(api.feedRead).toHaveBeenCalledWith([item.id]);
  });

  it("keeps typed text, disabled, and says it wasn't sent", () => {
    const { store } = storeWith(runner);
    const item = feedItem({ runner, agentEnded: true });
    store.dispatch({ type: "inbox/draftChanged", payload: { id: item.id, text: "Rebase first" } });
    question(item, store);
    expect(screen.getByRole("status")).toHaveTextContent(`${ENDED} Your text wasn't sent.`);
    expect(screen.getByRole("textbox", { name: "Your answer" })).toHaveValue("Rebase first");
    expect(screen.getByRole("textbox", { name: "Your answer" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Send" })).toBeDisabled();
  });

  it("keeps the card and shows why when Dismiss fails", async () => {
    const { store } = storeWith(runner, { feedRead: vi.fn(async () => Promise.reject({ code: "internal", message: "daemon is down" })) });
    question(feedItem({ runner, agentEnded: true }), store);
    await userEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(screen.getByRole("status")).toHaveTextContent("Couldn't dismiss the question: daemon is down");
    expect(screen.getByRole("status")).toHaveTextContent(ENDED);
    expect(screen.getByRole("button", { name: "Dismiss" })).toBeEnabled();
  });

  it("says a dismissed question was dismissed", () => {
    question(feedItem({ runner, agentEnded: true, open: false, closed: "read" }));
    expect(screen.getByRole("status")).toHaveTextContent("You dismissed this question.");
    expect(screen.queryByText(ENDED)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Dismiss" })).not.toBeInTheDocument();
  });

  it.each(["waiting", "held"] as const)("says an ended agent won't see a %s answer", (delivery) => {
    // Listed, so a button to open it would show if the card offered one.
    question(answered(runner, delivery, true), storeWith(runner).store);
    expect(screen.queryByRole("button", { name: label })).not.toBeInTheDocument();
    expect(screen.getByRole("status")).toHaveTextContent("You answered Wait");
    expect(screen.getByRole("status")).toHaveTextContent(UNREAD);
    expect(screen.queryByText(/yet/)).not.toBeInTheDocument();
  });

  it("says nothing of the end once the answer was read", () => {
    question(answered(runner, "read", true));
    expect(screen.queryByText(UNREAD)).not.toBeInTheDocument();
    expect(screen.queryByText(/yet/)).not.toBeInTheDocument();
  });

  it("says a live agent hasn't picked the answer up yet", () => {
    question(answered(runner, "waiting", false));
    expect(screen.getByText("Not picked up yet")).toBeInTheDocument();
    expect(screen.queryByText(UNREAD)).not.toBeInTheDocument();
  });

  it(`opens it with ${label}`, async () => {
    const { store, api } = storeWith(runner);
    renderWithStore(<BlockedCard item={feedItem({ type: "blocked_action", runner, blocked: blocked() })} />, store);
    await userEvent.click(screen.getByRole("button", { name: label }));
    expect(store.getState().ui).toMatchObject({
      section: "agents",
      selectedKey: "fix-login",
      agentView: terminal ? "terminal" : "conversation",
    });
    expect(store.getState().terminals.items).toHaveLength(terminal ? 1 : 0);
    expect(api.feedRead).not.toHaveBeenCalled();
  });

  it("says a blocked agent has ended, with no advice to message it, only Dismiss", () => {
    const { store } = storeWith(runner);
    const item = feedItem({ type: "blocked_action", runner, agentEnded: true, blocked: blocked() });
    renderWithStore(<BlockedCard item={item} />, store);
    expect(screen.getByRole("status")).toHaveTextContent("This agent has ended.");
    expect(screen.queryByText(/Send the agent a message/)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: label })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Dismiss" })).toBeEnabled();
  });

  it("labels the button of an untrusted folder for it", () => {
    const { store } = storeWith(runner);
    const item = feedItem({ type: "untrusted", runner, untrusted: { directory: "/w", reason: "r" } });
    renderWithStore(<UntrustedCard item={item} />, store);
    expect(screen.getByRole("button", { name: terminal ? "Open terminal" : "Open agent" })).toBeInTheDocument();
  });

  it("says why a blocked action can't be allowed", () => {
    const { store } = storeWith(runner);
    renderWithStore(<BlockedCard item={feedItem({ type: "blocked_action", runner, blocked: blocked() })} />, store);
    expect(
      screen.getByText("This agent has no terminal, so the action can't be allowed from here. Send the agent a message to tell it what to do."),
    ).toBeInTheDocument();
    expect(screen.queryByText(/Open the session to decide there/)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Allow this action" })).not.toBeInTheDocument();
  });
});
