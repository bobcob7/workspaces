import { Button } from "@mui/material";
import { useEffect, useId, useState, type JSX } from "react";
import type { PullRequest, ReviewRun } from "../../api";
import { age } from "../../format";
import { useAppDispatch, useAppSelector } from "../../store";
import { ConfirmDialog } from "../../ui/ConfirmDialog";
import { Disclosure } from "../../ui/Disclosure";
import { DisabledReason } from "../../ui/DisabledReason";
import { removeEntry } from "../agents/agentsSlice";
import { EnvBadge } from "../agents/EnvBadge";
import { dotStatusOf, statusLabels } from "../agents/status";
import { StatusDot } from "../../ui/StatusDot";
import { conversationClosed, fetchConversation } from "../conversation/conversationSlice";
import { MarkdownText } from "../conversation/ConversationView";
import { sectionChosen, selected } from "../ui/uiSlice";
import { isReviewing, shortSha } from "./groups";
import { useEnvironmentBlock } from "./remote";
import styles from "./ReviewCard.module.css";

/** How often a running review's reply is re-read. */
const replyInterval = 4000;

/** The agent's latest reply, read from its transcript. */
const Reply = ({ sessionId, live }: { readonly sessionId: string; readonly live: boolean }): JSX.Element | null => {
  const dispatch = useAppDispatch();
  const conversation = useAppSelector((s) => s.conversations.bySession[sessionId]);
  useEffect(() => {
    void dispatch(fetchConversation({ sessionId, workspaceId: null }));
    const timer = live ? window.setInterval(() => void dispatch(fetchConversation({ sessionId, workspaceId: null })), replyInterval) : null;
    return () => {
      if (timer !== null) {
        window.clearInterval(timer);
      }
      dispatch(conversationClosed(sessionId));
    };
  }, [dispatch, sessionId, live]);
  const reply = conversation?.items.findLast((item) => item.kind === "assistant");
  if (reply === undefined || !("text" in reply)) {
    return null;
  }
  return (
    <div className={styles.reply}>
      <MarkdownText text={reply.text} />
    </div>
  );
};

export interface ReviewCardProps {
  readonly review: ReviewRun;
  readonly pr: PullRequest;
  /** Older reviews start collapsed. */
  readonly collapsed?: boolean;
}

/** One review agent of a pull request: its status, result, and reply. */
export const ReviewCard = ({ review, pr, collapsed = false }: ReviewCardProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const reasonId = useId();
  const entry = useAppSelector((s) => s.agents.entries.find((e) => e.workspaceId === review.workspaceId));
  const busy = useAppSelector((s) => entry !== undefined && s.agents.busy.includes(entry.key));
  const [open, setOpen] = useState(!collapsed);
  const [confirming, setConfirming] = useState(false);
  const atHead = review.sha !== "" && pr.headRefOid.startsWith(review.sha.slice(0, 7));
  const remote = review.environment !== "local";
  const block = useEnvironmentBlock(review.environment);
  const note = block !== "" ? block : remote && review.stale ? `${review.environment}'s data may be out of date` : "";
  const removeReason =
    entry === undefined
      ? "Its workspace isn't in Agents, so it can't be removed here."
      : busy
        ? "Remove is off while this agent is busy. Wait for it to finish, then remove it."
        : "";
  const summary = `${isReviewing(review.status) ? "reviewing" : "reviewed"} ${shortSha(review.sha)}${
    review.createdAt !== null ? ` · ${age(review.createdAt)}` : ""
  }${atHead ? "" : " · older commit"}`;
  const openAgent = (): void => {
    dispatch(sectionChosen("agents"));
    dispatch(selected(review.workspaceId));
  };
  const confirmRemove = async (): Promise<void> => {
    if (entry === undefined) {
      return;
    }
    const result = await dispatch(removeEntry(entry));
    if (removeEntry.rejected.match(result)) {
      throw new Error(result.error.message ?? "Couldn't remove the review agent.");
    }
  };
  return (
    <section className={styles.root} aria-label={review.workspaceId} data-dimmed={note !== "" || undefined}>
      <header className={styles.header}>
        <span className={styles.title}>
          <StatusDot status={dotStatusOf(review.status)} label={statusLabels[review.status]} />
          <span className={styles.name}>{review.workspaceId}</span>
        </span>
        {remote && <EnvBadge label={review.environment} warn={note !== ""} />}
        {review.auto && <span className={styles.auto}>auto</span>}
        <span className={styles.spacer} />
        {review.removed ? (
          <span className={styles.muted}>agent removed after finishing</span>
        ) : (
          <>
            <Button size="small" onClick={openAgent}>
              Open agent
            </Button>
            <Button
              size="small"
              color="error"
              disabled={removeReason !== ""}
              aria-describedby={removeReason !== "" ? reasonId : undefined}
              onClick={() => setConfirming(true)}
            >
              Remove
            </Button>
          </>
        )}
      </header>
      {removeReason !== "" && !review.removed && <DisabledReason id={reasonId}>{removeReason}</DisabledReason>}
      {review.removed && (
        <p className={styles.note}>Removed once every reviewer had reported. The findings are kept.</p>
      )}
      {note !== "" && <p className={styles.note}>{note}</p>}
      <div className={styles.body}>
        <Disclosure id={`review-${review.workspaceId}`} level="card" open={open} onOpenChange={setOpen} title={summary}>
          {open && (
            <div className={styles.content}>
              {review.detail !== null && review.status === "working" && <p className={styles.detail}>{review.detail}</p>}
              {review.result !== null && <p className={styles.result}>{review.result}</p>}
              {review.sessionId !== null && (
                <Reply sessionId={review.sessionId} live={review.status === "working" || review.status === "starting"} />
              )}
              {review.result === null && review.sessionId === null && <p className={styles.muted}>No reply yet.</p>}
            </div>
          )}
        </Disclosure>
      </div>
      <ConfirmDialog
        open={confirming}
        title={`Remove review agent ${review.workspaceId}?`}
        confirmLabel="Remove"
        tone="danger"
        onConfirm={confirmRemove}
        onClose={() => setConfirming(false)}
      >
        This stops the review agent and deletes its workspace, including anything it changed there. The pull request
        itself isn't touched; it goes back to To review unless another review is at its head.
      </ConfirmDialog>
    </section>
  );
};
