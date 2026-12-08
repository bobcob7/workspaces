import { createSlice } from "@reduxjs/toolkit";
import { toAppError, type MailMessage, type MailSent } from "../../api";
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
}

const initialState: MailState = { byWorkspace: {} };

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
      void dispatch(fetchMail({ workspaceId, environment }));
      return sent;
    } catch (err: unknown) {
      const error = toAppError(err);
      dispatch(noticeShown({ severity: "error", message: error.message }));
      return rejectWithValue(error);
    }
  },
);

const mailSlice = createSlice({
  name: "mail",
  initialState,
  reducers: {},
  extraReducers: (builder) => {
    builder
      .addCase(fetchMail.pending, (state, action) => {
        const key = mailKey(action.meta.arg.workspaceId, action.meta.arg.environment);
        const current = state.byWorkspace[key];
        state.byWorkspace[key] = { messages: current?.messages ?? [], loaded: current?.loaded ?? false, loading: true };
      })
      .addCase(fetchMail.fulfilled, (state, action) => {
        state.byWorkspace[action.payload.key] = { messages: action.payload.messages, loaded: true, loading: false };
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

export const mailReducer = mailSlice.reducer;
