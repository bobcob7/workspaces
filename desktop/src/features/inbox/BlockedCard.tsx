import { useCallback, useEffect, useRef, useState, type JSX } from "react";
import { Alert, Button } from "@mui/material";
import type { AppError, FeedBlocked, FeedItem } from "../../api";
import { toAppError } from "../../api";
import { useAppDispatch, useAppSelector, useAppStore } from "../../store";
import { Tag } from "../../ui/Tag";
import { plainText, WebLinkedText } from "./agentText";
import { allowItem, blockedSince, dismissItem, fetchFeed, maybeSent } from "./inboxSlice";
import { ItemCard } from "./MessageCard";
import { useOpenSession } from "./openSession";
import styles from "./Inbox.module.css";

/** Why an action can't be allowed from the app, by the feed's `allow_refused`. */
const refusedText: Readonly<Record<string, string>> = {
  not_bash: "Only a shell command can be allowed from here.",
  subagent: "A subagent ran this, so it can't be allowed from here.",
  too_long: "The command is too long to show whole, so it can't be allowed from here.",
  hidden_characters: "The command has hidden characters, so it can't be allowed from here.",
  no_reviewer: "Claude Code couldn't check this action, so it can't be allowed from here.",
  blocked_again: "It was blocked again after you allowed it.",
  unreadable_record: "ws couldn't read this agent's session record, so it can't be allowed from here.",
};

const noTerminalText =
  "This agent has no terminal, so the action can't be allowed from here. Send the agent a message to tell it what to do.";

const refusal = (reason: string): string =>
  reason === "no_terminal"
    ? noTerminalText
    : `${refusedText[reason] ?? "It can't be allowed from here."} Open the session to decide there.`;

const maybeSentText =
  "Your approval may already have reached Claude, so the command may have run. " +
  "Check the session before doing anything. ws won't type the approval again.";

/**
 * Whether the end of `end` has been on the screen inside the scrolling `box`. It latches: the command
 * of an item never changes, and the card is keyed by the item.
 */
const useSeenToEnd = () => {
  const box = useRef<HTMLDivElement | null>(null);
  const end = useRef<HTMLPreElement | null>(null);
  const [seen, setSeen] = useState(false);
  const check = useCallback((): void => {
    const view = box.current?.getBoundingClientRect();
    const command = end.current?.getBoundingClientRect();
    // A pane that isn't shown has no height, and shows nothing. A pixel covers rounding.
    if (view !== undefined && command !== undefined && view.height > 0 && command.bottom > view.top && command.bottom <= view.bottom + 1) {
      setSeen(true);
    }
  }, []);
  // After every render, and when the box or the window changes size.
  useEffect(check);
  useEffect(() => {
    window.addEventListener("resize", check);
    const observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(check);
    if (box.current !== null) {
      observer?.observe(box.current);
    }
    return () => {
      window.removeEventListener("resize", check);
      observer?.disconnect();
    };
  }, [check]);
  return { box, end, seen, check };
};

/** Where an approval that waits to be typed has got to. */
const Waiting = ({ blocked }: { readonly blocked: FeedBlocked }): JSX.Element => (
  <>
    <div className={styles.row}>
      <span className={styles.muted}>You allowed this action.</span>
      {blocked.delivery === "held" ? <Tag tone="warning">Not delivered yet</Tag> : <Tag>Not typed yet</Tag>}
    </div>
    {blocked.held_reason !== "" && <p className={styles.muted}>{plainText(blocked.held_reason)}</p>}
  </>
);

/** An action Claude Code blocked: the whole command, why, and Allow. Give it the item's id as its key. */
export const BlockedCard = ({ item }: { readonly item: FeedItem }): JSX.Element => {
  const dispatch = useAppDispatch();
  const store = useAppStore();
  const openSession = useOpenSession(item.workspace, item.runner);
  const newer = useAppSelector((s) => blockedSince(s.inbox.items, item));
  const { box, end, seen, check } = useSeenToEnd();
  const [sending, setSending] = useState(false);
  // The snapshot that was current when ws took the approval.
  const [sentAt, setSentAt] = useState<readonly FeedItem[] | null>(null);
  const [dismissing, setDismissing] = useState(false);
  const [failure, setFailure] = useState<AppError | null>(null);
  const [dismissFailure, setDismissFailure] = useState<AppError | null>(null);
  const inFlight = useRef(false);
  const { blocked } = item;
  const delivery = blocked?.delivery ?? "";
  const unsure = maybeSent(item);

  // Only until the next read of the feed, which then decides: ws can drop an approval it took
  // without typing it, and before any read showed it waiting.
  const sent = useAppSelector((s) => s.inbox.items === sentAt);

  const allow = async (sha256: string): Promise<void> => {
    if (inFlight.current) {
      return;
    }
    inFlight.current = true;
    setSending(true);
    setFailure(null);
    const result = await dispatch(allowItem({ id: item.id, sha256 }));
    if (allowItem.rejected.match(result)) {
      setFailure(toAppError(result.payload ?? result.error));
    } else {
      setSentAt(store.getState().inbox.items);
    }
    void dispatch(fetchFeed());
    inFlight.current = false;
    setSending(false);
  };

  const dismiss = async (): Promise<void> => {
    setDismissing(true);
    setDismissFailure(null);
    const result = await dispatch(dismissItem(item.id));
    if (dismissItem.rejected.match(result)) {
      setDismissFailure(toAppError(result.payload ?? result.error));
    }
    void dispatch(fetchFeed());
    setDismissing(false);
  };

  const sha256 = blocked?.command_sha256 ?? "";
  const allowable = item.open && blocked !== null && blocked.allow && !newer && delivery === "" && !sent;
  const ready = allowable && !item.truncated && sha256 !== "" && seen;

  return (
    <ItemCard
      item={item}
      tag="Blocked action"
      bodyRef={box}
      onBodyScroll={check}
      body={
        blocked === null ? (
          <p className={styles.muted}>The command isn't loaded.</p>
        ) : (
          <>
            <p className={styles.muted}>{blocked.tool === "Bash" ? "Command" : `Input of ${plainText(blocked.tool)}`}</p>
            <pre ref={end} className={styles.command} aria-label="Blocked command">
              {plainText(blocked.command)}
            </pre>
            <p className={styles.muted}>Why it was blocked</p>
            <WebLinkedText text={blocked.reason} />
            {blocked.question !== "" && (
              <>
                <p className={styles.muted}>The agent's last question</p>
                <WebLinkedText text={blocked.question} />
                <p className={styles.muted}>{blocked.answer === "" ? "Not answered" : "Your answer"}</p>
                {blocked.answer !== "" && <WebLinkedText text={blocked.answer} />}
              </>
            )}
          </>
        )
      }
    >
      <div className={styles.reply}>
        <div role="status" className={styles.status}>
          {blocked !== null && item.open && delivery !== "" && !unsure && <Waiting blocked={blocked} />}
          {item.open && delivery === "" && sent && <span className={styles.muted}>You allowed this action.</span>}
          {!item.open && (
            <span className={styles.muted}>
              {item.closed === "allowed" ? "You allowed this action." : "This action is no longer waiting."}
            </span>
          )}
          {item.open && unsure && (
            <>
              <Alert severity="warning" role="presentation">
                {maybeSentText}
              </Alert>
              {blocked !== null && blocked.held_reason !== "" && <p className={styles.muted}>{plainText(blocked.held_reason)}</p>}
            </>
          )}
          {item.open && blocked !== null && !blocked.allow && delivery === "" && !unsure && !item.agentEnded && (
            <Alert severity="warning" role="presentation">
              {refusal(blocked.allow_refused)}
            </Alert>
          )}
          {/* Nothing can act on it any more, so there is no advice to give. */}
          {item.open && item.agentEnded && (
            <Alert severity="info" role="presentation">
              This agent has ended.
            </Alert>
          )}
          {item.open && blocked !== null && blocked.allow && newer && delivery === "" && (
            <Alert severity="warning" role="presentation">
              A newer action was blocked since, so this one can't be allowed from here.
            </Alert>
          )}
          {dismissFailure !== null && item.open && (
            <Alert severity="error" role="presentation">
              Couldn't dismiss the action: {plainText(dismissFailure.message)}
            </Alert>
          )}
          {failure !== null && item.open && (
            <Alert severity="error" role="presentation">
              Couldn't allow the action: {plainText(failure.message)}
            </Alert>
          )}
        </div>
        {allowable && !seen && !item.truncated && <p className={styles.muted}>Scroll to the end of the command to allow it.</p>}
        <div className={styles.row}>
          {allowable && (
            <Button variant="contained" loading={sending} disabled={!ready} onClick={() => void allow(sha256)}>
              Allow this action
            </Button>
          )}
          {openSession !== null && !(item.open && item.agentEnded) && (
            <Button variant="outlined" onClick={openSession.open}>
              {openSession.label}
            </Button>
          )}
          {/* Not while an approval is on its way: closing the item would drop it. */}
          {item.open && (unsure || (delivery === "" && !sent)) && (
            <Button loading={dismissing} onClick={() => void dismiss()}>
              Dismiss
            </Button>
          )}
        </div>
      </div>
    </ItemCard>
  );
};
