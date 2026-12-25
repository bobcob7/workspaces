import { useCallback, useEffect, useState, type JSX } from "react";
import { Button, useMediaQuery } from "@mui/material";
import { shallowEqual } from "react-redux";
import { toAppError, type AppError, type FeedItem } from "../../api";
import { useAppDispatch, useAppSelector } from "../../store";
import { PHONE_QUERY } from "../../styles/breakpoints";
import { Banner } from "../../ui/Banner";
import { EmptyState } from "../../ui/EmptyState";
import { InboxIcon } from "../../ui/icons";
import { ListSkeleton } from "../../ui/ListSkeleton";
import { PaneHeader } from "../../ui/PaneHeader";
import { plainText } from "./agentText";
import { BlockedCard } from "./BlockedCard";
import { answerItem, fetchFeed, itemOf, loadItem, markRead, selectionOf } from "./inboxSlice";
import { MessageCard } from "./MessageCard";
import { QuestionCard } from "./QuestionCard";
import { UntrustedCard } from "./UntrustedCard";
import styles from "./Inbox.module.css";

interface ItemPaneProps {
  readonly item: FeedItem;
  /** Called once an answer is stored. */
  readonly onAnswered?: () => void;
}

const ItemPane = ({ item: snapshot, onAnswered }: ItemPaneProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const phone = useMediaQuery(PHONE_QUERY);
  const narrowPane = useAppSelector((s) => s.ui.narrowPane);
  const item = useAppSelector((s) => itemOf(s.inbox, snapshot), shallowEqual);
  const [error, setError] = useState<string | null>(null);
  const { id } = snapshot;

  const load = useCallback(async (): Promise<void> => {
    setError(null);
    const result = await dispatch(loadItem(id));
    if (loadItem.rejected.match(result)) {
      setError(result.payload?.message ?? "Couldn't load the item");
    }
  }, [dispatch, id]);

  // An answer that arrives later is cut too, so it is read again.
  const answeredAt = snapshot.answer?.at;
  useEffect(() => {
    if (snapshot.truncated) {
      void load();
    }
  }, [snapshot.truncated, answeredAt, snapshot.blocked?.delivery, load]);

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
    onAnswered?.();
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
        ) : item.type === "blocked_action" ? (
          <BlockedCard key={item.id} item={item} />
        ) : item.type === "untrusted" ? (
          <UntrustedCard key={item.id} item={item} />
        ) : (
          <MessageCard key={item.id} item={item} shown={!phone || narrowPane === "detail"} onRead={read} />
        )}
      </div>
    </div>
  );
};

/**
 * An item the snapshot doesn't list. A large or old feed leaves items out that `feed_item` still
 * finds, so only `no_message` says that it has gone. It is read again after each read of the feed,
 * which is all that would otherwise update it.
 */
const Unlisted = ({ id }: { readonly id: string }): JSX.Element => {
  const dispatch = useAppDispatch();
  const item = useAppSelector((s) => s.inbox.whole[id]);
  const snapshot = useAppSelector((s) => s.inbox.items);
  const [failure, setFailure] = useState<AppError | null>(null);
  const load = useCallback(async (): Promise<void> => {
    const result = await dispatch(loadItem(id));
    setFailure(loadItem.rejected.match(result) ? toAppError(result.payload ?? result.error) : null);
  }, [dispatch, id]);
  useEffect(() => void load(), [load, snapshot]);

  if (item !== undefined) {
    return (
      <>
        {failure !== null && (
          <Banner severity="error" action={<Button onClick={() => void load()}>Retry</Button>}>
            Couldn't refresh the item: {plainText(failure.message)}
          </Banner>
        )}
        <ItemPane item={item} onAnswered={() => void load()} />
      </>
    );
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
  const feedError = useAppSelector((s) => s.inbox.error);
  const dispatch = useAppDispatch();
  const unsupported = useAppSelector((s) => s.inbox.status === "unsupported");
  const icon = <InboxIcon size={20} />;
  // The list says why, and no item can be read.
  if (unsupported) {
    return (
      <div className={styles.blank}>
        <EmptyState title="Nothing selected" icon={icon}>
          The inbox needs a newer ws.
        </EmptyState>
      </div>
    );
  }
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
          {feedError === null ? (
            <ListSkeleton rows={3} label="Loading the item" />
          ) : (
            <div className={styles.content}>
              <Banner severity="error" action={<Button onClick={() => void dispatch(fetchFeed())}>Retry</Button>}>
                Couldn't load the inbox: {plainText(feedError)}
              </Banner>
            </div>
          )}
        </div>
      );
    case "gone":
      return <Unlisted key={selection.id} id={selection.id} />;
  }
};
