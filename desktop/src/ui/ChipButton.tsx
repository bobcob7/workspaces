import type { JSX, ReactNode } from "react";
import { CheckIcon, CloseIcon } from "./icons";
import { IconButton } from "./IconButton";
import styles from "./chips.module.css";

export interface ChipButtonProps {
  readonly children: ReactNode;
  readonly onClick: () => void;
  readonly pressed?: boolean;
  readonly icon?: ReactNode;
  readonly onRemove?: () => void;
  readonly removeLabel?: string;
  readonly disabled?: boolean;
}

// A clickable chip: it opens something, or it is a filter toggle when `pressed` is set.
export const ChipButton = ({
  children,
  onClick,
  pressed,
  icon,
  onRemove,
  removeLabel,
  disabled = false,
}: ChipButtonProps): JSX.Element => {
  const chip = (
    <button
      type="button"
      className={styles.chip}
      aria-pressed={pressed}
      disabled={disabled}
      onClick={onClick}
    >
      {pressed ? <CheckIcon /> : icon}
      {children}
    </button>
  );

  if (!onRemove) {
    return chip;
  }

  // The remove button is a sibling, not a child: a button may not contain another button.
  const name = removeLabel ?? (typeof children === "string" ? `Remove ${children}` : "Remove");
  return (
    <span className={styles.removable}>
      {chip}
      <IconButton label={name} icon={<CloseIcon />} onClick={onRemove} disabled={disabled} />
    </span>
  );
};
