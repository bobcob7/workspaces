import { Button } from "@mui/material";
import { useCallback, useEffect, type JSX } from "react";
import { age } from "../../format";
import { EmptyState } from "../../ui/EmptyState";
import { List, ListRow, type ListGroupSpec } from "../../ui/List";
import { ListSkeleton } from "../../ui/ListSkeleton";
import { SearchField } from "../../ui/SearchField";
import { useAppDispatch, useAppSelector } from "../../store";
import { AddRepoPanel } from "./AddRepoPanel";
import { filterRepos, groupRepos, nameOf, repoSummary, workspacesWith } from "./repos";
import { addOpened, fetchRepos, filterChanged, selectRepo } from "./reposSlice";
import { reviewsSlot } from "./reviewsSlot";
import styles from "./ReposList.module.css";

/** The cached repos, grouped by host/owner, with a filter, and the Add repo panel at the top. */
export const ReposList = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const repos = useAppSelector((s) => s.repos.repos);
  const loaded = useAppSelector((s) => s.repos.loaded);
  const filter = useAppSelector((s) => s.repos.filter);
  const selectedId = useAppSelector((s) => s.repos.selectedId);
  const fetching = useAppSelector((s) => s.repos.fetching);
  const fetchingAll = useAppSelector((s) => s.repos.fetchingAll);
  const entries = useAppSelector((s) => s.agents.entries);
  useEffect(() => {
    void dispatch(fetchRepos());
  }, [dispatch]);
  const matching = filterRepos(repos, filter);
  const groups = groupRepos(matching);
  const specs: readonly ListGroupSpec[] = groups.map((group) => ({
    id: group.id,
    label: group.id,
    keys: group.repos.map((repo) => repo.id),
  }));
  const Icons = reviewsSlot.RepoReviewsIcons;
  const onFilter = useCallback((value: string) => dispatch(filterChanged(value)), [dispatch]);
  const clearFilter = useCallback(() => dispatch(filterChanged("")), [dispatch]);
  const empty =
    repos.length === 0 ? (
      <EmptyState
        title="No cached repos yet"
        action={
          <Button variant="contained" onClick={() => dispatch(addOpened())}>
            Add repo…
          </Button>
        }
      >
        Repos you use in workspaces are cached here.
      </EmptyState>
    ) : (
      <EmptyState
        title={`No repo matches “${filter.trim()}”`}
        action={
          <Button variant="outlined" onClick={clearFilter}>
            Clear
          </Button>
        }
      />
    );
  return (
    <div className={styles.root}>
      <div className={styles.header}>
        <SearchField
          label="Filter repos"
          value={filter}
          onChange={onFilter}
          resultCount={filter.trim() === "" ? undefined : matching.length}
          resultNoun={["repo", "repos"]}
        />
      </div>
      <AddRepoPanel />
      <div className={styles.body}>
        {loaded ? (
          <List
            label="Repos"
            items={matching}
            getKey={(repo) => repo.id}
            selectedKey={selectedId}
            onSelect={(id) => void dispatch(selectRepo(id))}
            groups={specs}
            empty={empty}
            renderItem={(repo) => (
              <ListRow
                primary={nameOf(repo.id)}
                secondary={repoSummary(repo, workspacesWith(entries, repo.id).length)}
                meta={fetchingAll || fetching.includes(repo.id) ? "fetching…" : age(repo.lastFetchedAt)}
                trailing={Icons !== undefined ? <Icons repoId={repo.id} /> : undefined}
              />
            )}
          />
        ) : (
          <ListSkeleton label="Loading repos" />
        )}
      </div>
    </div>
  );
};
