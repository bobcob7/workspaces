import { createSlice, type PayloadAction } from "@reduxjs/toolkit";
import { toAppError, type AppError, type AskMark, type AskStarted, type AskTimings } from "../../api";
import { createAppThunk } from "../../thunk";
import { attachKey, messageKeys, openTerminal, typeMessage } from "../terminals/terminalsSlice";
import { sectionChosen, selected } from "../ui/uiSlice";
import { attachSettle } from "./actionsSlice";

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
  /** The question was typed into the agent's terminal. */
  readonly sent: boolean;
  readonly marks: Readonly<Partial<Record<AskMark, number>>>;
  /** The merged timings.json, after the first record; null before. */
  readonly timings: AskTimings | null;
  /**
   * Closed while starting: the dialog is kept, hidden, so the Ask button can
   * show it again without starting a second agent. Shown again on failure.
   */
  readonly hidden: boolean;
}

export interface AskState {
  readonly dialog: AskDialogState | null;
}

export const firstTokenWindow = 180_000;
export const firstTokenPoll = 1000;

const initialState: AskState = { dialog: null };

const delay = (ms: number): Promise<void> => new Promise((resolve) => setTimeout(resolve, ms));

/** Records the dialog's marks; a failure is ignored (timings are diagnostics). */
export const recordAskTimings = createAppThunk<void, void>("ask/recordTimings", async (_arg, { extra, getState, dispatch }) => {
  const dialog = getState().ask.dialog;
  if (!dialog?.started) return;
  const marks: Partial<Record<AskMark, number>> = {};
  for (const mark of Object.keys(dialog.marks) as AskMark[]) {
    const at = dialog.marks[mark];
    if (at !== undefined) marks[mark] = at;
  }
  try {
    const timings = await extra.api.askTimingsRecord(dialog.started.id, marks);
    dispatch(askTimingsLoaded(timings));
  } catch {
    // Timings are diagnostics: a failed record changes nothing.
  }
});

/**
 * Polls the agent's transcript every second, for at most firstTokenWindow,
 * and marks first_token from the first assistant item. Stops when the
 * dialog closes or shows another agent.
 */
export const watchFirstToken = createAppThunk<void, void>("ask/watchFirstToken", async (_arg, { extra, getState, dispatch }) => {
  const started = getState().ask.dialog?.started;
  if (!started || started.session === null) return;
  const session = started.session;
  const t0 = getState().ask.dialog?.marks.t0 ?? 0;
  const deadline = Date.now() + firstTokenWindow;
  let offset = 0;
  const current = (): boolean => getState().ask.dialog?.started?.id === started.id;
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
 * Types a question into the Ask agent's terminal. Before the agent is ready
 * the question is held instead and false is returned; the dialog sends it
 * once the start succeeds.
 */
export const sendAskQuestion = createAppThunk<boolean, string>(
  "ask/sendQuestion",
  async (text, { extra, dispatch, getState, rejectWithValue }) => {
    const dialog = getState().ask.dialog;
    if (dialog?.phase !== "ready" || dialog.started === null) {
      dispatch(askQuestionHeld(text));
      return false;
    }
    const started = dialog.started;
    try {
      if (started.session === null) {
        return rejectWithValue({ code: "usage", message: "This agent has no session to type into; open it in Agents." });
      }
      dispatch(sectionChosen("agents"));
      dispatch(selected(started.id));
      const key = attachKey(started.session);
      const open = (): boolean => getState().terminals.items.some((t) => t.key === key && t.state === "open");
      if (!open()) {
        await dispatch(
          openTerminal({
            key,
            title: started.id,
            spec: { kind: "attach", sessionId: started.session, cwd: started.path },
          }),
        );
        if (!open()) {
          return rejectWithValue({ code: "attach_failed", message: `Couldn't attach to ${started.id}.` });
        }
        await delay(attachSettle);
      }
      await typeMessage(extra.terminals, key, messageKeys(text));
      dispatch(askSent());
      dispatch(askDialogClosed());
      return true;
    } catch (err: unknown) {
      return rejectWithValue(toAppError(err));
    }
  },
);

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
      };
    },
    askDialogClosed: (state) => {
      if (state.dialog?.phase === "starting") {
        state.dialog.hidden = true;
        return;
      }
      state.dialog = null;
    },
    askDialogShown: (state) => {
      if (state.dialog === null) return;
      state.dialog.hidden = false;
    },
    askMarked: (state, action: PayloadAction<{ mark: AskMark; at: number }>) => {
      if (state.dialog === null) return;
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
    askTimingsLoaded: (state, action: PayloadAction<AskTimings>) => {
      if (state.dialog === null) return;
      state.dialog.timings = action.payload;
    },
  },
  extraReducers: (builder) => {
    builder
      .addCase(sendAskQuestion.pending, (state) => {
        if (state.dialog === null || state.dialog.phase !== "ready") return;
        state.dialog.error = null;
      })
      .addCase(sendAskQuestion.rejected, (state, action) => {
        if (state.dialog === null || state.dialog.phase !== "ready") return;
        state.dialog.error = action.payload ?? toAppError(action.error);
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
  askTimingsLoaded,
} = askSlice.actions;
export const askReducer = askSlice.reducer;
