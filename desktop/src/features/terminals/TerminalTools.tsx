import { Button, Link, TextField } from "@mui/material";
import { useEffect, useId, useRef, useState, type JSX } from "react";
import { api } from "../../api";
import { Drawer } from "../../ui/Drawer";
import { InlinePanel } from "../../ui/InlinePanel";
import { useAppDispatch } from "../../store";
import { noticeShown } from "../ui/uiSlice";
import { copyText, extractUrls, readClipboard } from "./clipboard";
import { useTerminalRegistry } from "./context";
import styles from "./TerminalTools.module.css";

type Panel = "paste" | "text" | null;

/** How long a Copy button says "Copied" after it copied. */
const copiedMs = 1500;

interface TextPanelProps {
  readonly terminalKey: string;
  readonly selected: string;
  readonly onCopied: () => void;
}

/** The read-only terminal text, its links and a Copy per link, shown in the Terminal text drawer. */
const TextPanel = ({ terminalKey, selected, onCopied }: TextPanelProps): JSX.Element => {
  const registry = useTerminalRegistry();
  const [text] = useState(() => registry.text(terminalKey));
  const [copiedUrl, setCopiedUrl] = useState<string | null>(null);
  const urls = extractUrls(text);
  const box = useRef<HTMLTextAreaElement | null>(null);
  const attach = (element: HTMLTextAreaElement | null): void => {
    box.current = element;
    if (element === null) {
      return;
    }
    element.scrollTop = element.scrollHeight;
    const start = selected === "" ? -1 : text.indexOf(selected);
    if (start >= 0) {
      element.setSelectionRange(start, start + selected.length);
    }
  };
  const copyUrl = async (url: string): Promise<void> => {
    if (await copyText(url)) {
      onCopied();
      setCopiedUrl(url);
      window.setTimeout(() => setCopiedUrl((current) => (current === url ? null : current)), copiedMs);
    }
  };
  return (
    <>
      {urls.length > 0 && (
        <ul className={styles.links} aria-label="Links">
          {urls.map((url) => (
            <li key={url} className={styles.link}>
              <Link component="button" type="button" className={styles.url} onClick={() => void api.openExternal(url)}>
                {url}
              </Link>
              <Button size="small" className={styles.tool} aria-label={`Copy ${url}`} onClick={() => void copyUrl(url)}>
                {copiedUrl === url ? "Copied" : "Copy"}
              </Button>
            </li>
          ))}
        </ul>
      )}
      <TextField
        fullWidth
        multiline
        minRows={8}
        maxRows={24}
        margin="dense"
        inputRef={attach}
        value={text}
        slotProps={{ input: { readOnly: true }, htmlInput: { "aria-label": "Terminal text", className: styles.mono } }}
      />
    </>
  );
};

export interface TerminalToolsProps {
  readonly terminalKey: string;
  readonly generation: number;
}

/** Copy, paste and select-text buttons for a terminal, for browsers and phones where xterm's own selection falls short. */
export const TerminalTools = ({ terminalKey, generation }: TerminalToolsProps): JSX.Element => {
  const registry = useTerminalRegistry();
  const dispatch = useAppDispatch();
  const copyReasonId = useId();
  const [selection, setSelection] = useState("");
  const [panel, setPanel] = useState<Panel>(null);
  const [panelSelection, setPanelSelection] = useState("");
  const [pasteText, setPasteText] = useState("");
  useEffect(() => {
    setSelection("");
    return registry.onSelectionChange(terminalKey, () => setSelection(registry.selection(terminalKey)));
  }, [registry, terminalKey, generation]);
  const copied = (): void => {
    dispatch(noticeShown({ severity: "success", message: "Copied" }));
  };
  const copy = async (): Promise<void> => {
    if (await copyText(selection)) {
      copied();
      return;
    }
    setPanelSelection(selection);
    setPanel("text");
  };
  const paste = async (): Promise<void> => {
    const text = await readClipboard();
    if (text === null) {
      setPanel("paste");
      return;
    }
    registry.paste(terminalKey, text);
  };
  const close = (): void => setPanel(null);
  const sendPaste = (): void => {
    if (pasteText === "") {
      return;
    }
    registry.paste(terminalKey, pasteText);
    setPasteText("");
    close();
  };
  return (
    <>
      <div className={styles.root} role="toolbar" aria-label="Terminal tools">
        <Button
          size="small"
          className={styles.tool}
          disabled={selection === ""}
          aria-describedby={selection === "" ? copyReasonId : undefined}
          onClick={() => void copy()}
        >
          Copy
        </Button>
        {selection === "" && (
          <span id={copyReasonId} className="sr-only">
            Select text in the terminal first
          </span>
        )}
        <Button size="small" className={styles.tool} onClick={() => void paste()}>
          Paste
        </Button>
        <Button
          size="small"
          className={styles.tool}
          onClick={() => {
            setPanelSelection(selection);
            setPanel("text");
          }}
        >
          Select text
        </Button>
      </div>
      <InlinePanel open={panel === "paste"} title="Paste into the terminal" submitLabel="Send" onSubmit={sendPaste} onCancel={close}>
        <TextField
          autoFocus
          multiline
          fullWidth
          minRows={4}
          margin="dense"
          placeholder="Paste here (long-press, or Cmd/Ctrl+V)"
          value={pasteText}
          onChange={(e) => setPasteText(e.target.value)}
          slotProps={{ htmlInput: { "aria-label": "Text to paste", className: styles.mono } }}
        />
      </InlinePanel>
      <Drawer open={panel === "text"} title="Terminal text" width="wide" onClose={close} footer={<Button onClick={close}>Close</Button>}>
        {panel === "text" && <TextPanel terminalKey={terminalKey} selected={panelSelection} onCopied={copied} />}
      </Drawer>
    </>
  );
};
