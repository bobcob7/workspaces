import { act, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Api, FeedItem } from "../../api";
import { fakeApi, feedItem, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { InboxPane } from "./InboxPane";
import { fetchFeed, itemOpened } from "./inboxSlice";

const ID = "m-01ARZ3NDEKTSV4RRFFQ69G5FAV";

const open = (items: readonly FeedItem[], api: Partial<Api> = {}) => {
  const store = testStore({ api: fakeApi(api) });
  store.dispatch(fetchFeed.fulfilled({ status: "ready", items }, "req"));
  store.dispatch(itemOpened(ID));
  renderWithStore(<InboxPane />, store);
  return store;
};

describe("InboxPane", () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it("says that a linked item which ws no longer has is gone", async () => {
    open([], { feedItem: vi.fn(async () => Promise.reject({ code: "no_message", message: "no item" })) });
    expect(await screen.findByRole("heading", { name: "This item is no longer here" })).toBeInTheDocument();
  });

  it("shows an item the feed left out", async () => {
    const closed = feedItem({ title: "Old question", open: false, closed: "withdrawn" });
    open([], { feedItem: vi.fn(async () => closed) });
    expect(await screen.findByRole("heading", { name: "Old question" })).toBeInTheDocument();
  });

  it("offers to try again when a left-out item can't be loaded", async () => {
    const call = vi.fn(async () => feedItem({ title: "Old question" })).mockRejectedValueOnce({ code: "daemon_unavailable", message: "down" });
    open([], { feedItem: call });
    await userEvent.click(await screen.findByRole("button", { name: "Retry" }));
    expect(await screen.findByRole("heading", { name: "Old question" })).toBeInTheDocument();
  });

  it("takes what a large feed left out of an open item from the whole item", async () => {
    const whole = feedItem({ body: "Which one?", options: ["This", "That"] });
    open([{ ...whole, body: "", options: [], truncated: true }], { feedItem: vi.fn(async () => whole) });
    expect(await screen.findByRole("button", { name: "That" })).toBeEnabled();
    expect(screen.getByText("Which one?")).toBeInTheDocument();
  });

  it("reads the whole item again for a cut answer that arrives later", async () => {
    const asked = feedItem({ body: "Long", truncated: true });
    const answer = { text: "All of it, to the end", at: "2026-10-18T09:00:00Z", by: "person", delivery: "held", held_reason: "Claude is busy." };
    const whole = { ...asked, truncated: false };
    const call = vi
      .fn(async (): Promise<FeedItem> => ({ ...whole, open: false, closed: "answered", answer }))
      .mockResolvedValueOnce(whole);
    const store = open([asked], { feedItem: call });
    expect(await screen.findByText("Long")).toBeInTheDocument();
    const cut: FeedItem = { ...asked, open: false, closed: "answered", answer: { ...answer, text: "All of it" } };
    act(() => void store.dispatch(fetchFeed.fulfilled({ status: "ready", items: [cut] }, "req2")));
    expect(await screen.findByText("All of it, to the end")).toBeInTheDocument();
    expect(screen.getByText("Claude is busy.")).toBeInTheDocument();
    expect(call).toHaveBeenCalledTimes(2);
  });

  it("never marks a child's item read", () => {
    vi.useFakeTimers();
    const feedRead = vi.fn(async () => ({ marked: 1, warnings: [] }));
    open([feedItem({ type: "message", via: "child" })], { feedRead });
    act(() => void vi.advanceTimersByTime(5000));
    expect(feedRead).not.toHaveBeenCalled();
  });

  it("loads a cut body in full before the buttons are active", async () => {
    let finish: (item: FeedItem) => void = () => undefined;
    const feedItemCall = vi.fn(() => new Promise<FeedItem>((resolve) => (finish = resolve)));
    const cut = feedItem({ body: "The start", truncated: true, options: ["Yes"] });
    open([cut], { feedItem: feedItemCall });
    expect(screen.getByRole("button", { name: "Yes" })).toBeDisabled();
    await act(async () => finish({ ...cut, body: "The start and the end", truncated: false }));
    expect(screen.getByText("The start and the end")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Yes" })).toBeEnabled();
    expect(feedItemCall.mock.calls).toEqual([[ID]]);
  });

  it("offers to load a cut body again after a failure", async () => {
    const cut = feedItem({ truncated: true, options: ["Yes"] });
    const feedItemCall = vi.fn(async () => ({ ...cut, truncated: false })).mockRejectedValueOnce({ code: "internal", message: "no" });
    open([cut], { feedItem: feedItemCall });
    await userEvent.click(await screen.findByRole("button", { name: "Retry" }));
    expect(await screen.findByRole("button", { name: "Yes" })).toBeEnabled();
  });

  it("sends the answer for the open item", async () => {
    const feedAnswer = vi.fn(async () => undefined as never);
    open([feedItem({ options: ["Yes"] })], { feedAnswer });
    await userEvent.click(screen.getByRole("button", { name: "Yes" }));
    expect(feedAnswer.mock.calls).toEqual([[ID, "Yes"]]);
  });

  it("reads the other answer after already_answered", async () => {
    const item = feedItem({ options: ["Yes"] });
    const other: FeedItem = {
      ...item,
      open: false,
      closed: "answered",
      answer: { text: "No", at: "2026-10-18T09:00:00Z", by: "person", delivery: "read", held_reason: "" },
    };
    open([item], {
      feedAnswer: vi.fn(async () => Promise.reject({ code: "already_answered", message: "gone" })),
      feedItem: vi.fn(async () => other),
      feedGet: vi.fn(async () => ({ status: "ready" as const, items: [other] })),
    });
    await userEvent.click(screen.getByRole("button", { name: "Yes" }));
    expect(await screen.findByText(/already answered: No\./)).toBeInTheDocument();
  });

  it("marks a message read once it has been shown for 1 s", () => {
    vi.useFakeTimers();
    const feedRead = vi.fn(async () => ({ marked: 1, warnings: [] }));
    open([feedItem({ type: "message" })], { feedRead });
    act(() => void vi.advanceTimersByTime(999));
    expect(feedRead).not.toHaveBeenCalled();
    act(() => void vi.advanceTimersByTime(1));
    expect(feedRead.mock.calls).toEqual([[[ID]]]);
  });

  it("does not mark a question read", () => {
    vi.useFakeTimers();
    const feedRead = vi.fn(async () => ({ marked: 1, warnings: [] }));
    open([feedItem()], { feedRead });
    act(() => void vi.advanceTimersByTime(5000));
    expect(feedRead).not.toHaveBeenCalled();
  });
});
