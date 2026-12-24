import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import type { FeedState } from "../../api";
import { feedItem, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { InboxList } from "./InboxList";
import { fetchFeed } from "./inboxSlice";

const storeWith = (state: FeedState) => {
  const store = testStore();
  store.dispatch(fetchFeed.fulfilled(state, "req"));
  return store;
};

const items = [
  feedItem({ id: "old", title: "Older open", createdAt: "2026-10-18T07:00:00Z" }),
  feedItem({ id: "done", title: "Answered one", open: false, closed: "answered", answer: { text: "y", at: "2026-10-18T09:00:00Z", by: "person", delivery: "held", held_reason: "" } }),
  feedItem({ id: "new", title: "Newer open", via: "child", workspaceName: "t1-impl", parentName: "Fix login", createdAt: "2026-10-18T08:00:00Z" }),
  feedItem({ id: "msg", title: "A note", type: "message", createdAt: "2026-10-18T06:00:00Z" }),
];

describe("InboxList", () => {
  it("groups open items, newest first, above the earlier ones", () => {
    renderWithStore(<InboxList />, storeWith({ status: "ready", items }));
    const waiting = screen.getByRole("group", { name: "Waiting for you" });
    expect(within(waiting).getAllByRole("option").map((o) => o.textContent)).toEqual([
      expect.stringContaining("Newer openFix login's child asks · over 10 minutes"),
      expect.stringContaining("Older openFix login asks"),
      expect.stringContaining("A noteFix login · Message"),
    ]);
    expect(screen.getByRole("group", { name: "Earlier" })).toHaveTextContent("Fix login · Answered · Not delivered yet");
  });

  it("names a loop's item after the loop, open or closed", () => {
    const blocked = { type: "loop_blocked" as const, workspaceName: "loop-deps-bump-1a2b3c4d", loop: "deps-bump" };
    renderWithStore(
      <InboxList />,
      storeWith({ status: "ready", items: [feedItem({ ...blocked, id: "a" }), feedItem({ ...blocked, id: "b", open: false, closed: "read" })] }),
    );
    const [open, closed] = screen.getAllByRole("option");
    expect(open).toHaveTextContent("deps-bump");
    expect(closed).toHaveTextContent("deps-bump · Read");
    expect(screen.queryByText(/loop-deps-bump/)).not.toBeInTheDocument();
  });

  it("keeps the pending delivery apart from the text a narrow row cuts", () => {
    renderWithStore(<InboxList />, storeWith({ status: "ready", items }));
    // Its own element, which the styles never shrink.
    expect(screen.getByText("· Not delivered yet")).toBeInTheDocument();
    expect(screen.getByText("Fix login · Answered")).toBeInTheDocument();
  });

  it("opens the chosen item", async () => {
    const store = storeWith({ status: "ready", items });
    renderWithStore(<InboxList />, store);
    await userEvent.click(screen.getByRole("option", { name: /A note/ }));
    expect(store.getState().inbox.selected).toBe("msg");
    expect(store.getState().ui.narrowPane).toBe("detail");
  });

  it("says when there is nothing", () => {
    renderWithStore(<InboxList />, storeWith({ status: "ready", items: [] }));
    expect(screen.getByRole("heading", { name: "Nothing in the inbox" })).toBeInTheDocument();
  });

  it("shows placeholders before the first snapshot", () => {
    renderWithStore(<InboxList />, testStore());
    expect(screen.getByRole("status", { name: "Loading inbox" })).toBeInTheDocument();
  });

  it("keeps the last items under an offline banner", () => {
    renderWithStore(<InboxList />, storeWith({ status: "offline", items }));
    expect(screen.getByRole("status")).toHaveTextContent("The inbox is offline");
    expect(screen.getAllByRole("option")).toHaveLength(4);
  });
});
