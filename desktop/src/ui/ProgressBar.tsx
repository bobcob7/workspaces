import type { JSX } from "react";
import styles from "./ProgressBar.module.css";

export interface ProgressBarProps {
  /** The bar's accessible name, e.g. "fix-login progress". */
  readonly label: string;
  readonly value: number;
  /** Nothing is drawn unless max is finite and above 0. */
  readonly max: number;
  /** aria-valuetext; by default the count and the percentage, with "failed" for the danger tone. */
  readonly valueText?: string;
  /** Visible text beside the bar; the count of steps when not given, nothing when null. */
  readonly caption?: string | null;
  /** The danger tone is for a failing verdict. */
  readonly tone?: "accent" | "danger";
  /** sm: rows and cards; md: the root summary and the bulk bar. */
  readonly size?: "sm" | "md";
}

/** A determinate bar with a visible count (ADR 0092 D5); null unless max is finite and > 0. */
export const ProgressBar = ({
  label,
  value,
  max,
  valueText,
  caption,
  tone = "accent",
  size = "sm",
}: ProgressBarProps): JSX.Element | null => {
  if (!Number.isFinite(max) || max <= 0) {
    return null;
  }
  const clamped = Number.isFinite(value) ? Math.min(Math.max(value, 0), max) : 0;
  const percent = Math.round((100 * clamped) / max);
  const text = valueText ?? `${clamped} of ${max} steps, ${percent}%${tone === "danger" ? ", failed" : ""}`;
  const shown = caption === undefined ? `${clamped} of ${max} steps` : caption;
  return (
    <div className={styles.wrap} data-size={size}>
      <div
        role="progressbar"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={max}
        aria-valuenow={clamped}
        aria-valuetext={text}
        className={styles.track}
        data-tone={tone}
      >
        <span className={styles.fill} style={{ transform: `scaleX(${clamped / max})` }} />
      </div>
      {shown === null ? null : <span className={styles.caption}>{shown}</span>}
    </div>
  );
};
