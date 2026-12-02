import { forwardRef, type JSX, type MouseEvent, type ReactNode } from "react";
import { Tooltip } from "@mui/material";
import { Kbd } from "./Kbd";
import styles from "./IconButton.module.css";

export interface IconButtonProps {
  readonly label: string;
  readonly icon: ReactNode;
  readonly onClick?: (e: MouseEvent<HTMLButtonElement>) => void;
  readonly size?: "sm" | "md";
  readonly tone?: "default" | "danger";
  readonly pressed?: boolean;
  readonly disabled?: boolean;
  readonly disabledReason?: string;
  readonly shortcut?: string;
  readonly "aria-expanded"?: boolean;
  readonly "aria-haspopup"?: "menu" | "dialog";
  readonly "aria-controls"?: string;
  readonly className?: string;
}

// An icon-only button. The label is its accessible name and its tooltip, so the two always say the same words.
export const IconButton = forwardRef<HTMLButtonElement, IconButtonProps>(function IconButton(
  {
    label,
    icon,
    onClick,
    size = "sm",
    tone = "default",
    pressed,
    disabled = false,
    disabledReason,
    shortcut,
    "aria-expanded": ariaExpanded,
    "aria-haspopup": ariaHasPopup,
    "aria-controls": ariaControls,
    className,
  },
  ref,
): JSX.Element {
  const tooltip = (
    <>
      <span>
        {label}
        {shortcut ? <Kbd keys={shortcut} /> : null}
      </span>
      {disabledReason ? <span className={styles.tipReason}>{disabledReason}</span> : null}
    </>
  );
  const classes = [
    styles.button,
    styles[size],
    tone === "danger" ? styles.danger : "",
    className ?? "",
  ]
    .filter(Boolean)
    .join(" ");

  // Disabled buttons stay focusable so the tooltip and aria-describedby still reach the user; clicks are ignored.
  const handleClick = (e: MouseEvent<HTMLButtonElement>): void => {
    if (disabled) {
      e.preventDefault();
      return;
    }
    onClick?.(e);
  };

  return (
    <Tooltip title={tooltip}>
      <button
        ref={ref}
        type="button"
        className={classes}
        aria-label={label}
        aria-pressed={pressed}
        aria-disabled={disabled ? "true" : undefined}
        aria-expanded={ariaExpanded}
        aria-haspopup={ariaHasPopup}
        aria-controls={ariaControls}
        onClick={handleClick}
      >
        {icon}
      </button>
    </Tooltip>
  );
});
