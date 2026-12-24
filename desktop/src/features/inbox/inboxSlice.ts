import { createAction, createSlice, type PayloadAction } from "@reduxjs/toolkit";
import { toAppError, type FeedItem, type FeedItemType, type FeedState } from "../../api";
import { createRefreshQueue } from "../../refetch";
import type { RootState } from "../../store";
import { createAppThunk } from "../../thunk";

export interface InboxState {
  readonly items: readonly FeedItem[];
  readonly status: FeedState["status"];
  /** The open item's id. It may name an item that hasn't loaded yet, or has gone. */
  readonly selected: string | null;
  /** Free text not yet sent, by item id. Kept in memory only. */
  readonly drafts: Readonly<Record<string, string>>;
  /** A snapshot of an answered feed has arrived, so an id that isn't in `items` has gone. */
  readonly loaded: boolean;
  readonly loading: boolean;
  /** A fetch was asked for while one was in flight. */
  readonly refreshQueued: boolean;
}

const initialState: InboxState = {
  items: [],
  status: "loading",
  selected: null,
  drafts: {},
  loaded: false,
  loading: false,
  refreshQueued: false,
};

/** Shows an item in the Inbox, from the list, a link or a notification. */
export const itemOpened = createAction<string>("inbox/itemOpened");

const knownTypes: Readonly<Record<FeedItemType, true>> = {
  question: true,
  approval: true,
  message: true,
  loop_blocked: true,
  blocked_action: true,
  untrusted: true,
};

const queue = createRefreshQueue<RootState>("inbox", (state) => state.inbox.refreshQueued);

/** Reads the watcher's last snapshot; asking again while this runs reads once more afterwards. */
export const fetchFeed = createAppThunk<FeedState, void>(
  "inbox/fetch",
  async (_arg, { extra, getState, dispatch, rejectWithValue }) => {
    try {
      return await queue.run(() => extra.api.feedGet(), { getState, dispatch }, () => void dispatch(fetchFeed()));
    } catch (err: unknown) {
      return rejectWithValue(toAppError(err));
    }
  },
  { condition: (_arg, { getState }) => !getState().inbox.loading, dispatchConditionRejection: true },
);

const inboxSlice = createSlice({
  name: "inbox",
  initialState,
  reducers: {
    draftChanged: (state, action: PayloadAction<{ readonly id: string; readonly text: string }>) => {
      const { id, text } = action.payload;
      if (text === "") {
        delete state.drafts[id];
        return;
      }
      state.drafts[id] = text;
    },
  },
  extraReducers: (builder) => {
    builder
      .addCase(itemOpened, (state, action) => {
        state.selected = action.payload;
      })
      .addCase(fetchFeed.pending, (state) => {
        state.loading = true;
      })
      .addCase(fetchFeed.fulfilled, (state, action) => {
        const { status, items } = action.payload;
        state.loading = false;
        state.status = status;
        state.items = items.filter((item) => Object.hasOwn(knownTypes, item.type)) as typeof state.items;
        state.loaded ||= status === "ready" || items.length > 0;
      })
      .addCase(fetchFeed.rejected, (state, action) => {
        if (!action.meta.condition) {
          state.loading = false;
        }
      });
    queue.addCases(builder, fetchFeed);
  },
});

export const { draftChanged } = inboxSlice.actions;
export const inboxReducer = inboxSlice.reducer;

export type Selection =
  | { readonly kind: "none" }
  | { readonly kind: "loading" }
  /** Loaded, and not in the snapshot. */
  | { readonly kind: "gone"; readonly id: string }
  | { readonly kind: "item"; readonly item: FeedItem };

/** What the detail pane shows. Returns a new object each call, so select it with a shallow comparison. */
export const selectionOf = ({ selected, items, loaded }: InboxState): Selection => {
  if (selected === null) {
    return { kind: "none" };
  }
  const item = items.find((candidate) => candidate.id === selected);
  if (item !== undefined) {
    return { kind: "item", item };
  }
  return loaded ? { kind: "gone", id: selected } : { kind: "loading" };
};

/** A workspace's open items, oldest first. Returns a new array each call, so select it with a shallow comparison. */
export const waitingFor = (items: readonly FeedItem[], workspaceId: string): readonly FeedItem[] =>
  items
    .filter((item) => item.open && item.workspace === workspaceId)
    .sort((a, b) => Date.parse(a.createdAt) - Date.parse(b.createdAt));
