import type { ThunkAction, UnknownAction } from "@reduxjs/toolkit";
import type { RootState, ThunkExtra } from "../store";

/**
 * The kinds of reversible action a toast's Undo (or command action) can run.
 * Serializable: a notice carries the kind and its target, and the handler for the kind is looked up here.
 */
export type UndoKind =
  | "unhide"
  | "hide"
  | "restorePr"
  | "resumeLoop"
  | "reopenThread"
  | "restoreMemory"
  | "restoreOwner"
  | "restoreHost"
  | "resumeAgent"
  | "fetchAll"
  | "fetchRepo"
  | "syncGlobal";

export interface UndoAction {
  readonly kind: UndoKind;
  readonly target: string;
  readonly value?: string;
}

/** A thunk the app dispatches; the same shape as the thunks in features/ui/tray.ts. */
export type AppThunk<R = unknown> = ThunkAction<R, RootState, ThunkExtra, UnknownAction>;

export type UndoHandler = (undo: UndoAction) => AppThunk<unknown>;

const handlers = new Map<UndoKind, UndoHandler>();

/** Registers the thunk that reverts an action of this kind. A later registration replaces the earlier one. */
export const registerUndo = (kind: UndoKind, handler: UndoHandler): void => {
  handlers.set(kind, handler);
};

/** The handler for a kind, or undefined when none is registered (the toast then shows no Undo). */
export const undoHandler = (kind: UndoKind): UndoHandler | undefined => handlers.get(kind);
