import { createAction, createSlice, type PayloadAction } from "@reduxjs/toolkit";
import { toAppError, type MailBatch, type MailMessage, type MailSent } from "../../api";
import { createAppThunk } from "../../thunk";
import { noticeShown } from "../ui/uiSlice";

export interface WorkspaceMail {
  readonly messages: MailMessage[];
  readonly loaded: boolean;
  /** A read is in flight, so another isn't started. */
  readonly loading: boolean;
}

export interface MailState {
  /** The messages to and from the person, by `mailKey`. */
  readonly byWorkspace: Readonly<Record<string, WorkspaceMail>>;
  /** Where each workspace's watch continues, and whether the daemon behind it is gone ("mailbox offline"). */
  readonly watch: Readonly<Record<string, WatchState>>;
}

export interface WatchState {
  readonly nextSeq: number;
  readonly offline: boolean;
  /** Watches in a row that failed for a reason other than the daemon being gone, or ended cleanly; a batch resets it. */
  readonly failures: number;
}

const initialState: MailState = { byWorkspace: {}, watch: {} };

const localEnvironment = "local";

/** The key of a workspace's mail: its environment and its id. */
export const mailKey = (workspaceId: string, environment: string = localEnvironment): string => `${environment}/${workspaceId}`;

export interface MailTarget {
  readonly workspaceId: string;
  readonly environment?: string;
}

export interface MailRead extends MailTarget {
  readonly openOnly?: boolean;
}

interface Listed {
  readonly key: string;
  readonly messages: MailMessage[];
}

/** Lists a workspace's messages. A failure keeps the last list and raises no toast: the view polls. */
export const fetchMail = createAppThunk<Listed, MailRead>(
  "mail/fetch",
  async ({ workspaceId, environment = localEnvironment, openOnly = false }, { extra, rejectWithValue }) => {
    try {
      return { key: mailKey(workspaceId, environment), messages: await extra.api.mailList(workspaceId, environment, openOnly) };
    } catch (err: unknown) {
      return rejectWithValue(toAppError(err));
    }
  },
  { condition: (target, { getState }) => getState().mail.byWorkspace[mailKey(target.workspaceId, target.environment)]?.loading !== true },
);

export interface MailSend extends MailTarget {
  readonly kind: string;
  readonly text: string;
  readonly replyTo?: string | null;
}

/** Sends a message from the person to a workspace; a failure is a toast. */
export const sendMail = createAppThunk<MailSent, MailSend>(
  "mail/send",
  async ({ workspaceId, environment = localEnvironment, kind, text, replyTo = null }, { dispatch, extra, rejectWithValue }) => {
    try {
      const sent = await extra.api.mailSend(workspaceId, environment, kind, text, replyTo);
      void dispatch(fetchMail({ workspaceId, environment }));
      return sent;
    } catch (err: unknown) {
      const error = toAppError(err);
      dispatch(noticeShown({ severity: "error", message: error.message }));
      return rejectWithValue(error);
    }
  },
);

export interface MailReply extends MailTarget {
  readonly id: string;
  readonly text: string;
  /** Decides an approval request; leave out for a plain answer. */
  readonly allow?: boolean;
}

/** Answers a question, or decides an approval request; a failure is a toast. */
export const replyMail = createAppThunk<MailSent, MailReply>(
  "mail/reply",
  async ({ workspaceId, environment = localEnvironment, id, text, allow }, { dispatch, extra, rejectWithValue }) => {
    try {
      const sent = await extra.api.mailReply(id, text, allow);
      // The answer may not come back in this list: a child's request on its parent's tab is one.
      dispatch(mailAnswered(id));
      void dispatch(fetchMail({ workspaceId, environment }));
      return sent;
    } catch (err: unknown) {
      const error = toAppError(err);
      if (error.code === "already_answered") {
        dispatch(mailAnswered(id));
      }
      dispatch(noticeShown({ severity: "error", message: error.message }));
      return rejectWithValue(error);
    }
  },
);

/** The answer to a message was taken, so it waits no longer. */
const mailAnswered = createAction<string>("mail/answered");

/**
 * Merges messages into a list by id: a message is replaced only by a copy with a higher or equal seq; ordered by seq.
 * An answered message stays answered: a state change keeps the seq, so a copy read before the answer looks as new.
 */
const mergeMessages = (known: readonly MailMessage[], incoming: readonly MailMessage[]): MailMessage[] => {
  const merged = new Map(known.map((message) => [message.id, message]));
  for (const message of incoming) {
    const have = merged.get(message.id);
    if (have === undefined || (message.seq >= have.seq && have.state !== "answered")) {
      merged.set(message.id, message);
    }
  }
  return [...merged.values()].toSorted((a, b) => a.seq - b.seq);
};

/** Waits `ms`, or until the signal aborts. */
const pause = (ms: number, signal: AbortSignal): Promise<void> =>
  new Promise((resolve) => {
    if (signal.aborted) {
      resolve();
      return;
    }
    const done = (): void => {
      clearTimeout(timer);
      signal.removeEventListener("abort", done);
      resolve();
    };
    const timer = setTimeout(done, ms);
    signal.addEventListener("abort", done);
  });

export interface BatchApplied {
  readonly key: string;
  readonly messages: MailMessage[];
  readonly nextSeq: number;
}

export interface MailWatch extends MailTarget {
  /** How long to wait before watching again after a failure; 5 s when left out. */
  readonly retryMs?: number;
  /** Stop after the first failure or clean end instead of watching again. */
  readonly once?: boolean;
}

const defaultRetryMs = 5000;

/** Whether the daemon behind a workspace's mailbox is gone. */
export const isMailboxOffline = (state: MailState, key: string): boolean => state.watch[key]?.offline === true;

/**
 * Watches a workspace's mailbox until the thunk is aborted: each batch is
 * applied by `seq`. A failure marks the mailbox offline when the daemon is
 * unavailable, raises no toast, and watches again after a pause; so does a
 * watch that ends cleanly (the daemon restarted, the stream ended). The pause
 * ends when the thunk is aborted.
 */
export const watchMail = createAppThunk<void, MailWatch>(
  "mail/watch",
  async ({ workspaceId, environment = localEnvironment, retryMs = defaultRetryMs, once = false }, { dispatch, extra, getState, signal }) => {
    const key = mailKey(workspaceId, environment);
    while (!signal.aborted) {
      try {
        await extra.api.mailWatch(workspaceId, environment, getState().mail.watch[key]?.nextSeq ?? 0, (batch: MailBatch) => {
          if (!signal.aborted) {
            dispatch(mailBatchApplied({ key, messages: batch.messages, nextSeq: batch.nextSeq }));
          }
        });
        if (once) {
          return;
        }
        dispatch(mailWatchEnded(key));
      } catch (err: unknown) {
        if (signal.aborted) {
          return;
        }
        if (toAppError(err).code === "daemon_unavailable") {
          dispatch(mailOffline(key));
        } else {
          dispatch(mailWatchEnded(key));
        }
        if (once) {
          return;
        }
      }
      await pause(retryMs, signal);
    }
  },
);

const mailSlice = createSlice({
  name: "mail",
  initialState,
  reducers: {
    /** Merges a watch batch: a message is replaced only by a copy with a higher or equal seq. */
    mailBatchApplied: (state, action: PayloadAction<BatchApplied>) => {
      const { key, messages, nextSeq } = action.payload;
      const current = state.byWorkspace[key] ?? { messages: [], loaded: false, loading: false };
      state.byWorkspace[key] = { ...current, messages: mergeMessages(current.messages, messages) };
      state.watch[key] = { nextSeq: Math.max(nextSeq, state.watch[key]?.nextSeq ?? 0), offline: false, failures: 0 };
    },
    mailOffline: (state, action: PayloadAction<string>) => {
      state.watch[action.payload] = { nextSeq: state.watch[action.payload]?.nextSeq ?? 0, offline: true, failures: state.watch[action.payload]?.failures ?? 0 };
    },
    /** A watch ended without a daemon outage: count it, so a persistent failure is visible in the state. The daemon answered, so the mailbox is no longer offline. */
    mailWatchEnded: (state, action: PayloadAction<string>) => {
      const current = state.watch[action.payload];
      state.watch[action.payload] = { nextSeq: current?.nextSeq ?? 0, offline: false, failures: (current?.failures ?? 0) + 1 };
    },
  },
  extraReducers: (builder) => {
    builder
      .addCase(mailAnswered, (state, action) => {
        for (const mail of Object.values(state.byWorkspace)) {
          const message = mail.messages.find((m) => m.id === action.payload);
          if (message !== undefined) {
            Object.assign(message, { state: "answered" });
          }
        }
      })
      .addCase(fetchMail.pending, (state, action) => {
        const key = mailKey(action.meta.arg.workspaceId, action.meta.arg.environment);
        const current = state.byWorkspace[key];
        state.byWorkspace[key] = { messages: current?.messages ?? [], loaded: current?.loaded ?? false, loading: true };
      })
      .addCase(fetchMail.fulfilled, (state, action) => {
        const current = state.byWorkspace[action.payload.key];
        state.byWorkspace[action.payload.key] = {
          messages: mergeMessages(current?.messages ?? [], action.payload.messages),
          loaded: true,
          loading: false,
        };
        // The daemon answered the read, so it is not gone.
        const watch = state.watch[action.payload.key];
        if (watch?.offline === true) {
          state.watch[action.payload.key] = { ...watch, offline: false };
        }
      })
      .addCase(fetchMail.rejected, (state, action) => {
        const key = mailKey(action.meta.arg.workspaceId, action.meta.arg.environment);
        const current = state.byWorkspace[key];
        if (current !== undefined) {
          state.byWorkspace[key] = { ...current, loading: false };
        }
      });
  },
});

export const { mailBatchApplied, mailOffline, mailWatchEnded } = mailSlice.actions;
export const mailReducer = mailSlice.reducer;
