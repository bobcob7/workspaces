import { Button } from "@mui/material";
import { useState, type JSX } from "react";
import { CheckIcon } from "../../ui/icons";

interface CopyButtonProps {
  /** The name the button is announced by, as `Copy <label>`. */
  readonly label: string;
  readonly text: string;
  readonly className?: string;
  readonly onFailed?: () => void;
}

/** Copies `text`; after a successful copy the button reads Copied (settings-about, A40). */
export const CopyButton = ({ label, text, className, onFailed }: CopyButtonProps): JSX.Element => {
  const [copied, setCopied] = useState(false);
  const copy = async (): Promise<void> => {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
    } catch {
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
