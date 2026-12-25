import type { ThunkAction, UnknownAction } from "@reduxjs/toolkit";
import type { RootState, ThunkExtra } from "../../store";
import { fetchFeed, itemOpened } from "../inbox/inboxSlice";
import { agentFocused } from "./uiSlice";

/**
 * Follows what comes from outside the window: the tray menu's agent choices (ADR 0050), links and
 * notification clicks to a feed item, and the feed itself, which is read now, on each `feed` event and
 * when a hidden page shows again. Resolves to an unsubscribe.
 */
export const followTray =
  (): ThunkAction<Promise<() => void>, RootState, ThunkExtra, UnknownAction> =>
  async (dispatch, _getState, { api }) => {
    const refresh = (): void => void dispatch(fetchFeed());
    const onVisibility = (): void => {
      if (document.visibilityState === "visible") {
        refresh();
      }
    };
    const stopSelect = await api.onTraySelect(
      (key) => dispatch(agentFocused(key)),
      (id) => dispatch(itemOpened(id)),
    );
    const stopFeed = await api.onFeed(refresh);
    document.addEventListener("visibilitychange", onVisibility);
    refresh();
    return () => {
      document.removeEventListener("visibilitychange", onVisibility);
      stopFeed();
      stopSelect();
    };
  };
