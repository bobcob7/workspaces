/**
 * The shapes of a notice and of the toast it becomes, with no imports, so the toast host in ui/ and the
 * ui slice in features/ui/ can both use them without importing each other.
 */

/** The kinds of reversible action a toast's Undo (or command action) can run. One handler per kind, in features/undoHandlers.ts. */
export type UndoKind =
  | "unhide"
  | "restorePr"
  | "resumeLoop"
  | "reopenThread"
  | "restoreMemory"
  | "restoreOwner"
  | "restoreHost"
  | "resumeAgent"
  | "fetchAll"
  | "fetchRepo"
  | "syncGlobal"
  | "retryBulk";

/** A reversible action: serializable, so a notice carries the kind and its target and the handler is looked up by kind. */
export interface UndoAction {
  readonly kind: UndoKind;
  readonly target: string;
  readonly value?: string;
}

/** A toast's button: a link to open in the browser, an agent to select, or a reversible command (such as Resume). */
export type NoticeAction =
  | { readonly label: string; readonly href: string }
  | { readonly label: string; readonly agent: string }
  | { readonly label: string; readonly command: UndoAction };

export interface Notice {
  readonly severity: "info" | "success" | "warning" | "error";
  /** One sentence, 100 characters at most. */
  readonly message: string;
  /** Raw backend text, shown in a Details disclosure inside the toast. */
  readonly detail?: string;
  readonly action?: NoticeAction;
  /** Shows an Undo button when a handler is registered for its kind. */
  readonly undo?: UndoAction;
  /** A notice with the same key replaces the visible toast instead of stacking. */
  readonly key?: string;
}

/** A notice in the queue: its id, and how many times the same notice has been shown (×N). */
export interface Toast extends Notice {
  readonly id: number;
  readonly count: number;
}
