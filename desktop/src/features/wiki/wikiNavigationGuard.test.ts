import { describe, expect, it } from "vitest";
import { testStore } from "../../test/fixtures";
import { sectionChosen } from "../ui/uiSlice";
import { editorClosed, navigationDiscarded, navigationDismissed, pageSelected, wikiEditorDirtyChanged, wikiGraphRootChosen, wikiModeChosen, wikiScopeChosen } from "./wikiSlice";

describe("wiki navigation guard", () => {
  it("lets a section change through while the editor is clean", () => {
    const store = testStore();
    store.dispatch(sectionChosen("wiki"));
    store.dispatch(sectionChosen("agents"));
    expect(store.getState().ui.section).toBe("agents");
    expect(store.getState().wiki.heldNavigation).toBeNull();
  });

  it("holds a section change while the editor is dirty and leaves the section where it was", () => {
    const store = testStore();
    store.dispatch(sectionChosen("wiki"));
    store.dispatch(wikiEditorDirtyChanged(true));
    store.dispatch(sectionChosen("agents"));
    expect(store.getState().ui.section).toBe("wiki");
    expect(store.getState().wiki.heldNavigation).toEqual(sectionChosen("agents"));
  });

  it("holds a mode change and a scope change while the editor is dirty", () => {
    const store = testStore();
    store.dispatch(wikiEditorDirtyChanged(true));
    store.dispatch(wikiModeChosen("search"));
    expect(store.getState().wiki.mode).toBe("read");
    expect(store.getState().wiki.heldNavigation).toEqual(wikiModeChosen("search"));
    store.dispatch(navigationDismissed());
    store.dispatch(wikiScopeChosen("global"));
    expect(store.getState().wiki.scope).not.toBe("global");
    expect(store.getState().wiki.heldNavigation).toEqual(wikiScopeChosen("global"));
  });

  it("does not hold a choice of what is already shown", () => {
    const store = testStore();
    store.dispatch(sectionChosen("wiki"));
    store.dispatch(wikiModeChosen("edit"));
    store.dispatch(wikiEditorDirtyChanged(true));
    store.dispatch(sectionChosen("wiki"));
    store.dispatch(wikiModeChosen("edit"));
    expect(store.getState().wiki.heldNavigation).toBeNull();
    expect(store.getState().wiki.mode).toBe("edit");
  });

  it("holds a choice of the scope already shown, since it returns to read", () => {
    const store = testStore();
    store.dispatch(wikiScopeChosen("local"));
    store.dispatch(wikiModeChosen("edit"));
    store.dispatch(wikiEditorDirtyChanged(true));
    store.dispatch(wikiScopeChosen("local"));
    expect(store.getState().wiki.mode).toBe("edit");
    expect(store.getState().wiki.heldNavigation).toEqual(wikiScopeChosen("local"));
  });

  it("holds a graph root choice while the editor shows another mode, and lets it through in the graph", () => {
    const store = testStore();
    store.dispatch(wikiModeChosen("edit"));
    store.dispatch(wikiEditorDirtyChanged(true));
    store.dispatch(wikiGraphRootChosen("p1"));
    expect(store.getState().wiki.mode).toBe("edit");
    expect(store.getState().wiki.heldNavigation).toEqual(wikiGraphRootChosen("p1"));
    store.dispatch(navigationDiscarded());
    store.dispatch(wikiGraphRootChosen("p1"));
    expect(store.getState().wiki.mode).toBe("graph");
    store.dispatch(wikiEditorDirtyChanged(true));
    store.dispatch(wikiGraphRootChosen(null));
    expect(store.getState().wiki.heldNavigation).toBeNull();
    expect(store.getState().wiki.graphRoot).toBeNull();
  });

  it("holds a page pick of another page while dirty", () => {
    const store = testStore();
    store.dispatch(pageSelected("page-a"));
    store.dispatch(wikiEditorDirtyChanged(true));
    store.dispatch(pageSelected("page-b"));
    expect(store.getState().wiki.selected).toBe("page-a");
    expect(store.getState().wiki.heldNavigation).toEqual(pageSelected("page-b"));
  });

  it("drops the held change on Keep editing, keeping the draft dirty", () => {
    const store = testStore();
    store.dispatch(sectionChosen("wiki"));
    store.dispatch(wikiEditorDirtyChanged(true));
    store.dispatch(sectionChosen("agents"));
    store.dispatch(navigationDismissed());
    expect(store.getState().wiki.heldNavigation).toBeNull();
    expect(store.getState().wiki.editorDirty).toBe(true);
    expect(store.getState().ui.section).toBe("wiki");
  });

  it("clears the draft on Discard so the replayed change is not held again", () => {
    const store = testStore();
    store.dispatch(sectionChosen("wiki"));
    store.dispatch(wikiEditorDirtyChanged(true));
    store.dispatch(sectionChosen("agents"));
    store.dispatch(navigationDiscarded());
    store.dispatch(sectionChosen("agents"));
    expect(store.getState().ui.section).toBe("agents");
    expect(store.getState().wiki.editorDirty).toBe(false);
    expect(store.getState().wiki.heldNavigation).toBeNull();
  });

  it("forgets the draft and any held change when the editor closes", () => {
    const store = testStore();
    store.dispatch(sectionChosen("wiki"));
    store.dispatch(wikiEditorDirtyChanged(true));
    store.dispatch(sectionChosen("agents"));
    store.dispatch(editorClosed());
    expect(store.getState().wiki.editorDirty).toBe(false);
    expect(store.getState().wiki.heldNavigation).toBeNull();
  });
});
