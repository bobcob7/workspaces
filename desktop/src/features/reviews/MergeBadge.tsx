import type { JSX } from "react";
import type { MergeInfo } from "../../api";
import { checksSummary, mergeLabels, mergeTones } from "./groups";
import styles from "./MergeBadge.module.css";

export interface MergeBadgeProps {
  readonly merge: MergeInfo;
  readonly compact?: boolean;
}

/**
 * A pull request's merge status: the label, toned by status, then the other reasons and the checks as visible text
 * (a title is not seen on a phone, and the reasons are the only explanation of a blocked merge).
 */
export const MergeBadge = ({ merge, compact = false }: MergeBadgeProps): JSX.Element => {
  const reasons = merge.reasons.filter((reason) => reason !== merge.status).map((reason) => mergeLabels[reason]);
  const checks = checksSummary(merge.checks);
  return (
    <span className={styles.wrap}>
      <span className={compact ? `${styles.root} ${styles.compact}` : styles.root} data-tone={mergeTones[merge.status]}>
        {mergeLabels[merge.status]}
      </span>
      {reasons.length > 0 && <span className={styles.detail}>{reasons.join(" · ")}</span>}
      {checks !== null && <span className={styles.detail}>{checks}</span>}
    </span>
  );
};
