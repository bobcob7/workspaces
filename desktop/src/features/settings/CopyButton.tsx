import { Button } from "@mui/material";
import { useEffect, useState, type JSX } from "react";
import { COPIED_MS } from "../../ui/copied";
import { CheckIcon } from "../../ui/icons";

interface CopyButtonProps {
  /** The name the button is announced by, as `Copy <label>`. */
  readonly label: string;
  readonly text: string;
  readonly className?: string;
  readonly onFailed?: () => void;
}

/**
 * Copies `text`; after a successful copy the button reads Copied for COPIED_MS (settings-about, A40).
 * It reads Copy again when the time is up, when `text` changes (the new value was not copied) and when a copy fails.
 */
export const CopyButton = ({ label, text, className, onFailed }: CopyButtonProps): JSX.Element => {
  // The copy that last succeeded: a new object each time, so copying again restarts the delay, and its text,
  // so a different `text` never reads as copied.
  const [last, setCopied] = useState<{ readonly text: string } | null>(null);
  const copied = last !== null && last.text === text;

  useEffect(() => {
    if (last === null) {
      return undefined;
    }
    const timer = window.setTimeout(() => setCopied(null), COPIED_MS);
    return () => window.clearTimeout(timer);
  }, [last]);

  const copy = async (): Promise<void> => {
    try {
      await navigator.clipboard.writeText(text);
      setCopied({ text });
    } catch {
      setCopied(null);
      onFailed?.();
    }
  };
  return (
    <Button size="small" className={className} aria-label={`Copy ${label}`} onClick={() => void copy()}>
      {copied ? (
        <>
          <CheckIcon size={16} />
          Copied
        </>
      ) : (
        "Copy"
      )}
    </Button>
  );
};
