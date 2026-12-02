import { Fragment, type JSX } from "react";
import type { CachedRepo, Entry } from "../../api";
import { count, formatSize } from "../../format";
import { useAppDispatch } from "../../store";
import { ConfirmDialog } from "../../ui/ConfirmDialog";
import { shortCachePath } from "./repos";
import { removeRepo } from "./reposSlice";
import { reviewsSlot } from "./reviewsSlot";
import styles from "./RepoDialogs.module.css";

export interface RemoveRepoDialogProps {
  readonly repo: CachedRepo;
  readonly workspaces: readonly Entry[];
  readonly open: boolean;
  readonly onClose: () => void;
}

const names = (workspaces: readonly Entry[]): JSX.Element[] =>
  workspaces.map((w, i) => (
    <Fragment key={w.key}>
      {i > 0 && (i === workspaces.length - 1 ? " and " : ", ")}
      <code>{w.name}</code>
    </Fragment>
  ));

/** owner/name of a repo id, without its host. */
const shortName = (id: string): string => id.split("/").slice(1).join("/");

/**
 * Confirms ws cache remove, saying what is deleted and what keeps working. It stays open, busy, until the remove
 * finishes; a failed remove reports itself in an error toast.
 */
export const RemoveRepoDialog = ({ repo, workspaces, open, onClose }: RemoveRepoDialogProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const Note = reviewsSlot.RemoveRepoReviewsNote;
  return (
    <ConfirmDialog
      open={open}
      title={`Remove repo ${shortName(repo.id)} from the cache?`}
      confirmLabel="Remove"
      tone="danger"
      onClose={onClose}
      onConfirm={async () => {
        await dispatch(removeRepo(repo.id));
      }}
    >
      <div className={styles.prose}>
        <p>
          Deletes the cached copy at <code>{shortCachePath(repo.path)}</code> ({formatSize(repo.sizeBytes)}). The next
          workspace that needs it clones it again from upstream.
        </p>
        {workspaces.length > 0 && (
          <p>
            Its {count(workspaces.length, "workspace")}, {names(workspaces)}, keep{workspaces.length === 1 ? "s" : ""}{" "}
            working: {workspaces.length === 1 ? "its repo doesn't" : "their repos don't"} depend on the cache's copy.
          </p>
        )}
        {Note !== undefined && (
          <p>
            <Note repoId={repo.id} />
          </p>
        )}
      </div>
    </ConfirmDialog>
  );
};
