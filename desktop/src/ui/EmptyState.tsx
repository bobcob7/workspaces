import type { JSX, ReactNode } from "react";
import styles from "./states.module.css";

export interface EmptyStateProps {
  readonly title: string;
  /** One sentence. */
  readonly children?: ReactNode;
  /** The one primary action. */
  readonly action?: ReactNode;
  /** An optional secondary link or button. */
  readonly secondary?: ReactNode;
  /** The section's icon, 20px. */
  readonly icon?: ReactNode;
}

// A list, pane or region with nothing to show. Not for loading, and not for errors.
export const EmptyState = ({ title, children, action, secondary, icon }: EmptyStateProps): JSX.Element => (
  <div className={styles.empty}>
    {icon ? (
      <span className={styles.emptyIcon} aria-hidden="true">
        {icon}
      </span>
    ) : null}
    <h2 className={styles.emptyTitle}>{title}</h2>
    {children ? <p className={styles.muted}>{children}</p> : null}
    {action ? <div className={styles.actions}>{action}</div> : null}
    {secondary ? <div className={styles.secondary}>{secondary}</div> : null}
  </div>
);
