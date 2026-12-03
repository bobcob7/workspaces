import type { JSX, ReactNode } from "react";
import { InfoIcon } from "./icons";
import styles from "./states.module.css";

export interface DisabledReasonProps {
  /** Referenced by each disabled control's `aria-describedby`. */
  readonly id: string;
  readonly children: ReactNode;
}

// One line that says why actions are unavailable, e.g. "mini is offline, so these actions are unavailable until it reconnects."
export const DisabledReason = ({ id, children }: DisabledReasonProps): JSX.Element => (
  <p id={id} className={styles.reason}>
    <span className={styles.reasonIcon} aria-hidden="true">
      <InfoIcon size={16} />
    </span>
    {children}
  </p>
);
