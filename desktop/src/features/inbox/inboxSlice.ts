import { createAction, createSlice, type PayloadAction } from "@reduxjs/toolkit";
import { toAppError, type FeedAnswer, type FeedItem, type FeedItemType, type FeedState } from "../../api";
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
  /** Why the last read of the feed failed; null once one succeeds. */
  readonly error: string | null;
  /** Items read by themselves with `feed_item`, by id. `itemOf` reconciles one with the snapshot. */
  readonly whole: Readonly<Record<string, FeedItem>>;
}

const initialState: InboxState = {
  items: [],
  status: "loading",
  selected: null,
  drafts: {},
  loaded: false,
  loading: false,
  refreshQueued: false,
  error: null,
  whole: {},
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

/** Reads one item whole, and keeps it in `whole`. */
export const loadItem = createAppThunk<FeedItem, string>("inbox/loadItem", async (id, { extra, rejectWithValue }) => {
  try {
    return await extra.api.feedItem(id);
  } catch (err: unknown) {
    return rejectWithValue(toAppError(err));
  }
});

export const answerItem = createAppThunk<void, { readonly id: string; readonly text: string }>(
  "inbox/answer",
  async ({ id, text }, { extra, rejectWithValue }) => {
    try {
      await extra.api.feedAnswer(id, text);
      return undefined;
    } catch (err: unknown) {
      return rejectWithValue(toAppError(err));
    }
  },
);

/** Approves a blocked action, by the hash of the command that was shown. */
export const allowItem = createAppThunk<void, { readonly id: string; readonly sha256: string }>(
  "inbox/allow",
  async ({ id, sha256 }, { extra, rejectWithValue }) => {
    try {
      await extra.api.feedAllow(id, sha256);
      return undefined;
    } catch (err: unknown) {
      return rejectWithValue(toAppError(err));
    }
  },
);

// A failure is left alone: the item stays open, and showing it again tries again.
export const markRead = createAppThunk<void, string>("inbox/read", async (id, { extra }) => {
  await extra.api.feedRead([id]).catch(() => undefined);
});

/** Marks a blocked action read, which closes it. Unlike `markRead`, the person asked, so a failure is told. */
export const dismissItem = createAppThunk<void, string>("inbox/dismiss", async (id, { extra, rejectWithValue }) => {
  try {
    await extra.api.feedRead([id]);
    return undefined;
  } catch (err: unknown) {
    return rejectWithValue(toAppError(err));
  }
});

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
        state.error = null;
        state.status = status;
        state.items = items.filter((item) => Object.hasOwn(knownTypes, item.type)) as typeof state.items;
        state.loaded ||= status === "ready" || items.length > 0;
      })
      .addCase(fetchFeed.rejected, (state, action) => {
        if (!action.meta.condition) {
          state.loading = false;
          state.error = action.payload?.message ?? action.error.message ?? "the call failed";
        }
      })
      .addCase(loadItem.fulfilled, (state, action) => {
        state.whole[action.meta.arg] = action.payload as (typeof state.whole)[string];
      })
      .addCase(loadItem.rejected, (state, action) => {
        if (action.payload?.code === "no_message") {
          delete state.whole[action.meta.arg];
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

/**
 * A workspace's open questions, oldest first, which is what its waiting banner is for (design section 12).
 * An ended agent isn't waiting, so its questions are left out, though the Inbox keeps them.
 * Returns a new array each call, so select it with a shallow comparison. */
export const waitingFor = (items: readonly FeedItem[], workspaceId: string): readonly FeedItem[] =>
  items
    .filter((item) => item.type === "question" && item.open && !item.agentEnded && item.workspace === workspaceId)
    .sort((a, b) => Date.parse(a.createdAt) - Date.parse(b.createdAt));

/**
 * A workspace's open blocked actions, newest first: only the newest can still be allowed.
 * Returns a new array each call, so select it with a shallow comparison. */
export const blockedFor = (items: readonly FeedItem[], workspaceId: string): readonly FeedItem[] =>
  items
    .filter((item) => item.type === "blocked_action" && item.open && item.workspace === workspaceId)
    .sort((a, b) => Date.parse(b.createdAt) - Date.parse(a.createdAt));

/**
 * Whether an approval of `item`'s action may already have reached Claude: `ws` neither offers nor types
 * it again, though the item still says its delivery is held.
 */
export const maybeSent = (item: FeedItem): boolean => item.blocked?.allow_refused === "maybe_sent";

/** Whether `item`'s agent ended with the answer still on its way, so it will never see it. */
export const neverSeen = (agentEnded: boolean, delivery: FeedAnswer["delivery"] | undefined): boolean =>
  agentEnded && (delivery === "waiting" || delivery === "held");

/**
 * Whether another action was blocked in `item`'s workspace after it. A closed one counts too:
 * `ws` allows only the newest blocked action, open or not.
 */
export const blockedSince = (items: readonly FeedItem[], item: FeedItem): boolean =>
  items.some(
    (other) =>
      other.type === "blocked_action" && other.workspace === item.workspace && Date.parse(other.createdAt) > Date.parse(item.createdAt),
  );

/** The snapshot's item, with what `feed_item` said of it: what was cut or left out, and how it closed. */
const merged = (item: FeedItem, full: FeedItem | undefined): FeedItem => {
  if (full === undefined) {
    return item;
  }
  const now = item.open && !full.open ? { ...item, open: false, closed: full.closed, answer: full.answer } : item;
  // An answer given since `full` was read is still cut, so `full` doesn't make the item whole.
  const covered = item.answer === null || full.answer?.at === item.answer.at;
  if (!item.truncated || full.truncated || !covered) {
    return now;
  }
  const { body, options, untrusted } = full;
  // Whether it can be allowed, and whether an approval waits to be typed, are the snapshot's too.
  const blocked =
    full.blocked === null || item.blocked === null
      ? full.blocked
      : {
          ...full.blocked,
          allow: item.blocked.allow,
          allow_refused: item.blocked.allow_refused,
          delivery: item.blocked.delivery,
          held_reason: item.blocked.held_reason,
        };
  // The delivery and its held reason are the snapshot's, which is newer.
  const answer = now.answer === null || full.answer === null ? now.answer : { ...now.answer, text: full.answer.text };
  return { ...now, body, options, blocked, untrusted, answer, truncated: false };
};

/** A snapshot's item as whole as is known. Returns a new object for some items, so select it with a shallow comparison. */
export const itemOf = (state: InboxState, item: FeedItem): FeedItem => merged(item, state.whole[item.id]);
