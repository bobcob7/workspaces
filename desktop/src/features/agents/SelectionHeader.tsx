import { Button } from "@mui/material";
import { useEffect, useRef, type JSX } from "react";
import styles from "./Sidebar.module.css";

export interface SelectionHeaderProps {
  readonly active: boolean;
  readonly count: number; // selected keys
  /** How many of them have no row on screen (a hidden, filtered-out or collapsed child selected through its parent). */
  readonly notShown?: number;
  readonly allSelected: boolean; // every matching row on screen is selected
  readonly onStart: () => void;
  readonly onSelectAll: () => void;
  readonly onClear: () => void;
  readonly onDone: () => void;
}

/** The selection controls in the All agents heading: Select when the mode is off; the count and its actions when it is on. */
export const SelectionHeader = ({
  active,
  count,
  notShown = 0,
  allSelected,
  onStart,
  onSelectAll,
  onClear,
  onDone,
}: SelectionHeaderProps): JSX.Element => {
  const bar = useRef<HTMLSpanElement>(null);
  const selectButton = useRef<HTMLButtonElement>(null);
  // Set when the Select button starts the mode: its replacement takes focus, so a keyboard user is not dropped on <body>.
  const focusFirst = useRef(false);
  const wasActive = useRef(active);
  useEffect(() => {
    if (active && focusFirst.current) {
      bar.current?.querySelector("button")?.focus();
    }
    if (!active && wasActive.current) {
      // Leaving the mode (Done, Esc, a finished run): back to Select, unless focus went elsewhere on purpose.
      const current = document.activeElement;
      if (current === null || current === document.body || current.closest("nav") !== null) {
        selectButton.current?.focus();
      }
    }
    focusFirst.current = false;
    wasActive.current = active;
  }, [active]);
  if (!active) {
    return (
      <span className={styles.selectionBar}>
        <Button
          ref={selectButton}
          size="small"
          className={styles.selectAction}
          aria-label="Select agents"
          onClick={() => {
            focusFirst.current = true;
            onStart();
          }}
        >
          Select
        </Button>
      </span>
    );
  }
  return (
    <span ref={bar} className={`${styles.selectionBar} ${styles.selectionBarOn}`}>
      <span role="status" className={notShown > 0 ? styles.selectionCount : undefined}>
        {notShown > 0 ? `${count} selected (${notShown} not shown)` : `${count} selected`}
      </span>
      {allSelected ? null : (
        <Button size="small" className={styles.selectAction} onClick={onSelectAll}>
          Select all
        </Button>
      )}
      {count === 0 ? null : (
        <Button size="small" className={styles.selectAction} onClick={onClear}>
          Clear
        </Button>
      )}
      <Button size="small" className={styles.selectAction} onClick={onDone}>
        Done
      </Button>
    </span>
  );
};
