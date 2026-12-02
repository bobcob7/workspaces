import { Button, TextField, useMediaQuery } from "@mui/material";
import { useRef, useState, type FormEvent, type JSX } from "react";
import { AttachmentBar } from "../artifacts/AttachButton";
import { appendHint, citationsIn } from "../artifacts/references";
import { citeArtifacts } from "../conversation/conversationSlice";
import { insertAtSelection, useAttachments } from "../artifacts/useAttachments";
import { citeWikiPages } from "../wiki/wikiSlice";
import { refsIn as wikiRefsIn } from "../wiki/wikiLinks";
import { useAppDispatch } from "../../store";
import { messageKeys, sendMessage } from "./terminalsSlice";
import styles from "./ReplyBox.module.css";

/** The most refs one `ws wiki cite` call takes (constraints.md C11). */
const maxWikiCiteRefs = 100;

export interface ReplyBoxProps {
  readonly terminalKey: string;
  readonly disabled: boolean;
  /** The local workspace a sent message's artifact references are recorded for; null records nothing (ADR 0084). */
  readonly citeWorkspaceId?: string | null;
}

export const ReplyBox = ({ terminalKey, disabled, citeWorkspaceId = null }: ReplyBoxProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const phone = useMediaQuery("(max-width:720px)");
  const [message, setMessage] = useState("");
  const inputRef = useRef<HTMLTextAreaElement | null>(null);
  const attachments = useAttachments(
    (reference, selection) => setMessage((current) => insertAtSelection(current, selection, reference)),
    () => inputRef.current,
  );
  const [sending, setSending] = useState(false);
  const cannotSend = disabled || sending || attachments.busy || message.trim() === "";
  const submit = (event: FormEvent): void => {
    event.preventDefault();
    if (cannotSend) {
      return;
    }
    const sentMessage = message;
    const refs = citationsIn(sentMessage);
    const wikiRefs = [...new Set(wikiRefsIn(sentMessage).filter((ref) => ref.kind === "reference").map((ref) => ref.text))].slice(0, maxWikiCiteRefs);
    setSending(true);
    void dispatch(sendMessage({ key: terminalKey, text: messageKeys(appendHint(sentMessage)) }))
      .then((result) => {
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
    <>
      <form className={styles.root} onSubmit={submit}>
        <TextField
          size="small"
          fullWidth
          multiline
          maxRows={6}
          placeholder={phone ? "Message" : "Message the agent (Enter to send, Shift+Enter for a new line)"}
          value={message}
          disabled={disabled}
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
          slotProps={{ htmlInput: { "aria-label": "Message" } }}
        />
        <Button
          type="submit"
          size={phone ? "small" : "medium"}
          className={styles.send}
          variant="contained"
          disabled={cannotSend}
        >
          Send
        </Button>
      </form>
      {!disabled && <AttachmentBar text={message} onTextChange={setMessage} attachments={attachments} />}
    </>
  );
};
