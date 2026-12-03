import type { JSX } from "react";
import type { PullRequest } from "../../api";
import { StatusDot, type DotStatus } from "../../ui/StatusDot";
import { prStatus, type PrStatus } from "./groups";

export const prStatusLabels: Readonly<Record<PrStatus, string>> = {
  toReview: "To review",
  reviewing: "Reviewing",
  reviewed: "Reviewed",
  outOfDate: "Reviewed",
  dismissed: "Dismissed",
};

/** The shared status dot's shape and colour for each review status. */
const dotStatuses: Readonly<Record<PrStatus, DotStatus>> = {
  toReview: "needs-input",
  reviewing: "working",
  reviewed: "done",
  outOfDate: "stale",
  dismissed: "stopped",
};

export interface PrDotProps {
  readonly pr: PullRequest;
  readonly withLabel?: boolean;
}

/** A pull request's review status as a StatusDot: amber to review, blue reviewing, green reviewed, grey dismissed. */
export const PrDot = ({ pr, withLabel = false }: PrDotProps): JSX.Element => {
  const status = prStatus(pr);
  return <StatusDot status={dotStatuses[status]} label={prStatusLabels[status]} showLabel={withLabel} />;
};
