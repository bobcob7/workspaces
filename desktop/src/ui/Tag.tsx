import type { JSX, ReactNode } from "react";
import styles from "./chips.module.css";

export type Tone = "neutral" | "accent" | "success" | "warning" | "danger" | "info";

export interface TagProps {
  readonly tone?: Tone;
  readonly icon?: ReactNode;
  readonly children: ReactNode;
}

// A static label such as an environment, a kind or a scope. Use ChipButton for anything clickable.
export const Tag = ({ tone = "neutral", icon, children }: TagProps): JSX.Element => (
  <span className={`${styles.tag} ${styles[tone]}`}>
    {icon ? (
      <span className={styles.tagIcon} aria-hidden="true">
        {icon}
      </span>
    ) : null}
    {children}
  </span>
);
