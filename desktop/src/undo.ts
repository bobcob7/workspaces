import type { ThunkAction, UnknownAction } from "@reduxjs/toolkit";
import type { UndoAction } from "./notice";
import type { RootState, ThunkExtra } from "./store";

export type { UndoAction, UndoKind } from "./notice";

/** A thunk the app dispatches; the same shape as the thunks in features/ui/tray.ts. */
export type AppThunk<R = unknown> = ThunkAction<R, RootState, ThunkExtra, UnknownAction>;

/** Builds the thunk that reverts one action. Each feature exports its handlers; features/undoHandlers.ts maps kind to handler. */
export type UndoHandler = (undo: UndoAction) => AppThunk<unknown>;
