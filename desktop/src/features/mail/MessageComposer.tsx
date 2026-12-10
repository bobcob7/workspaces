import { Button, MenuItem, TextField, useMediaQuery } from "@mui/material";
import { useId, useRef, useState, type FormEvent, type JSX } from "react";
import { AttachButton, AttachmentTray } from "../artifacts/AttachButton";
import { appendHint, citationsIn } from "../artifacts/references";
import { insertAtSelection, useAttachments } from "../artifacts/useAttachments";
import { citeArtifacts } from "../conversation/conversationSlice";
import { refsIn as wikiRefsIn } from "../wiki/wikiLinks";
import { citeWikiPages } from "../wiki/wikiSlice";
import { useAppDispatch } from "../../store";
import { PHONE_QUERY } from "../../styles/breakpoints";
import { ConfirmDialog } from "../../ui/ConfirmDialog";
import { sendMail } from "./mailSlice";
import styles from "./MessageComposer.module.css";

/** The most refs one `ws wiki cite` call takes (constraints.md C11). */
const maxWikiCiteRefs = 100;

/** The kinds a person sends (`ws message send --kind`), in menu order. */
export const kinds = [
  { value: "instruction", label: "Instruction" },
  { value: "question", label: "Question" },
  { value: "note", label: "Note" },
  { value: "cancel", label: "Cancel" },
] as const;

type Kind = (typeof kinds)[number]["value"];

export interface MessageComposerProps {
  /** The workspace the message goes to. */
  readonly workspaceId: string;
  /** The workspace's environment; local when left out. */
  readonly environment?: string;
  readonly disabled?: boolean;
  /** Shown under the box in place of the key hint, for example why it is disabled. */
  readonly hint?: string;
  /** The local workspace a sent message's artifact references are recorded for; null records nothing (ADR 0084). */
  readonly citeWorkspaceId?: string | null;
}

/** The message box for a headless or `ws` runner agent: sends the person's message through the mailbox. */
export const MessageComposer = ({ workspaceId, environment, disabled = false, hint, citeWorkspaceId = null }: MessageComposerProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const phone = useMediaQuery(PHONE_QUERY);
  const hintId = useId();
  const [message, setMessage] = useState("");
  const [kind, setKind] = useState<Kind>("instruction");
  const [sending, setSending] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const inputRef = useRef<HTMLTextAreaElement | null>(null);
  const attachments = useAttachments(
    (reference, selection) => setMessage((current) => insertAtSelection(current, selection, reference)),
    () => inputRef.current,
  );
  const cannotSend = disabled || sending || attachments.busy || message.trim() === "";

  const deliver = async (): Promise<void> => {
    const sentMessage = message;
    const refs = citationsIn(sentMessage);
    const wikiRefs = [...new Set(wikiRefsIn(sentMessage).filter((ref) => ref.kind === "reference").map((ref) => ref.text))].slice(0, maxWikiCiteRefs);
    setSending(true);
    try {
      const result = await dispatch(sendMail({ workspaceId, environment, kind, text: appendHint(sentMessage) }));
      if (!sendMail.fulfilled.match(result)) {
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
    } finally {
      setSending(false);
    }
  };

  const submit = (event: FormEvent): void => {
    event.preventDefault();
    if (cannotSend) {
      return;
    }
    if (kind === "cancel") {
      setConfirming(true);
      return;
    }
    void deliver();
  };

  return (
    <div>
      <form className={styles.root} onSubmit={submit}>
        {!disabled && <AttachButton onFiles={(files) => void attachments.attach(files)} />}
        <TextField
          select
          size="small"
          className={styles.kind}
          value={kind}
          disabled={disabled}
          onChange={(e) => setKind(e.target.value as Kind)}
          slotProps={{ select: { SelectDisplayProps: { "aria-label": "Kind" } } }}
        >
          {kinds.map((item) => (
            <MenuItem key={item.value} value={item.value}>
              {item.label}
            </MenuItem>
          ))}
        </TextField>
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
          slotProps={{ htmlInput: { "aria-label": "Message", "aria-describedby": hintId } }}
        />
        <Button type="submit" size={phone ? "small" : "medium"} className={styles.send} variant="contained" loading={sending} loadingPosition="end" disabled={cannotSend}>
          Send
        </Button>
      </form>
      <p id={hintId} className={styles.hint}>
        {hint ?? (phone ? "Enter adds a line" : "Enter to send · Shift+Enter for a new line")}
      </p>
      {!disabled && <AttachmentTray text={message} onTextChange={setMessage} attachments={attachments} />}
      <ConfirmDialog
        open={confirming}
        title="Cancel this agent's work?"
        confirmLabel="Cancel the work"
        cancelLabel="Keep working"
        tone="danger"
        onClose={() => setConfirming(false)}
        onConfirm={deliver}
      >
        The agent is told to stop what it is doing. Your message is sent as the reason.
      </ConfirmDialog>
    </div>
  );
};
