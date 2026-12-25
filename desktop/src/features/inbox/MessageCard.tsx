import { useEffect, type JSX, type ReactNode, type RefObject } from "react";
import { Button } from "@mui/material";
import type { FeedItem, FeedItemType } from "../../api";
import { age } from "../../format";
import { useAppDispatch } from "../../store";
import { Card } from "../../ui/Card";
import { Tag } from "../../ui/Tag";
import { useNow } from "../../ui/useNow";
import { agentFocused } from "../ui/uiSlice";
import { WebLinkedText } from "./agentText";
import { askerName, useAgentKey } from "./asker";
import styles from "./Inbox.module.css";

/** How long a message is on screen before it counts as read. */
export const readAfter = 1000;

export interface ItemCardProps {
  readonly item: FeedItem;
  readonly tag?: ReactNode;
  /** "asked", for a question. */
  readonly verb?: string;
  /** Under the body, which scrolls: stays in sight. */
  readonly children?: ReactNode;
  readonly note?: string;
  /** Shown in place of the item's body, once the whole item is loaded. */
  readonly body?: ReactNode;
  readonly bodyRef?: RefObject<HTMLDivElement | null>;
  readonly onBodyScroll?: () => void;
}

/** The frame of every item: who, when and the whole body. */
export const ItemCard = ({ item, tag, verb, note, children, body, bodyRef, onBodyScroll }: ItemCardProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const agentKey = useAgentKey(item.workspace);
  const now = useNow();
  const name = askerName(item);
  return (
    <div className={styles.card}>
      <Card
        as="div"
        title={
          agentKey === null ? (
            name
          ) : (
            <button type="button" className={styles.agent} onClick={() => dispatch(agentFocused(agentKey))}>
              {name}
            </button>
          )
        }
        actions={
          <>
            {tag !== undefined && <Tag>{tag}</Tag>}
            <span className={styles.muted}>{[verb, age(item.createdAt, now)].filter(Boolean).join(" ")}</span>
          </>
        }
      >
        <div ref={bodyRef} onScroll={onBodyScroll} className={styles.body} tabIndex={0} role="group" aria-label="Details">
          {/* A cut text can say something else than the whole one, so none of it shows. */}
          {item.truncated ? <p className={styles.muted}>The whole text isn't loaded yet.</p> : (body ?? <WebLinkedText text={item.body} />)}
          {note !== undefined && <p className={styles.muted}>{note}</p>}
        </div>
        {children}
      </Card>
    </div>
  );
};

const tags: Readonly<Partial<Record<FeedItemType, string>>> = {
  message: "Message",
  loop_blocked: "Loop blocked",
  approval: "Approval request",
  blocked_action: "Blocked action",
  untrusted: "Folder not trusted",
};

const readable: ReadonlySet<FeedItemType> = new Set(["message", "loop_blocked"]);

export interface MessageCardProps {
  readonly item: FeedItem;
  /** Whether the card is on screen: on a phone the pane stays mounted behind the list. */
  readonly shown: boolean;
  readonly onRead: (id: string) => void;
}

/** An item with nothing to answer. A message or a blocked loop run is read once it has been shown for a second. */
export const MessageCard = ({ item, shown, onRead }: MessageCardProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const agentKey = useAgentKey(item.workspace);
  // A child's question is not addressed to the person: `ws message read` refuses it, and marks nothing.
  const unread = shown && item.open && !item.truncated && item.via !== "child" && readable.has(item.type);
  const id = item.id;
  useEffect(() => {
    if (!unread) {
      return undefined;
    }
    let timer: number | undefined;
    const arm = (): void => {
      window.clearTimeout(timer);
      if (document.visibilityState !== "hidden") {
        timer = window.setTimeout(() => onRead(id), readAfter);
      }
    };
    arm();
    document.addEventListener("visibilitychange", arm);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", arm);
    };
  }, [unread, id, onRead]);
  return (
    <ItemCard item={item} tag={tags[item.type]}>
      {!readable.has(item.type) && agentKey !== null && (
        <div className={styles.reply}>
          <Button variant="contained" className={styles.start} onClick={() => dispatch(agentFocused(agentKey))}>
            Open agent
          </Button>
        </div>
      )}
    </ItemCard>
  );
};
