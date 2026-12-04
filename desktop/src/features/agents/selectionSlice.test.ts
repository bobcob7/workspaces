import { describe, expect, it } from "vitest";
import type { Listing } from "../../api";
import { entry } from "../../test/fixtures";
import { fetchEntries } from "./agentsSlice";
import {
  allSelected,
  keyToggled,
  rangeSelected,
  selectionCleared,
  selectionEnded,
  selectionPruned,
  selectionReducer,
  selectionStarted,
  type SelectionState,
} from "./selectionSlice";

const none: SelectionState = { active: false, keys: [], anchor: null };
const reduce = (state: SelectionState, action: { readonly type: string }): SelectionState => selectionReducer(state, action);

describe("selection slice", () => {
  it("starting selects the given keys once and sets the anchor", () => {
    const state = reduce(none, selectionStarted(["a", "b", "a", "c"]));
    expect(state).toEqual({ active: true, keys: ["a", "b", "c"], anchor: "c" });
  });

  it("toggling adds then removes a key and moves the anchor", () => {
    const added = reduce({ active: true, keys: ["a"], anchor: "a" }, keyToggled({ key: "b", subtree: [] }));
    expect(added).toEqual({ active: true, keys: ["a", "b"], anchor: "b" });
    const removed = reduce(added, keyToggled({ key: "a", subtree: [] }));
    expect(removed).toEqual({ active: true, keys: ["b"], anchor: "a" });
  });

  it("toggling an unselected parent adds it and its subtree once, in order, after the existing keys", () => {
    const state = reduce(
      { active: true, keys: ["x", "c1"], anchor: "x" },
      keyToggled({ key: "p", subtree: ["c1", "c2", "g"] }),
    );
    expect(state).toEqual({ active: true, keys: ["x", "c1", "p", "c2", "g"], anchor: "p" });
  });

  it("toggling a selected parent removes it and its subtree, and leaves the rest", () => {
    const state = reduce(
      { active: true, keys: ["x", "p", "c1", "g"], anchor: "g" },
      keyToggled({ key: "p", subtree: ["c1", "c2", "g"] }),
    );
    expect(state).toEqual({ active: true, keys: ["x"], anchor: "p" });
  });

  it("toggling a child leaves its parent selected, whether it adds or removes the child", () => {
    const removed = reduce({ active: true, keys: ["p", "c"], anchor: "p" }, keyToggled({ key: "c", subtree: [] }));
    expect(removed.keys).toEqual(["p"]);
    const added = reduce(removed, keyToggled({ key: "c", subtree: [] }));
    expect(added.keys).toEqual(["p", "c"]);
  });

  it("a range adds keys without dropping the existing ones", () => {
    const state = reduce({ active: true, keys: ["a", "b"], anchor: "a" }, rangeSelected(["c", "b", "d"]));
    expect(state).toEqual({ active: true, keys: ["a", "b", "c", "d"], anchor: "a" });
  });

  it("select all replaces the selection", () => {
    const state = reduce({ active: true, keys: ["a", "x"], anchor: "x" }, allSelected(["a", "b", "b"]));
    expect(state).toEqual({ active: true, keys: ["a", "b"], anchor: "x" });
  });

  it("clearing keeps the mode on", () => {
    const state = reduce({ active: true, keys: ["a"], anchor: "a" }, selectionCleared());
    expect(state).toEqual({ active: true, keys: [], anchor: null });
  });

  it("ending resets everything", () => {
    const state = reduce({ active: true, keys: ["a"], anchor: "a" }, selectionEnded());
    expect(state).toEqual(none);
  });

  it("pruning keeps only keys on screen and drops a hidden anchor", () => {
    const state = reduce({ active: true, keys: ["a", "b", "c"], anchor: "c" }, selectionPruned(["a", "c"]));
    expect(state).toEqual({ active: true, keys: ["a", "c"], anchor: "c" });
    const dropped = reduce({ active: true, keys: ["a", "b"], anchor: "b" }, selectionPruned(["a"]));
    expect(dropped).toEqual({ active: true, keys: ["a"], anchor: null });
  });

  it("pruning with nothing to drop returns the same state object", () => {
    const state: SelectionState = { active: true, keys: ["a", "b"], anchor: "b" };
    expect(reduce(state, selectionPruned(["a", "b", "z"]))).toBe(state);
    const noAnchor: SelectionState = { active: true, keys: ["a"], anchor: null };
    expect(reduce(noAnchor, selectionPruned(["a"]))).toBe(noAnchor);
  });

  it("pruning clears an anchor that is off screen even when every key stays", () => {
    const state = reduce({ active: true, keys: ["a"], anchor: "b" }, selectionPruned(["a"]));
    expect(state).toEqual({ active: true, keys: ["a"], anchor: null });
  });

  it("a refresh drops keys no longer listed", () => {
    const state: SelectionState = { active: true, keys: ["a", "gone"], anchor: "gone" };
    const listing: Listing = { entries: [entry({ key: "a" })], warnings: [] };
    const next = reduce(state, fetchEntries.fulfilled(listing, "request", undefined));
    expect(next).toEqual({ active: true, keys: ["a"], anchor: null });
  });

  it("a refresh that changes nothing returns the same state object", () => {
    const state: SelectionState = { active: true, keys: ["a"], anchor: "a" };
    const listing: Listing = { entries: [entry({ key: "a" })], warnings: [] };
    expect(reduce(state, fetchEntries.fulfilled(listing, "request", undefined))).toBe(state);
  });
});
