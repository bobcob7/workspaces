import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { FeedItem } from "../../api";
import { entry, fakeApi, feedItem, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { fetchEntries } from "../agents/agentsSlice";
import { InboxPane } from "./InboxPane";
import { fetchFeed, itemOpened } from "./inboxSlice";

const item = (overrides: Partial<FeedItem> = {}): FeedItem =>
  feedItem({
    type: "untrusted",
    title: "Folder not trusted",
    body: "",
    untrusted: { directory: "/srv/ws/fix\u202Elogin", reason: "permission denied" },
    ...overrides,
  });

const show = async (shown: FeedItem) => {
  const store = testStore({ api: fakeApi({ listEntries: vi.fn(async () => ({ entries: [entry({ workspaceId: "fix-login" })], warnings: [] })) }) });
  await store.dispatch(fetchEntries());
  store.dispatch(fetchFeed.fulfilled({ status: "ready", items: [shown] }, "req"));
  store.dispatch(itemOpened(shown.id));
  renderWithStore(<InboxPane />, store);
  return store;
};

describe("UntrustedCard", () => {
  it("shows the folder and why, and opens its terminal", async () => {
    const store = await show(item());
    expect(screen.getByText("/srv/ws/fixU+202Elogin")).toBeInTheDocument();
    expect(screen.getByText("permission denied")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Open terminal" }));
    expect(store.getState().ui.agentView).toBe("terminal");
    expect(store.getState().terminals.items).toHaveLength(1);
  });

  it("offers nothing once it is resolved", async () => {
    await show(item({ open: false, closed: "read" }));
    expect(screen.getByText("This is resolved.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Open terminal" })).not.toBeInTheDocument();
  });
});
