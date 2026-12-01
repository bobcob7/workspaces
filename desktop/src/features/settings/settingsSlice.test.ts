import { describe, expect, it, vi } from "vitest";
import type { SearchMatch } from "../../api";
import { fakeApi, testStore } from "../../test/fixtures";
import { searchCleared, searchSpecs } from "./settingsSlice";

const match = (id: string): SearchMatch => ({ id, ref: null });

const deferred = <T>(): { promise: Promise<T>; resolve: (value: T) => void } => {
  let resolve: (value: T) => void = () => undefined;
  const promise = new Promise<T>((done) => (resolve = done));
  return { promise, resolve };
};

describe("searchSpecs", () => {
  it("keeps the matches of the current query when an older response arrives late", async () => {
    const slow = deferred<readonly SearchMatch[]>();
    const cacheSearch = vi.fn((query: string) => (query === "foo" ? slow.promise : Promise.resolve([match("foobar")])));
    const store = testStore({ api: fakeApi({ cacheSearch }) });
    const first = store.dispatch(searchSpecs("foo"));
    await store.dispatch(searchSpecs("foobar"));
    slow.resolve([match("foo")]);
    await first;
    expect(store.getState().settings.searchMatches).toEqual([match("foobar")]);
  });

  it("ignores a response that arrives after the query was cleared", async () => {
    const slow = deferred<readonly SearchMatch[]>();
    const store = testStore({ api: fakeApi({ cacheSearch: vi.fn(() => slow.promise) }) });
    const pending = store.dispatch(searchSpecs("foo"));
    store.dispatch(searchCleared());
    slow.resolve([match("foo")]);
    await pending;
    expect(store.getState().settings.searchMatches).toEqual([]);
  });

  it("clears the matches when the search is cleared", async () => {
    const store = testStore({ api: fakeApi({ cacheSearch: vi.fn(async () => [match("foo")]) }) });
    await store.dispatch(searchSpecs("foo"));
    expect(store.getState().settings.searchMatches).toEqual([match("foo")]);
    store.dispatch(searchCleared());
    expect(store.getState().settings.searchMatches).toEqual([]);
  });
});
