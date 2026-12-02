import { afterEach, describe, expect, it, vi } from "vitest";
import { api } from "../../api";
import { testStore } from "../../test/fixtures";
import { undoHandler } from "../undoHandlers";
import { lastNotice } from "../ui/uiSlice";
import { reopenThread } from "./undo";

afterEach(() => {
  vi.restoreAllMocks();
});

describe("reopenThread undo", () => {
  it("is registered for the reopenThread kind when the artifacts feature loads", () => {
    expect(undoHandler("reopenThread")).toBe(reopenThread);
  });

  it("reopens the thread on its artifact and confirms it", async () => {
    const resolve = vi.spyOn(api, "artifactCommentResolve").mockResolvedValue({} as never);
    const store = testStore();

    await store.dispatch(reopenThread({ kind: "reopenThread", target: "art-1", value: "t1" }));

    expect(resolve).toHaveBeenCalledWith("art-1", "t1", true);
    expect(lastNotice(store.getState())).toMatchObject({ severity: "success", message: "Thread reopened" });
  });

  it("says why the thread couldn't be reopened", async () => {
    vi.spyOn(api, "artifactCommentResolve").mockRejectedValue({ code: "ws_failed", message: "artifact is gone" });
    const store = testStore();

    await store.dispatch(reopenThread({ kind: "reopenThread", target: "art-1", value: "t1" }));

    expect(lastNotice(store.getState())).toMatchObject({ severity: "error", message: "artifact is gone" });
  });

  it("does nothing without a thread to reopen", async () => {
    const resolve = vi.spyOn(api, "artifactCommentResolve");

    await testStore().dispatch(reopenThread({ kind: "reopenThread", target: "art-1" }));

    expect(resolve).not.toHaveBeenCalled();
  });
});
