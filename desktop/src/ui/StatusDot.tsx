import type { JSX } from "react";
import styles from "./chips.module.css";

export type DotStatus =
  | "working"
  | "needs-input"
  | "idle"
  | "done"
  | "starting"
  | "stopped"
  | "running"
  | "pending"
  | "unknown"
  | "online"
  | "offline"
  | "stale";

export interface StatusDotProps {
  readonly status: DotStatus;
  readonly label: string;
  readonly showLabel?: boolean;
}

// The colour is never the only signal: the dot is named (or labelled on screen), and offline and stale differ in shape.
export const StatusDot = ({ status, label, showLabel = false }: StatusDotProps): JSX.Element => (
  <span
    className={styles.root}
    data-status={status}
    role={showLabel ? undefined : "img"}
    aria-label={showLabel ? undefined : label}
  >
    <span className={styles.dot} aria-hidden="true" />
    {showLabel ? <span className={styles.label}>{label}</span> : null}
  </span>
);
