import { act, fireEvent, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { WikiConversationPage } from "../../api";
import { fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { ConversationWiki, phoneStripChips, wikiConversationsInterval } from "./ConversationWiki";

const pageRow = (index: number): WikiConversationPage => ({
  page: {
    id: `wp-${String(index).padStart(12, "0")}`,
    scope: "local",
    path: `page-${index}`,
    ref: `@wiki:local/page-${index}`,
    title: `Page ${index}`,
    tags: [],
    updated_at: "2026-11-30T12:00:00Z",
    etag: "e",
    stale: false,
  },
  actions: ["read"],
  first_at: "2026-11-30T10:00:00Z",
  last_at: "2026-11-30T11:00:00Z",
});

const pages = (count: number): readonly WikiConversationPage[] => Array.from({ length: count }, (_, index) => pageRow(index + 1));

const setMatchMedia = (matches: boolean): void => {
  vi.stubGlobal("matchMedia", (query: string) => ({
    matches,
    media: query,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    addListener: vi.fn(),
    removeListener: vi.fn(),
  }));
};

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("ConversationWiki", () => {
  it("shows nothing when the conversation has no wiki pages", async () => {
    renderWithStore(<ConversationWiki workspaceId="fix-1" />, testStore({ api: fakeApi() }));
    await vi.waitFor(() => expect(screen.queryByRole("navigation", { name: "Wiki pages in this conversation" })).toBeNull());
  });

  it("lists the pages the workspace read or cited", async () => {
    const api = fakeApi({ wikiConversations: vi.fn(async () => ({ pages: pages(2), warnings: [] })) });
    renderWithStore(<ConversationWiki workspaceId="fix-1" />, testStore({ api }));
    expect(await screen.findByRole("button", { name: "Page 1" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Page 2" })).toBeInTheDocument();
    expect(api.wikiConversations).toHaveBeenCalledWith("fix-1");
  });

  it("opens a page when its chip is pressed", async () => {
    const api = fakeApi({ wikiConversations: vi.fn(async () => ({ pages: pages(1), warnings: [] })) });
    const store = testStore({ api });
    renderWithStore(<ConversationWiki workspaceId="fix-1" />, store);
    fireEvent.click(await screen.findByRole("button", { name: "Page 1" }));
    expect(store.getState().wiki).toMatchObject({ selected: "wp-000000000001", mode: "read", workspace: "fix-1" });
  });

  it("reads the pages again every 15 seconds", async () => {
    vi.useFakeTimers();
    const api = fakeApi({ wikiConversations: vi.fn(async () => ({ pages: pages(1), warnings: [] })) });
    renderWithStore(<ConversationWiki workspaceId="fix-1" />, testStore({ api }));
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });
    expect(api.wikiConversations).toHaveBeenCalledTimes(1);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(wikiConversationsInterval);
    });
    expect(api.wikiConversations).toHaveBeenCalledTimes(2);
  });

  it("keeps the last list when a read fails", async () => {
    vi.useFakeTimers();
    const read = vi
      .fn()
      .mockResolvedValueOnce({ pages: pages(1), warnings: [] })
      .mockRejectedValue({ code: "wiki_unreachable", message: "offline" });
    renderWithStore(<ConversationWiki workspaceId="fix-1" />, testStore({ api: fakeApi({ wikiConversations: read }) }));
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(wikiConversationsInterval);
    });
    expect(read).toHaveBeenCalledTimes(2);
    expect(screen.getByRole("button", { name: "Page 1" })).toBeInTheDocument();
  });

  it("shows at most two chips and a count of the rest on a phone", async () => {
    setMatchMedia(true);
    const api = fakeApi({ wikiConversations: vi.fn(async () => ({ pages: pages(5), warnings: [] })) });
    renderWithStore(<ConversationWiki workspaceId="fix-1" />, testStore({ api }));
    await screen.findByRole("button", { name: "Page 1" });
    expect(screen.getAllByRole("button", { name: /^Page \d$/ })).toHaveLength(phoneStripChips);
    expect(screen.getByRole("button", { name: "+3 more" })).toBeInTheDocument();
  });

  it("expands to every page chip when +3 more is clicked", async () => {
    setMatchMedia(true);
    const api = fakeApi({ wikiConversations: vi.fn(async () => ({ pages: pages(5), warnings: [] })) });
    renderWithStore(<ConversationWiki workspaceId="fix-1" />, testStore({ api }));
    await userEvent.click(await screen.findByRole("button", { name: "+3 more" }));
    expect(screen.getAllByRole("button", { name: /^Page \d$/ })).toHaveLength(5);
    expect(screen.queryByRole("button", { name: /more$/ })).not.toBeInTheDocument();
  });

  it("shows what the conversation did with a page when its chip is hovered", async () => {
    const row = pageRow(1);
    const api = fakeApi({
      wikiConversations: vi.fn(async () => ({ pages: [{ ...row, actions: ["read", "cited"] }], warnings: [] })),
    });
    renderWithStore(<ConversationWiki workspaceId="fix-1" />, testStore({ api }));
    await userEvent.hover(await screen.findByRole("button", { name: "Page 1" }));
    expect(await screen.findByRole("tooltip")).toHaveTextContent("read, cited");
  });
});
