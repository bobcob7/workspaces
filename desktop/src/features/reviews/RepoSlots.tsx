import { FormControlLabel, Switch } from "@mui/material";
import type { JSX } from "react";
import type { ReviewsView } from "../../api";
import { useAppSelector } from "../../store";
import { BoltIcon, EyeIcon } from "../../ui/icons";
import styles from "./RepoSlots.module.css";

/**
 * Whether Reviews can check a repo: one the last check resolved to a forge,
 * or, for a repo not cached yet, one on github.com (ADR 0035).
 */
export const isGitHubRepo = (repoId: string, view: ReviewsView | null): boolean => {
  const known = view?.repos.find((r) => r.id === repoId);
  if (known !== undefined) {
    return known.forge !== null;
  }
  const parts = repoId.split("/");
  return parts.length === 3 && (parts[0] === "github.com" || (view?.repos.some((r) => r.forge !== null && r.id.startsWith(`${parts[0] ?? ""}/`)) ?? false));
};

interface RepoIdProps {
  readonly repoId: string;
}

/** The eye (watched) and bolt (auto-review) after a repo's name in Repos. */
export const RepoReviewsIcons = ({ repoId }: RepoIdProps): JSX.Element | null => {
  const repo = useAppSelector((s) => s.reviews.view?.repos.find((r) => r.id === repoId));
  if (repo === undefined || !repo.watch) {
    return null;
  }
  return (
    <span className={styles.icons}>
      <EyeIcon title="Watched in Reviews" />
      {repo.autoReview && <BoltIcon title="Auto-review on" />}
    </span>
  );
};

interface AddRepoWatchProps {
  readonly repoId: string | null;
  readonly checked: boolean;
  readonly onChange: (checked: boolean) => void;
}

/** The Add repo dialog's Watch switch, shown once the spec resolves to a GitHub repo. */
export const AddRepoWatchSwitch = ({ repoId, checked, onChange }: AddRepoWatchProps): JSX.Element | null => {
  const view = useAppSelector((s) => s.reviews.view);
  if (repoId === null || !isGitHubRepo(repoId, view)) {
    return null;
  }
  return (
    <FormControlLabel
      control={<Switch checked={checked} onChange={(e) => onChange(e.target.checked)} />}
      label="Watch pull requests in Reviews"
    />
  );
};

/** What removing a repo means for Reviews, for the Remove dialog. */
export const RemoveRepoReviewsNote = ({ repoId }: RepoIdProps): JSX.Element | null => {
  const watched = useAppSelector((s) => s.reviews.view?.repos.find((r) => r.id === repoId)?.watch === true);
  if (!watched) {
    return null;
  }
  return (
    <>
      Its pull requests stop being checked and leave Reviews. Review workspaces stay in Agents until you remove them.
    </>
  );
};
