import { useEffect, useRef, useState, type FormEvent, type JSX } from "react";
import { Alert, Button, TextField, useMediaQuery } from "@mui/material";
import { toAppError, type AppError, type FeedAnswer, type FeedItem } from "../../api";
import { useAppDispatch, useAppSelector } from "../../store";
import { PHONE_QUERY } from "../../styles/breakpoints";
import { Tag } from "../../ui/Tag";
import { agentFocused, agentViewChosen } from "../ui/uiSlice";
import { draftChanged } from "./inboxSlice";
import { plainText } from "./agentText";
import { useAgentKey } from "./asker";
import { ItemCard } from "./MessageCard";
import styles from "./Inbox.module.css";

export interface QuestionCardProps {
  readonly item: FeedItem;
  readonly onAnswer: (text: string) => Promise<void>;
}

/** Why a question takes no answer, by the feed's `closed`. */
const closedText: Readonly<Record<string, string>> = {
  withdrawn: "Withdrawn by the agent.",
  expired: "This question expired.",
};

/** The person's answer and how far it got. */
const Answered = ({
  workspace,
  answer,
  cut,
}: {
  readonly workspace: string;
  readonly answer: FeedAnswer;
  /** The answer's text may be cut, so it doesn't show. */
  readonly cut: boolean;
}): JSX.Element => {
  const dispatch = useAppDispatch();
  const agentKey = useAgentKey(workspace);
  const held = answer.delivery === "held";
  return (
    <>
      <div className={styles.row}>
        <span className={styles.muted}>{answer.by === "person" ? "You answered" : `${plainText(answer.by)} answered`}</span>{" "}
        {!cut && <strong className={styles.text}>{plainText(answer.text)}</strong>}{" "}
        {held && <Tag tone="warning">Not delivered yet</Tag>}
        {(answer.delivery === "waiting" || answer.delivery === "notified") && <Tag>Not picked up yet</Tag>}
      </div>
      {held && (
        <>
          {answer.held_reason !== "" && <p className={styles.muted}>{plainText(answer.held_reason)}</p>}
          {agentKey !== null && (
            <Button
              variant="outlined"
              className={styles.start}
              onClick={() => {
                dispatch(agentFocused(agentKey));
                dispatch(agentViewChosen("terminal"));
              }}
            >
              Open session
            </Button>
          )}
        </>
      )}
    </>
  );
};

/** A question, its options and a field for any other answer. Give it the item's id as its key. */
export const QuestionCard = ({ item, onAnswer }: QuestionCardProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const phone = useMediaQuery(PHONE_QUERY);
  const draft = useAppSelector((s) => s.inbox.drafts[item.id] ?? "");
  const [sending, setSending] = useState(false);
  const [sent, setSent] = useState<string | null>(null);
  const [failure, setFailure] = useState<AppError | null>(null);
  // Set before the first render that disables the buttons, so a double tap sends one.
  const inFlight = useRef(false);
  const statusRef = useRef<HTMLDivElement | null>(null);
  const inputRef = useRef<HTMLTextAreaElement | null>(null);
  const focusAfterSend = useRef<"status" | "input" | null>(null);

  const send = async (text: string): Promise<void> => {
    if (inFlight.current) {
      return;
    }
    inFlight.current = true;
    setSending(true);
    setFailure(null);
    try {
      await onAnswer(text);
      setSent(text);
      dispatch(draftChanged({ id: item.id, text: "" }));
      focusAfterSend.current = "status";
    } catch (err: unknown) {
      const error = toAppError(err);
      setFailure(error);
      focusAfterSend.current = error.code === "already_answered" ? "status" : "input";
    } finally {
      inFlight.current = false;
      setSending(false);
    }
  };

  // Disabling or removing the focused button drops the focus; put it where the outcome is.
  useEffect(() => {
    if (sending || focusAfterSend.current === null) {
      return;
    }
    (focusAfterSend.current === "status" ? statusRef : inputRef).current?.focus();
    focusAfterSend.current = null;
  }, [sending]);

  const taken = failure?.code === "already_answered";
  const answer: FeedAnswer | null =
    item.answer ?? (sent === null ? null : { text: sent, at: "", by: "person", delivery: "waiting", held_reason: "" });
  // Someone else's answer arrived while the person had text of their own.
  const beaten = taken || (!sending && answer !== null && draft !== "" && draft !== answer.text);
  const closed = !item.open && answer === null && !taken;
  const unsent = draft === "" ? "" : " Your text wasn't sent.";
  const answerable = item.open && answer === null && !taken;
  const disabled = sending || item.truncated || !answerable;
  const cannotSend = disabled || draft.trim() === "";

  const submit = (event: FormEvent): void => {
    event.preventDefault();
    if (!cannotSend) {
      void send(draft);
    }
  };

  return (
    <ItemCard
      item={item}
      verb="asked"
      note={
        item.via === "child"
          ? `${item.parentName === "" ? "Its parent" : plainText(item.parentName)} hasn't answered in 10 minutes.`
          : undefined
      }
    >
      <div className={styles.reply}>
        {/* Always mounted, so a screen reader hears what it comes to say. */}
        <div ref={statusRef} role="status" tabIndex={-1} className={styles.status}>
          {beaten && (
            <Alert severity="info" role="presentation">
              {`This question was already answered${answer === null || item.truncated ? "." : `: ${plainText(answer.text)}.`}${unsent}`}
            </Alert>
          )}
          {closed && (
            <Alert severity="warning" role="presentation">
              {`${closedText[item.closed ?? ""] ?? "This question is closed."}${unsent}`}
            </Alert>
          )}
          {failure !== null && !taken && answerable && (
            <Alert severity="error" role="presentation">
              Couldn't send the answer: {plainText(failure.message)}
            </Alert>
          )}
          {!beaten && answer !== null && <Answered workspace={item.workspace} answer={answer} cut={item.truncated && item.answer !== null} />}
        </div>
        {answerable && item.options.length > 0 && (
          <div className={styles.options} role="group" aria-label="Options">
            {item.options.map((option, index) => (
              <Button key={index} variant="outlined" className={styles.option} disabled={disabled} onClick={() => void send(option)}>
                {plainText(option)}
              </Button>
            ))}
          </div>
        )}
        {(answerable || draft !== "") && (
          <form className={styles.send} onSubmit={submit}>
            <TextField
              size="small"
              fullWidth
              multiline
              maxRows={4}
              placeholder="Type an answer"
              value={draft}
              disabled={disabled}
              inputRef={inputRef}
              onChange={(e) => dispatch(draftChanged({ id: item.id, text: e.target.value }))}
              onKeyDown={(e) => {
                if (!phone && e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
                  submit(e);
                }
              }}
              slotProps={{ htmlInput: { "aria-label": "Your answer" } }}
            />
            <Button type="submit" variant="contained" loading={sending} loadingPosition="end" disabled={cannotSend}>
              Send
            </Button>
          </form>
        )}
      </div>
    </ItemCard>
  );
};
