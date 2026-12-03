import type { JSX, ReactNode } from "react";
import styles from "./blocks.module.css";

export interface CardProps {
  readonly title?: ReactNode;
  readonly actions?: ReactNode;
  readonly children: ReactNode;
  readonly as?: "section" | "div";
}

// A bordered block with a Section-title heading. Collapsible cards use Disclosure with level="card" instead.
export const Card = ({ title, actions, children, as = "section" }: CardProps): JSX.Element => {
  const Root = as;
  return (
    <Root className={styles.card}>
      {title || actions ? (
        <div className={styles.header}>
          {title ? <h2 className={styles.title}>{title}</h2> : null}
          {actions ? <div className={styles.actions}>{actions}</div> : null}
        </div>
      ) : null}
      {children}
    </Root>
  );
};
