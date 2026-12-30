import { Button } from "@mui/material";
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
import { fetchFeed, itemOpened, maybeSent, neverSeen } from "./inboxSlice";
import { plainText } from "./agentText";
import { askerName } from "./asker";
import styles from "./Inbox.module.css";

const closedWords: Readonly<Record<string, string>> = {
  answered: "Answered",
  withdrawn: "Withdrawn by the agent",
  expired: "Expired",
  read: "Read",
  allowed: "Allowed",
};

/** Who, and what kind of thing or how it ended. */
const summary = (item: FeedItem): string => {
  const name = askerName(item);
  if (item.open) {
    switch (item.type) {
      case "question":
        return item.via === "child" ? `${name} asks · over 10 minutes` : `${name} asks`;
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
  return [name, closedWords[item.closed ?? ""]].filter(Boolean).join(" · ");
};

/** How far the answer of a closed item hasn't got. */
const pending = (item: FeedItem): string | null => {
  const { open, answer, blocked } = item;
  if (open) {
    if (maybeSent(item)) {
      return "May have run, check the session";
    }
    // An approval waits on an item that is still open.
    if (blocked?.delivery === "held") {
      return "Not delivered yet";
    }
    return blocked?.delivery === "waiting" ? "Not typed yet" : null;
  }
  if (neverSeen(item.agentEnded, answer?.delivery)) {
    return "Agent ended";
  }
  if (answer?.delivery === "held") {
    return "Not delivered yet";
  }
  return answer?.delivery === "waiting" || answer?.delivery === "notified" ? "Not picked up yet" : null;
};

/** The row's second line. A narrow list cuts the summary, never the pending delivery. */
const meta = (item: FeedItem): JSX.Element => {
  const state = pending(item);
  return (
    <span className={styles.meta}>
      <span className={styles.summary}>{summary(item)}</span>
      {state !== null && <span className={styles.pending}> · {state}</span>}
    </span>
  );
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
  const error = useAppSelector((s) => s.inbox.error);
  const now = useNow();
  const open = items.filter((item) => item.open).sort(newestFirst);
  const earlier = items.filter((item) => !item.open).sort(newestFirst);
  return (
    <div className={styles.list}>
      {status === "offline" && (
        <Banner severity="warning">The inbox is offline. These items may be out of date. Retrying.</Banner>
      )}
      {error !== null && (
        <Banner
          severity={items.length === 0 ? "error" : "warning"}
          action={<Button onClick={() => void dispatch(fetchFeed())}>Retry</Button>}
        >
          Couldn't load the inbox: {plainText(error)}
        </Banner>
      )}
      {status === "unsupported" ? (
        <div className={styles.blank}>
          <EmptyState title="ws needs upgrading" icon={<InboxIcon size={20} />}>
            This version of ws has no inbox. Update ws, then restart the app.
          </EmptyState>
        </div>
      ) : status === "loading" && items.length === 0 ? (
        error === null && <ListSkeleton rows={6} label="Loading inbox" />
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
            status === "ready" && error === null ? (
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
