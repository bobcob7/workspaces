import { createSlice, type PayloadAction } from "@reduxjs/toolkit";
import type { UndoAction } from "../../ui/undo";

/**
 * Action types of other slices, matched by string: importing their action
 * creators would make a cycle, since those slices import from this one.
 */
const pickedTypes: readonly string[] = [
  "repos/repoSelected",
  "loops/loopSelected",
  "reviews/reviewSelected",
  "artifacts/artifactSelected",
  "wiki/pageSelected",
];
/** Actions that open a section's detail pane on a phone. */
const linkTypes: readonly string[] = ["artifacts/artifactLinkOpened"];
const openedTypes: readonly string[] = ["loops/creatingStarted", "settings/groupChosen", "stats/windowChosen"];
/** Wiki actions that show a view in the detail pane: a mode (new, search, graph, check) or a page's graph. */
const wikiDetailTypes: readonly string[] = ["wiki/wikiModeChosen", "wiki/wikiPageGraphChosen"];

export type Dialog = "agent" | "shell";

/** The app's sections, in rail order (ADR 0031). */
export type Section = "agents" | "repos" | "reviews" | "loops" | "artifacts" | "wiki" | "stats" | "settings";

/** How an agent is shown: its conversation, or the claude attach terminal. */
export type AgentView = "conversation" | "terminal" | "shell";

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

/** Which pane shows below the narrow breakpoint: the section's list or the picked item. */
export type NarrowPane = "list" | "detail";

const sidebarStorageKey = "ws.sidebarCollapsed";

/** The sidebar's saved state; a missing or unreadable store means expanded. */
export const readSidebarCollapsed = (): boolean => {
  try {
    return window.localStorage.getItem(sidebarStorageKey) === "true";
  } catch {
    return false;
  }
};

/** Saves the sidebar's state for the next launch; a store that refuses writes is skipped. */
export const writeSidebarCollapsed = (collapsed: boolean): void => {
  try {
    window.localStorage.setItem(sidebarStorageKey, String(collapsed));
  } catch {
    return;
  }
};

export interface UiState {
  readonly section: Section;
  readonly selectedKey: string | null;
  readonly dialog: Dialog | null;
  /** Repo specs to start the open dialog with, such as a repo's from Repos. */
  readonly dialogSpecs: readonly string[];
  /** The toast queue, oldest first. The first few are visible; the rest wait. */
  readonly toasts: readonly Toast[];
  readonly nextToastId: number;
  readonly agentView: AgentView;
  readonly narrowPane: NarrowPane;
  /** On wide screens, whether the section's list sidebar is hidden (Ctrl/⌘B). */
  readonly sidebarCollapsed: boolean;
}

const initialState: UiState = {
  section: "agents",
  selectedKey: null,
  dialog: null,
  dialogSpecs: [],
  toasts: [],
  nextToastId: 1,
  agentView: "conversation",
  narrowPane: "list",
  sidebarCollapsed: readSidebarCollapsed(),
};

const paneFor = (key: string | null): NarrowPane => (key === null ? "list" : "detail");

const uiSlice = createSlice({
  name: "ui",
  initialState,
  reducers: {
    sectionChosen: (state, action: PayloadAction<Section>) => {
      state.section = action.payload;
      state.narrowPane = "list";
    },
    selected: (state, action: PayloadAction<string | null>) => {
      state.selectedKey = action.payload;
      state.narrowPane = paneFor(action.payload);
    },
    narrowBack: (state) => {
      state.narrowPane = "list";
    },
    dialogOpened: {
      reducer: (state, action: PayloadAction<{ readonly dialog: Dialog; readonly specs: readonly string[] }>): UiState => ({
        ...state,
        dialog: action.payload.dialog,
        dialogSpecs: action.payload.specs,
      }),
      prepare: (dialog: Dialog, specs: readonly string[] = []) => ({ payload: { dialog, specs } }),
    },
    dialogClosed: (state) => {
      state.dialog = null;
      state.dialogSpecs = [];
    },
    /**
     * Queues a toast. A notice with the same key, or the same severity and message as a queued toast,
     * does not stack: that toast takes the new content, shows ×N and restarts its timer.
     */
    noticeShown: (state, action: PayloadAction<Notice>) => {
      const notice = action.payload;
      const index = state.toasts.findIndex(
        (toast) =>
          (notice.key !== undefined && toast.key === notice.key) ||
          (toast.severity === notice.severity && toast.message === notice.message),
      );
      if (index >= 0) {
        const existing = state.toasts[index];
        if (existing !== undefined) {
          // Moves to the newest position so its timer restarts with the repeat.
          state.toasts.splice(index, 1);
          state.toasts.push({ ...notice, id: existing.id, count: existing.count + 1 });
        }
        return;
      }
      state.toasts.push({ ...notice, id: state.nextToastId, count: 1 });
      state.nextToastId += 1;
    },
    /** Dismisses the oldest toast (kept for callers that predate the queue). */
    noticeDismissed: (state) => {
      state.toasts.shift();
    },
    toastDismissed: (state, action: PayloadAction<number>) => {
      const index = state.toasts.findIndex((toast) => toast.id === action.payload);
      if (index >= 0) {
        state.toasts.splice(index, 1);
      }
    },
    sidebarToggled: (state) => {
      state.sidebarCollapsed = !state.sidebarCollapsed;
    },
    agentViewChosen: (state, action: PayloadAction<AgentView>) => {
      state.agentView = action.payload;
    },
    /** Shows Agents with key selected, as the tray menu asks (ADR 0050). */
    agentFocused: (state, action: PayloadAction<string>) => {
      state.section = "agents";
      state.selectedKey = action.payload;
      state.narrowPane = "detail";
    },
  },
  extraReducers: (builder) => {
    builder
      .addMatcher(
        (action) => pickedTypes.includes(action.type),
        (state, action: PayloadAction<string | null | { readonly name: string | null }>) => {
          const picked = typeof action.payload === "object" && action.payload !== null ? action.payload.name : action.payload;
          state.narrowPane = paneFor(picked);
        },
      )
      .addMatcher(
        (action) => linkTypes.includes(action.type),
        (state) => {
          state.section = "artifacts";
          state.narrowPane = "detail";
        },
      )
      .addMatcher(
        (action) => action.type === "wiki/wikiLinkOpened",
        (state) => {
          state.section = "wiki";
          state.narrowPane = "detail";
        },
      )
      .addMatcher(
        (action) => wikiDetailTypes.includes(action.type),
        (state) => {
          state.narrowPane = "detail";
        },
      )
      .addMatcher(
        (action) => openedTypes.includes(action.type),
        (state) => {
          state.narrowPane = "detail";
        },
      );
  },
});

export const {
  sectionChosen,
  selected,
  narrowBack,
  dialogOpened,
  dialogClosed,
  noticeShown,
  noticeDismissed,
  toastDismissed,
  agentViewChosen,
  agentFocused,
  sidebarToggled,
} = uiSlice.actions;
export const uiReducer = uiSlice.reducer;

/** The newest toast as a Notice (without its id and count), or null when the queue is empty. */
export const lastNotice = (state: { readonly ui: UiState }): Notice | null => {
  const newest = state.ui.toasts[state.ui.toasts.length - 1];
  if (newest === undefined) {
    return null;
  }
  return {
    severity: newest.severity,
    message: newest.message,
    detail: newest.detail,
    action: newest.action,
    undo: newest.undo,
    key: newest.key,
  };
};
