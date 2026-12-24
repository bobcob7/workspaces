import { describe, expect, it, vi } from "vitest";
import { fakeApi, testStore } from "../../test/fixtures";
import { followTray } from "./tray";

const ID = "m-01ARZ3NDEKTSV4RRFFQ69G5FAV";

const following = async () => {
  let select: (key: string) => void = () => undefined;
  let open: (id: string) => void = () => undefined;
  let changed: () => void = () => undefined;
  const stopSelect = vi.fn();
  const stopFeed = vi.fn();
  const api = fakeApi({
    onTraySelect: vi.fn(async (onKey: (key: string) => void, onItem: (id: string) => void) => {
      select = onKey;
      open = onItem;
      return stopSelect;
    }),
    onFeed: vi.fn(async (handler: () => void) => {
      changed = handler;
      return stopFeed;
    }),
  });
  const store = testStore({ api });
  const unlisten = await store.dispatch(followTray());
  return { api, store, unlisten, select: (key: string) => select(key), open: (id: string) => open(id), changed: () => changed(), stopSelect, stopFeed };
};

const show = (state: DocumentVisibilityState): void => {
  vi.spyOn(document, "visibilityState", "get").mockReturnValue(state);
  document.dispatchEvent(new Event("visibilitychange"));
};

describe("followTray", () => {
  it("shows the agent the tray menu selects, and resolves to an unsubscribe", async () => {
    const { store, unlisten, select, stopSelect, stopFeed } = await following();
    select("fix-login");
    expect(store.getState().ui).toMatchObject({ section: "agents", selectedKey: "fix-login" });
    unlisten();
    expect(stopSelect).toHaveBeenCalledTimes(1);
    expect(stopFeed).toHaveBeenCalledTimes(1);
  });

  it("opens the item a link names", async () => {
    const { store, open, unlisten } = await following();
    open(ID);
    expect(store.getState().inbox.selected).toBe(ID);
    expect(store.getState().ui).toMatchObject({ section: "inbox", narrowPane: "detail" });
    unlisten();
  });

  it("fetches the feed on start, on its event, and when a hidden page shows again", async () => {
    const { api, store, changed, unlisten } = await following();
    const settled = () => vi.waitFor(() => expect(store.getState().inbox.loading).toBe(false));
    expect(api.feedGet).toHaveBeenCalledTimes(1);
    await settled();
    changed();
    expect(api.feedGet).toHaveBeenCalledTimes(2);
    await settled();
    show("hidden");
    expect(api.feedGet).toHaveBeenCalledTimes(2);
    show("visible");
    expect(api.feedGet).toHaveBeenCalledTimes(3);
    await settled();
    unlisten();
    show("visible");
    expect(api.feedGet).toHaveBeenCalledTimes(3);
  });
});
