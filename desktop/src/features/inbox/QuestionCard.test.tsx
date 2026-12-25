import { act, fireEvent, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { api, type FeedAnswer, type FeedItem } from "../../api";
import { PHONE_QUERY } from "../../styles/breakpoints";
import { entry, feedItem, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { fetchEntries } from "../agents/agentsSlice";
import { QuestionCard } from "./QuestionCard";

const originalMatchMedia = window.matchMedia;

const stubPhone = (): void => {
  window.matchMedia = ((query: string) => ({
    matches: query === PHONE_QUERY,
    media: query,
    onchange: null,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    addListener: () => undefined,
    removeListener: () => undefined,
    dispatchEvent: () => false,
  })) as typeof window.matchMedia;
};

afterEach(() => {
  window.matchMedia = originalMatchMedia;
});

const answer = (overrides: Partial<FeedAnswer> = {}): FeedAnswer => ({
  text: "Wait",
  at: "2026-10-18T08:13:00Z",
  by: "person",
  delivery: "waiting",
  held_reason: "",
  ...overrides,
});

const answered = (overrides: Partial<FeedAnswer> = {}): Partial<FeedItem> => ({
  open: false,
  closed: "answered",
  answer: answer(overrides),
});

const show = (overrides: Partial<FeedItem> = {}, onAnswer = vi.fn(async (_text: string) => undefined), store = testStore()) => {
  const item = feedItem({ options: ["Yes, merge", "Wait"], ...overrides });
  const view = renderWithStore(<QuestionCard item={item} onAnswer={onAnswer} />, store);
  return { item, onAnswer, store, view };
};

const field = (): HTMLElement => screen.getByRole("textbox", { name: "Your answer" });

describe("QuestionCard", () => {
  it("sends an option's exact text once, however often it is tapped", () => {
    const onAnswer = vi.fn(() => new Promise<undefined>(() => undefined));
    show({ options: ["  Yes,  merge "] }, onAnswer);
    const option = screen.getByRole("button", { name: /Yes, +merge/ });
    act(() => {
      option.click();
      option.click();
    });
    expect(onAnswer.mock.calls).toEqual([["  Yes,  merge "]]);
    expect(option).toBeDisabled();
    expect(field()).toBeDisabled();
    expect(screen.getByRole("button", { name: /Send/ })).toBeDisabled();
  });

  it("shows the answer and its delivery once sent, in a live region that takes the focus", async () => {
    show();
    const status = screen.getByRole("status");
    await userEvent.click(screen.getByRole("button", { name: "Wait" }));
    expect(status).toHaveTextContent("You answered Wait");
    expect(status).toHaveTextContent("Not picked up yet");
    expect(status).toHaveFocus();
    expect(screen.queryByRole("button", { name: "Yes, merge" })).not.toBeInTheDocument();
  });

  it.each([[[]], [["Yes"]]])("sends free text on Enter with options %j", async (options) => {
    const { onAnswer } = show({ options });
    await userEvent.type(field(), "after 17:00{Shift>}{Enter}{/Shift}please{Enter}");
    expect(onAnswer.mock.calls).toEqual([["after 17:00\nplease"]]);
  });

  it("adds a line on Enter on a phone, and sends with Send", async () => {
    stubPhone();
    const { onAnswer } = show();
    await userEvent.type(field(), "one{Enter}two");
    expect(onAnswer).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: "Send" }));
    expect(onAnswer.mock.calls).toEqual([["one\ntwo"]]);
  });

  it("can be answered by keyboard alone", async () => {
    const { onAnswer } = show();
    await userEvent.tab();
    expect(screen.getByRole("group", { name: "Details" })).toHaveFocus();
    await userEvent.tab();
    await userEvent.tab();
    expect(screen.getByRole("button", { name: "Wait" })).toHaveFocus();
    await userEvent.keyboard("{Enter}");
    expect(onAnswer.mock.calls).toEqual([["Wait"]]);
  });

  it("shows the other answer and keeps the text when already answered", async () => {
    const onAnswer = vi.fn(async (_text: string): Promise<undefined> => {
      throw { code: "already_answered", message: "gone" };
    });
    const { item, store, view } = show({}, onAnswer);
    await userEvent.type(field(), "Yes, after lunch{Enter}");
    expect(screen.getByRole("status")).toHaveTextContent("This question was already answered. Your text wasn't sent.");
    view.unmount();
    renderWithStore(<QuestionCard item={{ ...item, ...answered() }} onAnswer={onAnswer} />, store);
    expect(screen.getByRole("status")).toHaveTextContent("already answered: Wait. Your text wasn't sent.");
    expect(field()).toHaveValue("Yes, after lunch");
    expect(field()).toBeDisabled();
  });

  it("keeps the text and can try again after another failure", async () => {
    const onAnswer = vi.fn(async (_text: string): Promise<undefined> => {
      throw { code: "internal", message: "daemon is down" };
    });
    show({}, onAnswer);
    await userEvent.type(field(), "Yes{Enter}");
    expect(screen.getByRole("status")).toHaveTextContent("Couldn't send the answer: daemon is down");
    expect(field()).toHaveValue("Yes");
    expect(field()).toBeEnabled();
    expect(field()).toHaveFocus();
  });

  it("says that a question was withdrawn while the person typed, and keeps the text", async () => {
    const { item, store, view, onAnswer } = show();
    await userEvent.type(field(), "Rebase");
    view.unmount();
    const closed = { ...item, open: false, closed: "withdrawn" };
    renderWithStore(<QuestionCard item={closed} onAnswer={onAnswer} />, store);
    expect(screen.getByRole("status")).toHaveTextContent("Withdrawn by the agent. Your text wasn't sent.");
    expect(field()).toHaveValue("Rebase");
    expect(field()).toBeDisabled();
  });

  it("says why a held answer is not delivered, and opens the session", async () => {
    const store = testStore();
    store.dispatch(fetchEntries.fulfilled({ entries: [entry()], warnings: [] }, "req"));
    show(answered({ delivery: "held", held_reason: "Claude is showing a permission prompt." }), undefined, store);
    expect(screen.getByRole("status")).toHaveTextContent("Not delivered yet");
    expect(screen.getByRole("status")).toHaveTextContent("Claude is showing a permission prompt.");
    await userEvent.click(screen.getByRole("button", { name: "Open session" }));
    expect(store.getState().ui).toMatchObject({ section: "agents", selectedKey: "fix-login", agentView: "terminal" });
  });

  it("shows no delivery once the agent has read the answer", () => {
    show(answered({ delivery: "read" }));
    expect(screen.getByRole("status")).toHaveTextContent("You answered Wait");
    expect(screen.queryByText(/yet/)).not.toBeInTheDocument();
  });

  it("keeps its buttons disabled, and shows no cut text, while the item is cut", () => {
    show({ truncated: true, body: "Delete nothing unless" });
    expect(screen.queryByText("Delete nothing unless")).not.toBeInTheDocument();
    expect(screen.getByText("The whole text isn't loaded yet.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Wait" })).toBeDisabled();
    expect(field()).toBeDisabled();
  });

  it("shows the held reason, but not the answer, while the item is cut", () => {
    show({ truncated: true, ...answered({ text: "Yes, but only", delivery: "held", held_reason: "Claude is busy." }) });
    expect(screen.queryByText("Yes, but only")).not.toBeInTheDocument();
    expect(screen.getByRole("status")).toHaveTextContent("Not delivered yet");
    expect(screen.getByRole("status")).toHaveTextContent("Claude is busy.");
  });

  it("links to the agent and names a child's question", async () => {
    const store = testStore();
    store.dispatch(fetchEntries.fulfilled({ entries: [entry()], warnings: [] }, "req"));
    show({ via: "child", workspaceName: "t1-impl", parentName: "Fix login" }, undefined, store);
    expect(screen.getByText("Fix login hasn't answered in 10 minutes.")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Fix login's child" }));
    expect(store.getState().ui).toMatchObject({ section: "agents", selectedKey: "fix-login" });
  });

  it("shows markup, script links and hidden characters as text", () => {
    const body = "<img src=x onerror=alert(1)> [a](javascript:alert(1)) javascript:alert(1) ab\u202Ecd https://example.com/a.";
    const { view } = show({ body, options: ["o\u202Ek"] });
    expect(view.container.querySelector("img")).toBeNull();
    expect(view.container).toHaveTextContent("<img src=x onerror=alert(1)>");
    expect(view.container).toHaveTextContent("abU+202Ecd");
    expect(view.container.textContent).not.toContain("\u202E");
    expect(screen.getByRole("button", { name: "oU+202Ek" })).toBeInTheDocument();
    expect(screen.getAllByRole("link").map((link) => link.getAttribute("href"))).toEqual(["https://example.com/a"]);
  });

  it("leaves an address with a hidden character as text", () => {
    show({ body: "See https://example.com/\u202Egnp.exe and https://exa\u200Bmple.com/b now" });
    expect(screen.queryByRole("link")).not.toBeInTheDocument();
    expect(screen.getByText(/https:\/\/example\.com\/U\+202Egnp\.exe/)).toBeInTheDocument();
  });

  it("opens a link outside the app, in place of following it", () => {
    const openExternal = vi.spyOn(api, "openExternal").mockResolvedValue(undefined);
    show({ body: "See https://example.com/a." });
    expect(fireEvent.click(screen.getByRole("link"))).toBe(false);
    expect(openExternal.mock.calls).toEqual([["https://example.com/a"]]);
    openExternal.mockRestore();
  });

  it("takes 10 long options and a 32 KiB body", () => {
    const options = Array.from({ length: 10 }, (_, i) => `${i}${"o".repeat(99)}`);
    show({ options, body: "b".repeat(32 * 1024) });
    expect(screen.getByRole("group", { name: "Options" }).querySelectorAll("button")).toHaveLength(10);
  });
});
