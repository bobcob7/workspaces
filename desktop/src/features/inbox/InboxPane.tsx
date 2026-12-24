import { useCallback, useEffect, useState, type JSX } from "react";
import { Button, useMediaQuery } from "@mui/material";
import { shallowEqual } from "react-redux";
import { toAppError, type AppError, type FeedItem } from "../../api";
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

/** The snapshot's item, with what `feed_item` said of it: what was cut or left out, and how it closed. */
const merged = (item: FeedItem, full: FeedItem | null): FeedItem => {
  if (full === null || full.id !== item.id) {
    return item;
  }
  const now = item.open && !full.open ? { ...item, open: false, closed: full.closed, answer: full.answer } : item;
  // An answer given since `full` was read is still cut, so `full` doesn't make the item whole.
  const covered = item.answer === null || full.answer?.at === item.answer.at;
  if (!item.truncated || full.truncated || !covered) {
    return now;
  }
  const { body, options, blocked, untrusted } = full;
  // The delivery and its held reason are the snapshot's, which is newer.
  const answer = now.answer === null || full.answer === null ? now.answer : { ...now.answer, text: full.answer.text };
  return { ...now, body, options, blocked, untrusted, answer, truncated: false };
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

  // An answer that arrives later is cut too, so it is read again.
  const answeredAt = snapshot.answer?.at;
  useEffect(() => {
    if (snapshot.truncated) {
      void load();
    }
  }, [snapshot.truncated, answeredAt, load]);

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

/**
 * An item the snapshot doesn't list. A large or old feed leaves items out that `feed_item` still
 * finds, so only `no_message` says that it has gone.
 */
const Unlisted = ({ id }: { readonly id: string }): JSX.Element => {
  const dispatch = useAppDispatch();
  const [item, setItem] = useState<FeedItem | null>(null);
  const [failure, setFailure] = useState<AppError | null>(null);
  const load = useCallback(async (): Promise<void> => {
    setFailure(null);
    const result = await dispatch(loadItem(id));
    if (loadItem.fulfilled.match(result)) {
      setItem(result.payload);
    } else {
      setFailure(toAppError(result.payload ?? result.error));
    }
  }, [dispatch, id]);
  useEffect(() => void load(), [load]);

  if (item !== null) {
    return <ItemPane item={item} />;
  }
  return (
    <div className={styles.pane}>
      <PaneHeader title="Inbox" actions={[]} />
      {failure === null && <ListSkeleton rows={3} label="Loading the item" />}
      {failure?.code === "no_message" && (
        <div className={styles.blank}>
          <EmptyState title="This item is no longer here" icon={<InboxIcon size={20} />}>
            It may have been removed with its workspace.
          </EmptyState>
        </div>
      )}
      {failure !== null && failure.code !== "no_message" && (
        <div className={styles.content}>
          <Banner severity="error" action={<Button onClick={() => void load()}>Retry</Button>}>
            Couldn't load the item: {plainText(failure.message)}
          </Banner>
        </div>
      )}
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
      return (
        <div className={styles.pane}>
          <PaneHeader title="Inbox" actions={[]} />
          <ListSkeleton rows={3} label="Loading the item" />
        </div>
      );
    case "gone":
      return <Unlisted key={selection.id} id={selection.id} />;
  }
};
