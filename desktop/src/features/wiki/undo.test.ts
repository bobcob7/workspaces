import { describe, expect, it, vi } from "vitest";
import { fakeApi, testStore } from "../../test/fixtures";
import { undoHandler } from "../../ui/undo";
import "./undo";
import { syncGlobal } from "./wikiSlice";

describe("wiki undo handlers", () => {
  it("shows Retry on a failed global sync toast", async () => {
    const wikiSync = vi.fn(async () => Promise.reject({ code: "wiki_unknown", message: "offline" }));
    const store = testStore({ api: fakeApi({ wikiSync }) });
    await store.dispatch(syncGlobal());
    const toasts = store.getState().ui.toasts;
    expect(toasts[toasts.length - 1]?.action).toEqual({ label: "Retry", command: { kind: "syncGlobal", target: "global" } });
  });

  it("runs the global sync again when the failed sync's Retry is chosen", async () => {
    const wikiSync = vi.fn(async () => Promise.reject({ code: "wiki_unknown", message: "offline" }));
    const store = testStore({ api: fakeApi({ wikiSync }) });
    await store.dispatch(syncGlobal());
    expect(wikiSync).toHaveBeenCalledTimes(1);
    const retry = undoHandler("syncGlobal");
    if (retry === undefined) {
      throw new Error("no handler is registered for the syncGlobal kind");
    }
    await store.dispatch(retry({ kind: "syncGlobal", target: "global" }));
    expect(wikiSync).toHaveBeenCalledTimes(2);
  });
});
