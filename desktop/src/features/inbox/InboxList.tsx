import type { JSX } from "react";
import type { FeedItem } from "../../api";
import { age } from "../../format";
import { useAppDispatch, useAppSelector } from "../../store";
import { Banner } from "../../ui/Banner";
import { EmptyState } from "../../ui/EmptyState";
import { InboxIcon } from "../../ui/icons";
import { List, ListRow } from "../../ui/List";
import { ListSkeleton } from "../../ui/ListSkeleton";
import { StatusDot, type DotStatus } from "../../ui/StatusDot";
import { useNow } from "../../ui/useNow";
import { itemOpened } from "./inboxSlice";
import { askerName, plainText } from "./MessageCard";
import styles from "./Inbox.module.css";

const closedWords: Readonly<Record<string, string>> = {
  answered: "Answered",
  withdrawn: "Withdrawn by the agent",
  expired: "Expired",
  read: "Read",
  allowed: "Allowed",
};

/** The row's second line: who, and what kind of thing or how it ended. */
const meta = (item: FeedItem): string => {
  const name = plainText(item.workspaceName);
  if (item.open) {
    switch (item.type) {
      case "question":
        return item.via === "child" ? `${askerName(item)} asks · over 10 minutes` : `${name} asks`;
      case "message":
        return `${name} · Message`;
      case "approval":
        return `${name} · Approval request`;
      case "blocked_action":
        return `${name} · Blocked action`;
      case "untrusted":
        return `${name} · Folder not trusted`;
      case "loop_blocked":
        return name;
    }
  }
  const delivery = item.answer?.delivery;
  const pending = delivery === "held" ? "Not delivered yet" : delivery === "waiting" || delivery === "notified" ? "Not picked up yet" : null;
  return [name, closedWords[item.closed ?? ""], pending].filter(Boolean).join(" · ");
};

const dot = (item: FeedItem): { readonly status: DotStatus; readonly label: string } => {
  if (item.open) {
    return { status: "needs-input", label: "Waiting for you" };
  }
  if (item.closed === "answered") {
    return { status: "idle", label: "Answered" };
  }
  return item.closed === "withdrawn" || item.closed === "expired"
    ? { status: "stopped", label: closedWords[item.closed] ?? "Closed" }
    : { status: "done", label: "Read" };
};

const newestFirst = (a: FeedItem, b: FeedItem): number => Date.parse(b.createdAt) - Date.parse(a.createdAt);

/** The Inbox's list: what waits for the person, then what has closed. */
export const InboxList = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const items = useAppSelector((s) => s.inbox.items);
  const status = useAppSelector((s) => s.inbox.status);
  const selected = useAppSelector((s) => s.inbox.selected);
  const now = useNow();
  const open = items.filter((item) => item.open).sort(newestFirst);
  const earlier = items.filter((item) => !item.open).sort(newestFirst);
  return (
    <div className={styles.list}>
      {status === "offline" && (
        <Banner severity="warning">The inbox is offline. These items may be out of date. Retrying.</Banner>
      )}
      {status === "loading" && items.length === 0 ? (
        <ListSkeleton rows={6} label="Loading inbox" />
      ) : (
        <List
          label="Inbox items"
          items={[...open, ...earlier]}
          getKey={(item) => item.id}
          selectedKey={selected}
          onSelect={(id) => dispatch(itemOpened(id))}
          groups={[
            { id: "waiting", label: "Waiting for you", keys: open.map((item) => item.id) },
            { id: "earlier", label: "Earlier", keys: earlier.map((item) => item.id) },
          ]}
          empty={
            status === "ready" ? (
              <div className={styles.blank}>
                <EmptyState title="Nothing in the inbox" icon={<InboxIcon size={20} />}>
                  When an agent asks or tells you something, it shows here.
                </EmptyState>
              </div>
            ) : null
          }
          renderItem={(item) => (
            <ListRow
              leading={<StatusDot {...dot(item)} />}
              primary={plainText(item.title)}
              secondary={meta(item)}
              meta={age(item.createdAt, now)}
              muted={!item.open}
            />
          )}
        />
      )}
    </div>
  );
};
