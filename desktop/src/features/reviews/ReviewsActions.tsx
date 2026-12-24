import { Button, useMediaQuery } from "@mui/material";
import type { JSX } from "react";
import { useAppDispatch, useAppSelector } from "../../store";
import { PHONE_QUERY } from "../../styles/breakpoints";
import { IconButton } from "../../ui/IconButton";
import { PlusIcon } from "../../ui/icons";
import { OverflowMenu, type MenuItemSpec } from "../../ui/OverflowMenu";
import { watchedCount } from "./groups";
import { addDialogOpened, checkNow, watchedOpened } from "./reviewsSlice";
import styles from "./ReviewsActions.module.css";

/** How long ago the last check ran, in whole minutes; "just now" under a minute. */
const checkedAgo = (ms: number): string => {
  const minutes = Math.floor((Date.now() - ms) / 60_000);
  return minutes < 1 ? "just now" : `${minutes} min ago`;
};

const statusText = (watched: number, checkable: boolean, checking: boolean, checkedAtMs: number | null): string => {
  if (!checkable) {
    return "No repos watched";
  }
  const repos = watched === 0 ? "No repos watched" : `${watched} ${watched === 1 ? "repo" : "repos"} watched`;
  if (checking) {
    return `${repos} · Checking…`;
  }
  return checkedAtMs === null ? `${repos} · Not checked yet` : `${repos} · Checked ${checkedAgo(checkedAtMs)}`;
};

/**
 * The Reviews section's top-bar actions: status, Check now, Review a pull request…, and the ⋯ menu with Watched repos.
 * A phone's header is one row at 390px, so there the status is only read aloud, Check now moves into ⋯ and the
 * Review button is an icon (navigation.md).
 */
export const ReviewsActions = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const phone = useMediaQuery(PHONE_QUERY);
  const view = useAppSelector((s) => s.reviews.view);
  const watched = watchedCount(view);
  // A check also reads the pull requests added by URL again.
  const checkable = watched > 0 || view?.prs.some((p) => p.added) === true;
  const checking = view?.checking === true;
  const check = (): void => void dispatch(checkNow());
  const review = (): void => void dispatch(addDialogOpened());
  const watchedRepos: MenuItemSpec = { label: "Watched repos…", onSelect: () => dispatch(watchedOpened()) };
  const checkItem: MenuItemSpec = { label: "Check now", onSelect: check, disabledReason: checking ? "Checking…" : undefined };
  return (
    <>
      <span className={phone ? styles.srOnly : styles.status}>{statusText(watched, checkable, checking, view?.checkedAtMs ?? null)}</span>
      {!phone && checkable && (
        <Button size="small" loading={checking} onClick={check}>
          Check now
        </Button>
      )}
      {phone ? (
        <IconButton label="Review a pull request…" icon={<PlusIcon size={20} />} onClick={review} />
      ) : (
        <Button size="small" onClick={review}>
          Review a pull request…
        </Button>
      )}
      <OverflowMenu items={phone && checkable ? [checkItem, watchedRepos] : [watchedRepos]} />
    </>
  );
};
