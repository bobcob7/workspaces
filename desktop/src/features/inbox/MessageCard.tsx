import { Fragment, useEffect, type JSX, type MouseEvent, type ReactNode } from "react";
import { Button } from "@mui/material";
import { api, type FeedItem, type FeedItemType } from "../../api";
import { age } from "../../format";
import { useAppDispatch, useAppSelector } from "../../store";
import { Card } from "../../ui/Card";
import { Tag } from "../../ui/Tag";
import { useNow } from "../../ui/useNow";
import { agentFocused, noticeShown } from "../ui/uiSlice";
import styles from "./Inbox.module.css";

/** How long a message is on screen before it counts as read. */
export const readAfter = 1000;

/** Controls and the characters that reorder or hide text, which would show something other than what is there. */
const hidden = /[\u0000-\u0008\u000B-\u001F\u007F-\u009F\u061C\u200B\u200E\u200F\u202A-\u202E\u2060-\u2064\u2066-\u2069\uFEFF]/g;

/** Text from an agent, with each hidden character named, as in U+202E. */
export const plainText = (text: string): string =>
  text
    .replace(/\r\n/g, "\n")
    .replace(hidden, (c) => `U+${c.charCodeAt(0).toString(16).toUpperCase().padStart(4, "0")}`);

/** An http or https address, without the punctuation that ends the sentence around it. */
const address = /(https?:\/\/[^\s<>"'`]*[^\s<>"'`.,;:!?)\]}])/g;

const openLink = (event: MouseEvent<HTMLAnchorElement>, href: string, failed: () => void): void => {
  event.preventDefault();
  api.openExternal(href).catch(failed);
};

/** An agent's text as text: only http and https addresses are links. */
export const LinkedText = ({ text }: { readonly text: string }): JSX.Element => {
  const dispatch = useAppDispatch();
  const failed = (): void => void dispatch(noticeShown({ severity: "error", message: "Couldn't open the link" }));
  // split keeps the captured addresses, at the odd positions. An address with hidden characters stays text.
  return (
    <p className={styles.text}>
      {text.split(address).map((part, index) =>
        index % 2 === 1 && plainText(part) === part ? (
          <a key={index} href={part} rel="noreferrer" target="_blank" onClick={(event) => openLink(event, part, failed)}>
            {part}
          </a>
        ) : (
          <Fragment key={index}>{plainText(part)}</Fragment>
        ),
      )}
    </p>
  );
};

/** The key of the listed agent of a workspace, if there is one. */
export const useAgentKey = (workspaceId: string): string | null =>
  useAppSelector((s) => s.agents.entries.find((entry) => entry.workspaceId === workspaceId)?.key ?? null);

/** Who an item is from: a loop by its own name, and a child by its parent's. */
export const askerName = (item: FeedItem): string => {
  if (item.type === "loop_blocked" && item.loop !== "") {
    return plainText(item.loop);
  }
  return plainText(item.via === "child" && item.parentName !== "" ? `${item.parentName}'s child` : item.workspaceName);
};

export interface ItemCardProps {
  readonly item: FeedItem;
  readonly tag?: ReactNode;
  /** "asked", for a question. */
  readonly verb?: string;
  /** Under the body, which scrolls: stays in sight. */
  readonly children?: ReactNode;
  readonly note?: string;
}

/** The frame of every item: who, when and the whole body. */
export const ItemCard = ({ item, tag, verb, note, children }: ItemCardProps): JSX.Element => {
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
        <div className={styles.body} tabIndex={0} role="group" aria-label="Details">
          {/* A cut text can say something else than the whole one, so none of it shows. */}
          {item.truncated ? <p className={styles.muted}>The whole text isn't loaded yet.</p> : <LinkedText text={item.body} />}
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
