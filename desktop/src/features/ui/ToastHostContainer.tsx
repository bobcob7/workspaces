import { useCallback, type JSX } from "react";
import { api } from "../../api";
import type { UndoAction } from "../../notice";
import { useAppDispatch, useAppSelector } from "../../store";
import { ToastHost } from "../../ui/ToastHost";
import { undoHandler } from "../undoHandlers";
import { selected, sectionChosen, toastDismissed } from "./uiSlice";

/** The toast stack wired to the store: the queue in uiSlice, the undo handlers, the browser and the Agents section. */
export const ToastHostContainer = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const toasts = useAppSelector((s) => s.ui.toasts);
  const onRemove = useCallback((id: number) => void dispatch(toastDismissed(id)), [dispatch]);
  const onUndo = useCallback((action: UndoAction) => void dispatch(undoHandler(action.kind)(action)), [dispatch]);
  const onOpenLink = useCallback((href: string) => void api.openExternal(href).catch(() => undefined), []);
  const onOpenAgent = useCallback(
    (agent: string) => {
      dispatch(sectionChosen("agents"));
      dispatch(selected(agent));
    },
    [dispatch],
  );
  return (
    <ToastHost
      toasts={toasts}
      onRemove={onRemove}
      onUndo={onUndo}
      onOpenLink={onOpenLink}
      onOpenAgent={onOpenAgent}
    />
  );
};
