import { Button } from "@mui/material";
import type { JSX } from "react";
import { useAppDispatch, useAppSelector } from "../../store";
import { OverflowMenu } from "../../ui/OverflowMenu";
import { watchedCount } from "./groups";
import { addDialogOpened, checkNow, watchedOpened } from "./reviewsSlice";
import styles from "./ReviewsActions.module.css";

/** How long ago the last check ran, in whole minutes; "just now" under a minute. */
const checkedAgo = (ms: number): string => {
  const minutes = Math.floor((Date.now() - ms) / 60_000);
  return minutes < 1 ? "just now" : `${minutes} min ago`;
};

const statusText = (watched: number, checking: boolean, checkedAtMs: number | null): string => {
  if (watched === 0) {
    return "No repos watched";
  }
  const repos = `${watched} ${watched === 1 ? "repo" : "repos"} watched`;
  if (checking) {
    return `${repos} · Checking…`;
  }
  return checkedAtMs === null ? `${repos} · Not checked yet` : `${repos} · Checked ${checkedAgo(checkedAtMs)}`;
};

/** The Reviews section's top-bar actions: status, Check now, and the ⋯ menu with Watched repos. */
export const ReviewsActions = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const view = useAppSelector((s) => s.reviews.view);
  const watched = watchedCount(view);
  const checking = view?.checking === true;
  return (
    <>
      <span className={styles.status}>{statusText(watched, checking, view?.checkedAtMs ?? null)}</span>
      {watched > 0 && (
        <Button size="small" loading={checking} onClick={() => void dispatch(checkNow())}>
          Check now
        </Button>
      )}
      <Button size="small" onClick={() => dispatch(addDialogOpened())}>
        Review a pull request…
      </Button>
      <OverflowMenu items={[{ label: "Watched repos…", onSelect: () => dispatch(watchedOpened()) }]} />
    </>
  );
};
