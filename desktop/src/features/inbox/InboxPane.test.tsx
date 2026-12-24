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

  it("says that a linked item which is not in the feed is gone", () => {
    open([]);
    expect(screen.getByRole("heading", { name: "This item is no longer here" })).toBeInTheDocument();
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
