import { useCallback, useEffect, useState, type JSX } from "react";
import { Button, useMediaQuery } from "@mui/material";
import { shallowEqual } from "react-redux";
import { toAppError, type FeedItem } from "../../api";
import { useAppDispatch, useAppSelector } from "../../store";
import { PHONE_QUERY } from "../../styles/breakpoints";
import { createAppThunk } from "../../thunk";
import { Banner } from "../../ui/Banner";
import { EmptyState } from "../../ui/EmptyState";
import { InboxIcon } from "../../ui/icons";
import { ListSkeleton } from "../../ui/ListSkeleton";
import { PaneHeader } from "../../ui/PaneHeader";
import { fetchFeed, selectionOf } from "./inboxSlice";
import { MessageCard, plainText } from "./MessageCard";
import { QuestionCard } from "./QuestionCard";
import styles from "./Inbox.module.css";

const loadItem = createAppThunk<FeedItem, string>("inbox/loadItem", async (id, { extra, rejectWithValue }) => {
  try {
    return await extra.api.feedItem(id);
  } catch (err: unknown) {
    return rejectWithValue(toAppError(err));
  }
});

const answerItem = createAppThunk<void, { readonly id: string; readonly text: string }>(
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

// A failure is left alone: the item stays open, and showing it again tries again.
const markRead = createAppThunk<void, string>("inbox/read", async (id, { extra }) => {
  await extra.api.feedRead([id]).catch(() => undefined);
});

/** The snapshot's item, with what `feed_item` said of it: the whole body, and how it closed. */
const merged = (item: FeedItem, full: FeedItem | null): FeedItem => {
  if (full === null || full.id !== item.id) {
    return item;
  }
  const whole = item.truncated && !full.truncated ? { ...item, body: full.body, truncated: false } : item;
  return item.open && !full.open ? { ...whole, open: false, closed: full.closed, answer: full.answer } : whole;
};

const ItemPane = ({ item: snapshot }: { readonly item: FeedItem }): JSX.Element => {
  const dispatch = useAppDispatch();
  const phone = useMediaQuery(PHONE_QUERY);
  const narrowPane = useAppSelector((s) => s.ui.narrowPane);
  const [full, setFull] = useState<FeedItem | null>(null);
  const [error, setError] = useState<string | null>(null);
  const item = merged(snapshot, full);
  const { id } = snapshot;

  const load = useCallback(async (): Promise<void> => {
    setError(null);
    const result = await dispatch(loadItem(id));
    if (loadItem.fulfilled.match(result)) {
      setFull(result.payload);
    } else {
      setError(result.payload?.message ?? "Couldn't load the item");
    }
  }, [dispatch, id]);

  useEffect(() => {
    if (snapshot.truncated) {
      void load();
    }
  }, [snapshot.truncated, load]);

  const answer = async (text: string): Promise<void> => {
    const result = await dispatch(answerItem({ id, text }));
    if (answerItem.rejected.match(result)) {
      if (result.payload?.code === "already_answered") {
        // The snapshot may lag, so ask for the item itself to show the other answer.
        void load();
        void dispatch(fetchFeed());
      }
      throw result.payload ?? result.error;
    }
  };

  const read = useCallback((readId: string) => void dispatch(markRead(readId)), [dispatch]);

  return (
    <div className={styles.pane}>
      <PaneHeader title={plainText(item.title)} actions={[]} />
      <div className={styles.content}>
        {error !== null && item.truncated && (
          <Banner severity="error" action={<Button onClick={() => void load()}>Retry</Button>}>
            Couldn't load the whole text: {plainText(error)}
          </Banner>
        )}
        {item.type === "question" ? (
          <QuestionCard key={item.id} item={item} onAnswer={answer} />
        ) : (
          <MessageCard key={item.id} item={item} shown={!phone || narrowPane === "detail"} onRead={read} />
        )}
      </div>
    </div>
  );
};

/** The Inbox's detail pane: one item's card. */
export const InboxPane = (): JSX.Element => {
  const selection = useAppSelector((s) => selectionOf(s.inbox), shallowEqual);
  const empty = useAppSelector((s) => s.inbox.items.length === 0);
  const icon = <InboxIcon size={20} />;
  switch (selection.kind) {
    case "item":
      return <ItemPane key={selection.item.id} item={selection.item} />;
    case "none":
      return (
        <div className={styles.blank}>
          <EmptyState title={empty ? "Nothing selected" : "Select an item"} icon={icon}>
            {empty ? "Select an item when one arrives." : "Questions and messages from your agents show here."}
          </EmptyState>
        </div>
      );
    case "loading":
    case "gone":
      return (
        <div className={styles.pane}>
          <PaneHeader title="Inbox" actions={[]} />
          {selection.kind === "loading" ? (
            <ListSkeleton rows={3} label="Loading the item" />
          ) : (
            <div className={styles.blank}>
              <EmptyState title="This item is no longer here" icon={icon}>
                It may have been removed with its workspace.
              </EmptyState>
            </div>
          )}
        </div>
      );
  }
};
