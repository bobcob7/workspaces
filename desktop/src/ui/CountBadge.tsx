import type { JSX } from "react";
import styles from "./chips.module.css";

export interface CountBadgeProps {
  readonly count: number;
  readonly label: string;
  readonly tone?: "attention" | "neutral" | "accent";
}

const toneClass = {
  attention: styles.countAttention,
  neutral: styles.countNeutral,
  accent: styles.countAccent,
} as const;

// A number on a rail item, tab or group header. Renders nothing at zero. The label is the accessible name ("3 need input").
export const CountBadge = ({ count, label, tone = "neutral" }: CountBadgeProps): JSX.Element | null => {
  if (count === 0) {
    return null;
  }
  return (
    <span className={`${styles.count} ${toneClass[tone]}`} role="img" aria-label={label}>
      <span aria-hidden="true">{count}</span>
    </span>
  );
};
