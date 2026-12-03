import { Button } from "@mui/material";
import type { JSX } from "react";
import styles from "./Sidebar.module.css";

export interface SelectionHeaderProps {
  readonly active: boolean;
  readonly count: number; // selected keys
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
  allSelected,
  onStart,
  onSelectAll,
  onClear,
  onDone,
}: SelectionHeaderProps): JSX.Element => {
  if (!active) {
    return (
      <span className={styles.selectionBar}>
        <Button size="small" className={styles.selectAction} aria-label="Select agents" onClick={onStart}>
          Select
        </Button>
      </span>
    );
  }
  return (
    <span className={styles.selectionBar}>
      <span role="status">{`${count} selected`}</span>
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
