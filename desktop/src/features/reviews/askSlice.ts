import { createSlice, type PayloadAction } from "@reduxjs/toolkit";
import { toAppError, type AppError, type AskMark, type AskStarted, type AskTimings } from "../../api";
import { createAppThunk } from "../../thunk";
import { fetchConversation } from "../conversation/conversationSlice";
import type { ToolResult } from "../conversation/rows";

export type AskPhase = "starting" | "ready" | "failed";

export interface AskDialogState {
  readonly prKey: string;
  /** "owner/repo#n", for the title. */
  readonly about: string;
  readonly phase: AskPhase;
  readonly started: AskStarted | null;
  readonly error: AppError | null;
  /** The text in the question box. */
  readonly draft: string;
  /** A question submitted before the agent was ready, sent when it is. */
  readonly held: string | null;
  /** The question was sent to the agent. */
  readonly sent: boolean;
  readonly marks: Readonly<Partial<Record<AskMark, number>>>;
  /** The merged timings.json, after the first record; null before. */
  readonly timings: AskTimings | null;
  /**
   * Closed while starting: the dialog is kept, hidden, so the Ask button can
   * show it again without starting a second agent. Shown again on failure.
   */
  readonly hidden: boolean;
  /** A question is being typed into the terminal: Send is off until it settles. */
  readonly sending: boolean;
  /** The latest permission mode the transcript recorded; null until one shows. */
  readonly mode: string | null;
  /** The agent has answered, so a missing mode is worth a warning. */
  readonly sawAssistant: boolean;
  /** The last follow-up that couldn't be sent. */
  readonly followError: AppError | null;
}

/** What survives the dialog closing: the first-token watch keeps marking against it. */
export interface AskClosed {
  readonly started: AskStarted;
  readonly marks: Readonly<Partial<Record<AskMark, number>>>;
}

export interface AskState {
  readonly dialog: AskDialogState | null;
  readonly closed: AskClosed | null;
}

export const firstTokenWindow = 180_000;
export const firstTokenPoll = 1000;
/** How often the open dialog reads the Ask agent's transcript. */
export const askStreamPoll = 500;

const initialState: AskState = { dialog: null, closed: null };

/** The agent the first-token watch follows: the open dialog's, else the one it left behind. */
const tracked = (state: AskState): AskClosed | null => {
  if (state.dialog !== null) return state.dialog.started === null ? null : { started: state.dialog.started, marks: state.dialog.marks };
  return state.closed;
};

const delay = (ms: number): Promise<void> => new Promise((resolve) => setTimeout(resolve, ms));

/** Records the dialog's marks; a failure is ignored (timings are diagnostics). */
export const recordAskTimings = createAppThunk<void, void>("ask/recordTimings", async (_arg, { extra, getState, dispatch }) => {
  const track = tracked(getState().ask);
  if (track === null) return;
  const marks: Partial<Record<AskMark, number>> = {};
  for (const mark of Object.keys(track.marks) as AskMark[]) {
    const at = track.marks[mark];
    if (at !== undefined) marks[mark] = at;
  }
  try {
    const timings = await extra.api.askTimingsRecord(track.started.id, marks);
    dispatch(askTimingsLoaded(timings));
  } catch {
    // Timings are diagnostics: a failed record changes nothing.
  }
});

/**
 * Polls the agent's transcript every second, for at most firstTokenWindow,
 * and marks first_token from the first assistant item. Stops when the
 * another agent's ask opens. Closing the dialog does not stop it: the mark
 * is kept against the agent, not the dialog.
 */
export const watchFirstToken = createAppThunk<void, void>("ask/watchFirstToken", async (_arg, { extra, getState, dispatch }) => {
  const track = tracked(getState().ask);
  if (track === null || track.started.session === null) return;
  const started = track.started;
  const session = track.started.session;
  const t0 = track.marks.t0 ?? 0;
  const deadline = Date.now() + firstTokenWindow;
  let offset = 0;
  const current = (): boolean => tracked(getState().ask)?.started.id === started.id;
  while (current() && Date.now() < deadline) {
    try {
      const chunk = await extra.api.readTranscript(session, offset, started.id);
      offset = chunk.next;
      if (!current()) return;
      // An older transcript (a reused session) must not give a first token before this ask started.
      const first = chunk.items.find((item) => item.kind === "assistant" && item.at !== null && Date.parse(item.at) >= t0);
      if (first?.at) {
        dispatch(askMarked({ mark: "first_token", at: Date.parse(first.at) }));
        void dispatch(recordAskTimings());
        return;
      }
    } catch {
      // A transcript that can't be read yet is retried until the window ends.
    }
    await delay(firstTokenPoll);
  }
});

/**
 * Sends a question to the Ask agent, which takes it as a follow-up in the
 * same session. Before the agent is ready the question is held instead and
 * false is returned; the dialog sends it once the start succeeds. The dialog
 * stays open: the answer streams into it.
 */
export const sendAskQuestion = createAppThunk<boolean, string>(
  "ask/sendQuestion",
  async (text, { extra, dispatch, getState, rejectWithValue }) => {
    const dialog = getState().ask.dialog;
    if (dialog?.phase !== "ready" || dialog.started === null) {
      dispatch(askQuestionHeld(text));
      return false;
    }
    try {
      await extra.api.askSend(dialog.started.id, text);
      dispatch(askSent());
      dispatch(askDraftChanged(""));
      return true;
    } catch (err: unknown) {
      return rejectWithValue(toAppError(err));
    }
  },
  {
    // A second send while one is on its way would ask the question twice.
    condition: (_text, { getState }) => getState().ask.dialog?.sending !== true,
  },
);

/**
 * Reads the Ask agent's transcript every askStreamPoll ms while its dialog is
 * is shown, ready and has a session, so the answer streams into the dialog.
 * It notes the permission mode and the first assistant item as they come. A
 * hidden dialog pauses it; it stops when the dialog closes or is replaced by
 * another Ask (even for the same agent).
 */
export const streamAsk = createAppThunk<void, void>("ask/stream", async (_arg, { getState, dispatch }) => {
  const first = getState().ask.dialog;
  if (first?.phase !== "ready" || first.started === null || first.started.session === null) return;
  const id = first.started.id;
  const sessionId = first.started.session;
  // The dialog's t0 is this loop's ownership token: a newer Ask for the same agent replaces the dialog, so the old loop ends.
  const t0 = first.marks.t0;
  const owned = (): boolean => {
    const dialog = getState().ask.dialog;
    return dialog?.phase === "ready" && dialog.started?.id === id && dialog.marks.t0 === t0;
  };
  // A hidden dialog keeps its loop idle, so showing it again resumes the stream.
  const visible = (): boolean => getState().ask.dialog?.hidden === false;
  while (owned()) {
    if (visible()) {
      const result = await dispatch(fetchConversation({ sessionId, workspaceId: null }));
      if (!owned()) return;
      if (fetchConversation.fulfilled.match(result)) {
        const chunk = result.payload.chunk;
        if (chunk.permissionMode !== null) dispatch(askModeSeen(chunk.permissionMode));
        if (chunk.items.some((item) => item.kind === "assistant")) dispatch(askAssistantSeen());
      }
    }
    await delay(askStreamPoll);
  }
});

/** Why the Ask agent may wait for a permission, or null when it is in auto mode (or nothing is known yet). */
export const askModeWarning = (dialog: AskDialogState): string | null => {
  if (dialog.mode === "auto") return null;
  if (dialog.mode !== null) return `Not in auto mode (${dialog.mode}), may wait for permission`;
  if (dialog.sawAssistant) return "Couldn't confirm auto mode, may wait for permission";
  return null;
};

/**
 * The refusal texts Claude Code writes (pinned in askSlice.test.ts), each
 * anchored so an ordinary file or git error that merely contains "denied" is
 * not shown as a refusal.
 */
const denialPatterns: readonly RegExp[] = [
  /^Permission to use \S[\s\S]* has been denied/,
  /^The tool call was denied\b/,
  /^Permission for this action was denied by the Claude Code auto mode classifier/,
  /^Action denied by the Claude Code auto mode classifier/,
  /\bno approval surface\b/,
];

/** A tool result that a permission rule or the auto mode classifier refused. */
export const isDenial = (row: ToolResult): boolean => row.isError && denialPatterns.some((pattern) => pattern.test(row.text.trimStart()));

const askSlice = createSlice({
  name: "ask",
  initialState,
  reducers: {
    askDialogOpened: (state, action: PayloadAction<{ prKey: string; about: string; t0: number }>) => {
      // Try again after a failure keeps the question that was typed.
      const draft = state.dialog?.prKey === action.payload.prKey ? state.dialog.draft : "";
      state.dialog = {
        prKey: action.payload.prKey,
        about: action.payload.about,
        phase: "starting",
        started: null,
        error: null,
        draft,
        held: null,
        sent: false,
        marks: { t0: action.payload.t0 },
        timings: null,
        hidden: false,
        sending: false,
        mode: null,
        sawAssistant: false,
        followError: null,
      };
    },
    askDialogClosed: (state) => {
      if (state.dialog?.phase === "starting") {
        state.dialog.hidden = true;
        return;
      }
      state.closed = state.dialog?.started ? { started: state.dialog.started, marks: state.dialog.marks } : null;
      state.dialog = null;
    },
    askDialogShown: (state) => {
      if (state.dialog === null) return;
      state.dialog.hidden = false;
    },
    askMarked: (state, action: PayloadAction<{ mark: AskMark; at: number }>) => {
      if (state.dialog === null) {
        if (state.closed !== null) state.closed.marks = { ...state.closed.marks, [action.payload.mark]: action.payload.at };
        return;
      }
      state.dialog.marks = { ...state.dialog.marks, [action.payload.mark]: action.payload.at };
    },
    askStartSucceeded: (state, action: PayloadAction<{ started: AskStarted; at: number }>) => {
      if (state.dialog === null) return;
      state.dialog.phase = "ready";
      state.dialog.started = action.payload.started;
      state.dialog.marks = {
        ...state.dialog.marks,
        ipc_returned: action.payload.at,
        ready_for_input: action.payload.at,
      };
    },
    askStartFailed: (state, action: PayloadAction<AppError>) => {
      if (state.dialog === null) return;
      state.dialog.phase = "failed";
      state.dialog.error = action.payload;
      state.dialog.held = null;
      state.dialog.hidden = false;
    },
    askDraftChanged: (state, action: PayloadAction<string>) => {
      if (state.dialog === null) return;
      state.dialog.draft = action.payload;
    },
    askQuestionHeld: (state, action: PayloadAction<string>) => {
      if (state.dialog === null || state.dialog.phase !== "starting") return;
      state.dialog.held = action.payload;
    },
    askSent: (state) => {
      if (state.dialog === null) return;
      state.dialog.sent = true;
    },
    askModeSeen: (state, action: PayloadAction<string>) => {
      if (state.dialog === null) return;
      state.dialog.mode = action.payload;
    },
    askAssistantSeen: (state) => {
      if (state.dialog === null) return;
      state.dialog.sawAssistant = true;
    },
    askTimingsLoaded: (state, action: PayloadAction<AskTimings>) => {
      if (state.dialog === null) return;
      state.dialog.timings = action.payload;
    },
  },
  extraReducers: (builder) => {
    builder
      .addCase(sendAskQuestion.pending, (state) => {
        if (state.dialog === null || state.dialog.phase !== "ready") return;
        state.dialog.followError = null;
        state.dialog.sending = true;
      })
      .addCase(sendAskQuestion.fulfilled, (state) => {
        if (state.dialog !== null) state.dialog.sending = false;
      })
      .addCase(sendAskQuestion.rejected, (state, action) => {
        if (state.dialog === null || state.dialog.phase !== "ready") return;
        state.dialog.sending = false;
        state.dialog.followError = action.payload ?? toAppError(action.error);
        // The dialog may have been closed while the question was held: show the failure again (the draft still holds the question).
        state.dialog.hidden = false;
      });
  },
});

export const {
  askDialogOpened,
  askDialogClosed,
  askDialogShown,
  askMarked,
  askStartSucceeded,
  askStartFailed,
  askDraftChanged,
  askQuestionHeld,
  askSent,
  askModeSeen,
  askAssistantSeen,
  askTimingsLoaded,
} = askSlice.actions;
export const askReducer = askSlice.reducer;
