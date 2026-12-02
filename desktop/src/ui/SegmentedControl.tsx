import { ToggleButton, ToggleButtonGroup } from "@mui/material";
import { useId, type JSX, type KeyboardEvent, type ReactNode } from "react";
import styles from "./SegmentedControl.module.css";

export interface SegmentedOption<T extends string> {
  readonly value: T;
  readonly label: string;
  readonly icon?: ReactNode;
  readonly disabledReason?: string;
}

export interface SegmentedControlProps<T extends string> {
  /** The group's accessible name. */
  readonly label: string;
  readonly value: T;
  readonly options: readonly SegmentedOption<T>[];
  readonly onChange: (value: T) => void;
  readonly size?: "sm" | "md";
}

const NEXT_KEYS: readonly string[] = ["ArrowRight", "ArrowDown"];
const PREVIOUS_KEYS: readonly string[] = ["ArrowLeft", "ArrowUp"];

/**
 * Picks one of 2–4 values that change how something is shown or decided. Arrow keys move focus between the
 * options; only Enter or Space selects one, as with any button.
 */
export const SegmentedControl = <T extends string>({
  label,
  value,
  options,
  onChange,
  size = "sm",
}: SegmentedControlProps<T>): JSX.Element => {
  const reasonId = useId();
  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>): void => {
    const step = NEXT_KEYS.includes(event.key) ? 1 : PREVIOUS_KEYS.includes(event.key) ? -1 : 0;
    if (step === 0) {
      return;
    }
    const buttons = Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>("button:not(:disabled)"));
    const current = buttons.indexOf(event.target as HTMLButtonElement);
    if (current === -1) {
      return;
    }
    event.preventDefault();
    buttons[(current + step + buttons.length) % buttons.length]?.focus();
  };
  const reasons = options.filter((option) => option.disabledReason !== undefined);
  return (
    <>
      <ToggleButtonGroup
        exclusive
        aria-label={label}
        value={value}
        className={`${styles.group} ${styles[size]}`}
        onKeyDown={onKeyDown}
        // Clicking the selected option makes MUI emit null: keep the value that is already chosen.
        onChange={(_event, next: T | null) => {
          if (next !== null) {
            onChange(next);
          }
        }}
      >
        {options.map((option) => (
          <ToggleButton
            key={option.value}
            value={option.value}
            disabled={option.disabledReason !== undefined}
            aria-describedby={option.disabledReason !== undefined ? `${reasonId}-${option.value}` : undefined}
            className={styles.button}
          >
            {option.icon}
            {option.label}
          </ToggleButton>
        ))}
      </ToggleButtonGroup>
      {/* Outside the group so the reason is described, not read as part of the option's name. */}
      {reasons.map((option) => (
        <span key={option.value} id={`${reasonId}-${option.value}`} className={styles.hidden}>
          {option.disabledReason}
        </span>
      ))}
    </>
  );
};
