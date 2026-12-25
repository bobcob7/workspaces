import { describe, expect, it, vi } from "vitest";
import type { FeedItemType, FeedState } from "../../api";
import { fakeApi, feedItem, testStore } from "../../test/fixtures";
import { draftChanged, fetchFeed, itemOpened, selectionOf, waitingFor } from "./inboxSlice";

const ID = "m-01ARZ3NDEKTSV4RRFFQ69G5FAV";

const storeWith = (...states: readonly FeedState[]) => {
  const feedGet = vi.fn(async (): Promise<FeedState> => states[Math.min(feedGet.mock.calls.length, states.length) - 1] as FeedState);
  return { feedGet, store: testStore({ api: fakeApi({ feedGet }) }) };
};

describe("inbox", () => {
  it("opens a linked item once the feed has loaded", async () => {
    const { store } = storeWith({ status: "ready", items: [feedItem({ id: ID })] });
    store.dispatch(itemOpened(ID));
    expect(selectionOf(store.getState().inbox)).toEqual({ kind: "loading" });
    await store.dispatch(fetchFeed());
    expect(selectionOf(store.getState().inbox)).toMatchObject({ kind: "item", item: { id: ID } });
  });

  it("says that an item which is not in the feed is gone", async () => {
    const { store } = storeWith({ status: "ready", items: [] });
    store.dispatch(itemOpened(ID));
    await store.dispatch(fetchFeed());
    expect(selectionOf(store.getState().inbox)).toEqual({ kind: "gone", id: ID });
  });

  it("does not call an item gone before the feed has answered once", async () => {
    const { store } = storeWith({ status: "offline", items: [] });
    store.dispatch(itemOpened(ID));
    await store.dispatch(fetchFeed());
    expect(store.getState().inbox.status).toBe("offline");
    expect(selectionOf(store.getState().inbox)).toEqual({ kind: "loading" });
  });

  it("has nothing selected to begin with", () => {
    const { store } = storeWith({ status: "ready", items: [] });
    expect(selectionOf(store.getState().inbox)).toEqual({ kind: "none" });
  });

  it("fetches once more for any number of events during a fetch", async () => {
    let finish: (state: FeedState) => void = () => undefined;
    const feedGet = vi.fn(
      () =>
        new Promise<FeedState>((resolve) => {
          finish = resolve;
        }),
    );
    const store = testStore({ api: fakeApi({ feedGet }) });
    const first = store.dispatch(fetchFeed());
    void store.dispatch(fetchFeed());
    void store.dispatch(fetchFeed());
    expect(feedGet).toHaveBeenCalledTimes(1);
    finish({ status: "ready", items: [] });
    await vi.waitFor(() => expect(feedGet).toHaveBeenCalledTimes(2));
    finish({ status: "ready", items: [feedItem({ id: ID })] });
    await first;
    expect(feedGet).toHaveBeenCalledTimes(2);
    expect(store.getState().inbox.items.map((item) => item.id)).toEqual([ID]);
  });

  it("can fetch again after a failed fetch", async () => {
    const feedGet = vi
      .fn(async (): Promise<FeedState> => ({ status: "ready", items: [] }))
      .mockRejectedValueOnce({ code: "internal", message: "no" });
    const store = testStore({ api: fakeApi({ feedGet }) });
    await store.dispatch(fetchFeed());
    await store.dispatch(fetchFeed());
    expect(store.getState().inbox.status).toBe("ready");
  });

  it("leaves out items of a type it does not know", async () => {
    const unknown = ["from_the_future", "constructor"].map((type, i) => feedItem({ id: `m-${i}`, type: type as FeedItemType }));
    const { store } = storeWith({ status: "ready", items: [...unknown, feedItem({ id: ID })] });
    await store.dispatch(fetchFeed());
    expect(store.getState().inbox.items.map((item) => item.id)).toEqual([ID]);
  });

  it("keeps a draft by item and drops an empty one", () => {
    const { store } = storeWith({ status: "ready", items: [] });
    store.dispatch(draftChanged({ id: ID, text: "yes" }));
    expect(store.getState().inbox.drafts).toEqual({ [ID]: "yes" });
    store.dispatch(draftChanged({ id: ID, text: "" }));
    expect(store.getState().inbox.drafts).toEqual({});
  });

  it("lists a workspace's open questions, oldest first", () => {
    const items = [
      feedItem({ id: "new", createdAt: "2026-10-18T09:00:00.5Z" }),
      feedItem({ id: "closed", open: false }),
      feedItem({ id: "other", workspace: "w2" }),
      feedItem({ id: "note", type: "message" }),
      feedItem({ id: "old", createdAt: "2026-10-18T09:00:00Z" }),
    ];
    expect(waitingFor(items, "fix-login").map((item) => item.id)).toEqual(["old", "new"]);
  });
});
