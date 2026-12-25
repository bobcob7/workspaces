import { Alert, Button, TextField, useMediaQuery } from "@mui/material";
import { useId, useLayoutEffect, useRef, useState, type FormEvent, type JSX } from "react";
import { AttachButton, AttachmentTray } from "../artifacts/AttachButton";
import { appendHint, citationsIn } from "../artifacts/references";
import { citeArtifacts } from "../conversation/conversationSlice";
import { insertAtSelection, useAttachments } from "../artifacts/useAttachments";
import { citeWikiPages } from "../wiki/wikiSlice";
import { refsIn as wikiRefsIn } from "../wiki/wikiLinks";
import { useAppDispatch } from "../../store";
import { DisabledReason } from "../../ui/DisabledReason";
import { PHONE_QUERY } from "../../styles/breakpoints";
import { agentViewChosen } from "../ui/uiSlice";
import { messageKeys, sendMessage } from "./terminalsSlice";
import styles from "./ReplyBox.module.css";

/** The most refs one `ws wiki cite` call takes (constraints.md C11). */
const maxWikiCiteRefs = 100;

/** The composer's height, which toasts sit above on phone (feedback.md › Placement). */
const composerHeightProperty = "--composer-height";

export interface ReplyBoxProps {
  readonly terminalKey: string;
  readonly disabled: boolean;
  /** Why the box can't take a message now, e.g. Claude shows a dialog. Set, the box is disabled and offers Open terminal. */
  readonly blockedReason?: string;
  /** The local workspace a sent message's artifact references are recorded for; null records nothing (ADR 0084). */
  readonly citeWorkspaceId?: string | null;
}

export const ReplyBox = ({ terminalKey, disabled, blockedReason, citeWorkspaceId = null }: ReplyBoxProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const phone = useMediaQuery(PHONE_QUERY);
  const hintId = useId();
  const blockedId = useId();
  const blocked = blockedReason !== undefined && blockedReason !== "";
  // Disabled rather than replaced while unavailable, so it stays mounted and keeps the draft.
  const unavailable = disabled || blocked;
  const [message, setMessage] = useState("");
  const inputRef = useRef<HTMLTextAreaElement | null>(null);
  const composerRef = useRef<HTMLDivElement | null>(null);
  const attachments = useAttachments(
    (reference, selection) => setMessage((current) => insertAtSelection(current, selection, reference)),
    () => inputRef.current,
  );
  const [sending, setSending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const cannotSend = unavailable || sending || attachments.busy || message.trim() === "";
  const openTerminal = (): void => {
    dispatch(agentViewChosen("terminal"));
  };
  useLayoutEffect(() => {
    const root = document.documentElement;
    const composer = composerRef.current;
    const measure = (): void => {
      root.style.setProperty(composerHeightProperty, `${composer?.offsetHeight ?? 0}px`);
    };
    measure();
    if (composer === null || typeof ResizeObserver === "undefined") {
      return () => root.style.removeProperty(composerHeightProperty);
    }
    const observer = new ResizeObserver(measure);
    observer.observe(composer);
    return () => {
      observer.disconnect();
      root.style.removeProperty(composerHeightProperty);
    };
  }, []);
  const submit = (event: FormEvent): void => {
    event.preventDefault();
    if (cannotSend) {
      return;
    }
    const sentMessage = message;
    const refs = citationsIn(sentMessage);
    const wikiRefs = [...new Set(wikiRefsIn(sentMessage).filter((ref) => ref.kind === "reference").map((ref) => ref.text))].slice(0, maxWikiCiteRefs);
    setSending(true);
    setError(null);
    void dispatch(sendMessage({ key: terminalKey, text: messageKeys(appendHint(sentMessage)) }))
      .then((result) => {
        if (sendMessage.rejected.match(result)) {
          setError(result.payload?.message ?? result.error.message ?? "The terminal isn't open");
          return;
        }
        const sent = sendMessage.fulfilled.match(result) && result.payload;
        if (!sent) {
          return;
        }
        // Keep anything typed while the send was running.
        setMessage((current) => (current === sentMessage ? "" : current));
        if (citeWorkspaceId === null) {
          return;
        }
        if (refs.length > 0) {
          void dispatch(citeArtifacts({ workspaceId: citeWorkspaceId, refs }));
        }
        if (wikiRefs.length > 0) {
          void dispatch(citeWikiPages({ workspaceId: citeWorkspaceId, refs: wikiRefs }));
        }
      })
      .finally(() => setSending(false));
  };
  return (
    <div ref={composerRef}>
      <form className={styles.root} onSubmit={submit}>
        {!unavailable && <AttachButton onFiles={(files) => void attachments.attach(files)} />}
        <TextField
          size="small"
          fullWidth
          multiline
          maxRows={6}
          placeholder={phone ? "Message" : "Message the agent (Enter to send, Shift+Enter for a new line)"}
          value={message}
          disabled={unavailable}
          inputRef={inputRef}
          onChange={(e) => setMessage(e.target.value)}
          onPaste={attachments.onPaste}
          onDrop={attachments.onDrop}
          onDragOver={attachments.onDragOver}
          onKeyDown={(e) => {
            if (phone) {
              return;
            }
            if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
              submit(e);
            }
          }}
          slotProps={{ htmlInput: { "aria-label": "Message", "aria-describedby": blocked ? blockedId : hintId } }}
        />
        <Button
          type="submit"
          size={phone ? "small" : "medium"}
          className={styles.send}
          variant="contained"
          loading={sending}
          loadingPosition="end"
          disabled={cannotSend}
        >
          Send
        </Button>
      </form>
      {blocked ? (
        <DisabledReason id={blockedId}>
          <span>{blockedReason}</span> <Button size="small" variant="text" onClick={openTerminal}>Open terminal</Button>
        </DisabledReason>
      ) : (
        <p id={hintId} className={styles.hint}>
          {phone ? "Enter adds a line" : "Enter to send · Shift+Enter for a new line"}
        </p>
      )}
      {error !== null && (
        <Alert severity="error" className={styles.error}>
          Couldn't send the message: {error}
        </Alert>
      )}
      {!unavailable && <AttachmentTray text={message} onTextChange={setMessage} attachments={attachments} />}
    </div>
  );
};
