import type { JSX } from "react";
import { Skeleton } from "@mui/material";
import styles from "./states.module.css";

export interface ListSkeletonProps {
  /** 3 to 8 rows. */
  readonly rows?: number;
  /** 1 line per row, or 2 (a primary line and a secondary line). */
  readonly lines?: 1 | 2;
  /** The accessible name of the status region. */
  readonly label?: string;
}

// Static placeholder rows for a list's first load. No shimmer: the rows are fixed blocks in the list's own row height.
const WIDTHS = [60, 45, 70, 55, 65, 50, 75, 40] as const;

// The colour goes through `sx`: MUI's own Skeleton background would otherwise win the cascade over a class.
const blockSx = { bgcolor: "var(--color-surface-hover)", borderRadius: "var(--radius-sm)" } as const;
const dotSx = { bgcolor: "var(--color-surface-hover)", borderRadius: "var(--radius-full)" } as const;

export const ListSkeleton = ({ rows = 6, lines = 1, label = "Loading" }: ListSkeletonProps): JSX.Element => {
  const count = Math.min(8, Math.max(3, rows));
  return (
    <div role="status" aria-label={label} className={styles.skeleton}>
      {Array.from({ length: count }, (_, index) => {
        const width = WIDTHS[index % WIDTHS.length] ?? 50;
        return (
          <div key={index} className={`${styles.skeletonRow} ${lines === 2 ? styles.skeletonRowTwoLines : ""}`}>
            <Skeleton animation={false} variant="rectangular" className={styles.skeletonDot} sx={dotSx} />
            <div className={styles.skeletonLines}>
              <Skeleton
                animation={false}
                variant="rectangular"
                className={styles.skeletonBar}
                sx={blockSx}
                style={{ width: `${width}%` }}
              />
              {lines === 2 ? (
                <Skeleton
                  animation={false}
                  variant="rectangular"
                  className={styles.skeletonBar}
                  sx={blockSx}
                  style={{ width: `${Math.max(30, width - 20)}%` }}
                />
              ) : null}
            </div>
          </div>
        );
      })}
    </div>
  );
};
