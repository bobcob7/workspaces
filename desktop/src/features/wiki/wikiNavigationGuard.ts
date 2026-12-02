import type { Middleware, UnknownAction } from "@reduxjs/toolkit";
import type { RootState } from "../../store";
import { sectionChosen } from "../ui/uiSlice";
import { navigationHeld, pageSelected, wikiGraphRootChosen, wikiModeChosen, wikiPageGraphChosen, wikiScopeChosen } from "./wikiSlice";

/** Whether an action would take the writer away from the page or mode the open editor shows. Choosing what is already shown does not. */
const leavesEditor = (state: RootState, action: UnknownAction): boolean => {
  if (sectionChosen.match(action)) {
    return action.payload !== state.ui.section;
  }
  if (wikiModeChosen.match(action)) {
    return action.payload !== state.wiki.mode;
  }
  if (wikiPageGraphChosen.match(action)) {
    return true;
  }
  if (wikiGraphRootChosen.match(action)) {
    // The reducer always shows the graph, so it leaves any other mode.
    return state.wiki.mode !== "graph";
  }
  if (wikiScopeChosen.match(action)) {
    // The reducer always clears the open page and returns to read, even for the scope already shown.
    return true;
  }
  if (pageSelected.match(action)) {
    return action.payload !== state.wiki.selected || state.wiki.mode !== "read";
  }
  return false;
};

/**
 * Holds a leave of a dirty wiki editor (a section, mode, scope or page change) until the writer answers
 * the Discard changes dialog. Only the held action is stored; the dialog replays it on Discard.
 * It runs before the other listeners so a held action reaches no effect.
 */
export const wikiNavigationGuard: Middleware<object, RootState> = (api) => (next) => (action) => {
  const typed = action as UnknownAction;
  const state = api.getState();
  if (state.wiki.editorDirty && leavesEditor(state, typed)) {
    api.dispatch(navigationHeld(typed));
    return undefined;
  }
  return next(action);
};
