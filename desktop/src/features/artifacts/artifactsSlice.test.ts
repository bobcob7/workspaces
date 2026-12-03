import { lastNotice } from "../ui/uiSlice";
import { describe, expect, it, vi } from "vitest";
import type { Artifact, ArtifactSummary } from "../../api";
import { MAX_FOLLOW_UP_FETCHES } from "../../refetch";
import { fakeApi, testStore } from "../../test/fixtures";
import { artifactFilterChosen, artifactSelected, loadArtifacts, removeArtifact, uploadArtifacts } from "./artifactsSlice";

const asArtifact = (item: ArtifactSummary): Artifact => ({ ...item, revisions: [] });

const summary = (id: string): ArtifactSummary => ({
  id,
  reference: `@artifact:${id}`,
  name: `${id}.txt`,
  title: null,
  kind: "text",
  contentType: "text/plain",
  latest: 1,
  size: 5,
  createdAt: "2026-11-23T18:00:00Z",
  updatedAt: "2026-11-23T18:00:00Z",
  createdBy: { kind: "person", workspace: null, name: null },
  threads: { open: 0, resolved: 0, detached: 0 },
});

describe("artifacts", () => {
  it("fills the list when a load succeeds", async () => {
    const store = testStore({ api: fakeApi({ artifactList: vi.fn(async () => [summary("art-00000001")]) }) });
    await store.dispatch(loadArtifacts());
    expect(store.getState().artifacts.items.map((item) => item.id)).toEqual(["art-00000001"]);
    expect(store.getState().artifacts.loading).toBe(false);
  });

  it("keeps the error when a load is rejected", async () => {
    const error = { code: "ws_failed", message: "ws is gone" };
    const store = testStore({
      api: fakeApi({
        artifactList: vi.fn(async () => {
          throw error;
        }),
      }),
    });
    await store.dispatch(loadArtifacts());
    expect(store.getState().artifacts.error).toEqual(error);
  });

  it("selects the last artifact an upload made, once the list reloads", async () => {
    const uploaded = [summary("art-00000001"), summary("art-00000002")];
    const store = testStore({
      api: fakeApi({
        artifactAdd: vi.fn(async (name: string) => asArtifact(uploaded.find((item) => item.name === name) ?? uploaded[0] as ArtifactSummary)),
        artifactList: vi.fn(async () => uploaded),
      }),
    });
    const files = [new File(["a"], "art-00000001.txt"), new File(["b"], "art-00000002.txt")];
    await store.dispatch(uploadArtifacts(files));
    expect(store.getState().artifacts.selected).toBe("art-00000002");
    expect(store.getState().artifacts.uploads).toEqual([]);
    expect(store.getState().artifacts.items).toHaveLength(2);
  });

  it("reloads the list and shows the error when a later file fails", async () => {
    const first = summary("art-00000001");
    const artifactAdd = vi.fn(async (name: string) => {
      if (name === "second.txt") {
        throw { code: "ws_failed", message: "disk full" };
      }
      return asArtifact(first);
    });
    const artifactList = vi.fn(async () => [first]);
    const store = testStore({ api: fakeApi({ artifactAdd, artifactList }) });
    await store.dispatch(uploadArtifacts([new File(["a"], "first.txt"), new File(["b"], "second.txt")]));
    expect(artifactList).toHaveBeenCalled();
    expect(store.getState().artifacts.items.map((item) => item.id)).toEqual(["art-00000001"]);
    expect(store.getState().artifacts.uploads).toEqual([]);
    expect(lastNotice(store.getState())).toEqual({ severity: "error", message: "second.txt: disk full" });
  });

  it("keeps why a file failed until the next upload starts", async () => {
    const first = summary("art-00000001");
    const artifactAdd = vi.fn(async (name: string) => {
      if (name === "second.txt") {
        throw { code: "ws_failed", message: "disk full" };
      }
      return asArtifact(first);
    });
    const store = testStore({ api: fakeApi({ artifactAdd, artifactList: vi.fn(async () => [first]) }) });
    await store.dispatch(uploadArtifacts([new File(["a"], "first.txt"), new File(["b"], "second.txt")]));
    expect(store.getState().artifacts.uploadError).toBe("second.txt: disk full");

    const next = store.dispatch(uploadArtifacts([new File(["c"], "third.txt")]));
    expect(store.getState().artifacts.uploadError).toBeNull();
    await next;
  });

  it("records why a whole upload was refused", async () => {
    const big = new File(["x"], "big.bin");
    Object.defineProperty(big, "size", { value: 10 * 1024 * 1024 + 1 });
    const store = testStore({ api: fakeApi({}) });
    await store.dispatch(uploadArtifacts([big]));
    expect(store.getState().artifacts.uploadError).toBe("big.bin is over the 10 MiB limit");
  });

  it("selects the file already stored when a later file fails", async () => {
    const first = summary("art-00000001");
    const artifactAdd = vi.fn(async (name: string) => {
      if (name === "second.txt") {
        throw { code: "ws_failed", message: "disk full" };
      }
      return asArtifact(first);
    });
    const store = testStore({ api: fakeApi({ artifactAdd, artifactList: vi.fn(async () => [first]) }) });
    const stored = await store.dispatch(uploadArtifacts([new File(["a"], "first.txt"), new File(["b"], "second.txt")]));
    expect(stored.payload).toEqual([asArtifact(first)]);
    expect(store.getState().artifacts.selected).toBe("art-00000001");
  });

  it("clears the upload row when an upload is refused", async () => {
    const big = new File(["x"], "big.bin");
    Object.defineProperty(big, "size", { value: 10 * 1024 * 1024 + 1 });
    const store = testStore({ api: fakeApi({}) });
    await store.dispatch(uploadArtifacts([big]));
    expect(store.getState().artifacts.uploads).toEqual([]);
  });

  it("drops a removed artifact and clears the selection on it", async () => {
    const store = testStore({
      api: fakeApi({
        artifactList: vi.fn(async () => [summary("art-00000001")]),
        artifactRemove: vi.fn(async () => undefined),
      }),
    });
    await store.dispatch(loadArtifacts());
    store.dispatch(artifactSelected("art-00000001"));
    await store.dispatch(removeArtifact("art-00000001"));
    expect(store.getState().artifacts.items).toEqual([]);
    expect(store.getState().artifacts.selected).toBeNull();
  });

  it("keeps the chosen filter", () => {
    const store = testStore({ api: fakeApi({}) });
    store.dispatch(artifactFilterChosen("markdown"));
    expect(store.getState().artifacts.filter).toBe("markdown");
  });
});

describe("loadArtifacts while a load is in flight", () => {
  it("loads again once the one in flight is done, so an upload made meanwhile shows", async () => {
    let release: (value: ArtifactSummary[]) => void = () => undefined;
    const artifactList = vi
      .fn<() => Promise<ArtifactSummary[]>>()
      .mockImplementationOnce(() => new Promise((resolve) => (release = resolve)))
      .mockResolvedValue([summary("art-00000002")]);
    const store = testStore({ api: fakeApi({ artifactList }) });
    const poll = store.dispatch(loadArtifacts());
    await store.dispatch(loadArtifacts());
    release([]);
    await poll;
    expect(artifactList).toHaveBeenCalledTimes(2);
    expect(store.getState().artifacts.items.map((item) => item.id)).toEqual(["art-00000002"]);
    expect(store.getState().artifacts.loading).toBe(false);
  });

  it("loads once more however many loads were skipped", async () => {
    let release: (value: ArtifactSummary[]) => void = () => undefined;
    const artifactList = vi
      .fn<() => Promise<ArtifactSummary[]>>()
      .mockImplementationOnce(() => new Promise((resolve) => (release = resolve)))
      .mockResolvedValue([]);
    const store = testStore({ api: fakeApi({ artifactList }) });
    const poll = store.dispatch(loadArtifacts());
    await store.dispatch(loadArtifacts());
    await store.dispatch(loadArtifacts());
    release([]);
    await poll;
    expect(artifactList).toHaveBeenCalledTimes(2);
  });

  it("stops after a bounded number of follow-ups when loads keep being skipped", async () => {
    vi.useFakeTimers();
    try {
      const artifactList = vi.fn(async (): Promise<ArtifactSummary[]> => []);
      const bounded = testStore({ api: fakeApi({ artifactList }) });
      artifactList.mockImplementation(async () => {
        if (artifactList.mock.calls.length <= 1 + MAX_FOLLOW_UP_FETCHES) {
          await bounded.dispatch(loadArtifacts());
        }
        return [];
      });
      await bounded.dispatch(loadArtifacts());
      expect(artifactList).toHaveBeenCalledTimes(1 + MAX_FOLLOW_UP_FETCHES);
      expect(bounded.getState().artifacts.loading).toBe(false);
    } finally {
      vi.useRealTimers();
    }
  });

  it("keeps the refresh queued at the cap and loads once more on the next tick", async () => {
    vi.useFakeTimers();
    try {
      const artifactList = vi.fn(async (): Promise<ArtifactSummary[]> => []);
      const store = testStore({ api: fakeApi({ artifactList }) });
      artifactList.mockImplementation(async () => {
        if (artifactList.mock.calls.length <= 1 + MAX_FOLLOW_UP_FETCHES) {
          await store.dispatch(loadArtifacts());
        }
        return [];
      });
      await store.dispatch(loadArtifacts());
      expect(artifactList).toHaveBeenCalledTimes(1 + MAX_FOLLOW_UP_FETCHES);
      expect(store.getState().artifacts.refreshQueued).toBe(true);
      await vi.advanceTimersByTimeAsync(0);
      expect(artifactList).toHaveBeenCalledTimes(2 + MAX_FOLLOW_UP_FETCHES);
      expect(store.getState().artifacts.refreshQueued).toBe(false);
      expect(store.getState().artifacts.loading).toBe(false);
      await vi.advanceTimersByTimeAsync(10);
      expect(artifactList).toHaveBeenCalledTimes(2 + MAX_FOLLOW_UP_FETCHES);
    } finally {
      vi.useRealTimers();
    }
  });

  it("fails the load when the follow-up rejects", async () => {
    let release: (value: ArtifactSummary[]) => void = () => undefined;
    const artifactList = vi
      .fn<() => Promise<ArtifactSummary[]>>()
      .mockImplementationOnce(() => new Promise((resolve) => (release = resolve)))
      .mockRejectedValue(new Error("boom"));
    const store = testStore({ api: fakeApi({ artifactList }) });
    const poll = store.dispatch(loadArtifacts());
    await store.dispatch(loadArtifacts());
    release([]);
    await poll;
    expect(artifactList).toHaveBeenCalledTimes(2);
    expect(store.getState().artifacts.loading).toBe(false);
    expect(store.getState().artifacts.error).not.toBeNull();
  });

  it("fails the load without a follow-up when the first fetch fails while one is queued", async () => {
    let fail: (error: Error) => void = () => undefined;
    const artifactList = vi
      .fn<() => Promise<ArtifactSummary[]>>()
      .mockImplementationOnce(() => new Promise((_resolve, reject) => (fail = reject)))
      .mockResolvedValue([]);
    const store = testStore({ api: fakeApi({ artifactList }) });
    const poll = store.dispatch(loadArtifacts());
    await store.dispatch(loadArtifacts());
    expect(store.getState().artifacts.refreshQueued).toBe(true);
    fail(new Error("boom"));
    await poll;
    expect(artifactList).toHaveBeenCalledTimes(1);
    expect(store.getState().artifacts.loading).toBe(false);
    expect(store.getState().artifacts.error).not.toBeNull();
    expect(store.getState().artifacts.refreshQueued).toBe(false);
  });
});

