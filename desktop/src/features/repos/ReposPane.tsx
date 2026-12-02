import { Alert, Button, Tab, Tabs } from "@mui/material";
import { useState, type JSX } from "react";
import type { CachedRepo } from "../../api";
import { age, formatSize } from "../../format";
import { EmptyState } from "../../ui/EmptyState";
import { ErrorState } from "../../ui/ErrorState";
import { CopyIcon, RefreshIcon, TrashIcon } from "../../ui/icons";
import { type MenuItemSpec } from "../../ui/OverflowMenu";
import { PaneHeader, type PaneAction } from "../../ui/PaneHeader";
import { SearchField } from "../../ui/SearchField";
import { useAppDispatch, useAppSelector } from "../../store";
import { EntryRow } from "../agents/EntryRow";
import { dialogOpened, noticeShown } from "../ui/uiSlice";
import { RefsTable } from "./RefsTable";
import { RemoveRepoDialog } from "./RemoveRepoDialog";
import { nameOf, ownerOf, specFor, workspacesWith } from "./repos";
import { addOpened, fetchRepo, openInAgents, tabChosen, type RepoTab } from "./reposSlice";
import { reviewsSlot } from "./reviewsSlot";
import styles from "./ReposPane.module.css";

const tabLabels: Readonly<Record<RepoTab, string>> = { branches: "Branches", tags: "Tags", workspaces: "Workspaces" };

const tabs: readonly RepoTab[] = ["branches", "tags", "workspaces"];

const matches = (text: string, filter: string): boolean => text.toLowerCase().includes(filter.trim().toLowerCase());

const RepoDetail = ({ repo }: { readonly repo: CachedRepo }): JSX.Element => {
  const dispatch = useAppDispatch();
  const refsState = useAppSelector((s) => s.repos.refs[repo.id]);
  const fetching = useAppSelector((s) => s.repos.fetching.includes(repo.id) || s.repos.fetchingAll);
  const fetchError = useAppSelector((s) => s.repos.fetchErrors[repo.id]);
  const tab = useAppSelector((s) => s.repos.tab);
  const entries = useAppSelector((s) => s.agents.entries);
  const [filter, setFilter] = useState("");
  const [confirming, setConfirming] = useState(false);
  const refs = refsState?.listing?.refs ?? [];
  const branches = refs.filter((r) => r.kind === "branch");
  const tags = refs.filter((r) => r.kind === "tag");
  const workspaces = workspacesWith(entries, repo.id);
  const counts: Readonly<Record<RepoTab, number>> = {
    branches: refsState?.listing === null || refsState === undefined ? repo.branches : branches.length,
    tags: refsState?.listing === null || refsState === undefined ? repo.tags : tags.length,
    workspaces: workspaces.length,
  };
  const Card = reviewsSlot.RepoReviewsCard;
  const copyPath = async (): Promise<void> => {
    try {
      await navigator.clipboard.writeText(repo.path);
      dispatch(noticeShown({ severity: "info", message: "Copied the cache path" }));
    } catch {
      dispatch(noticeShown({ severity: "error", message: "Couldn't copy the cache path" }));
    }
  };

  const actions: readonly PaneAction[] = [
    { id: "agent", label: "New agent…", onSelect: () => dispatch(dialogOpened("agent", [specFor(repo.id)])) },
    { id: "shell", label: "New shell…", onSelect: () => dispatch(dialogOpened("shell", [specFor(repo.id)])) },
    {
      id: "fetch",
      label: "Fetch",
      icon: <RefreshIcon />,
      busy: fetching,
      onSelect: () => void dispatch(fetchRepo(repo.id)),
    },
  ];
  const overflow: readonly MenuItemSpec[] = [
    { label: "Copy cache path", icon: <CopyIcon />, onSelect: () => void copyPath() },
    { divider: true },
    { label: "Remove…", icon: <TrashIcon />, danger: true, onSelect: () => setConfirming(true) },
  ];

  // The refs of the selected tab, filtered; an empty tab says so once the refs have loaded.
  const refsOfTab = tab === "branches" ? branches : tags;
  const shownRefs = refsOfTab.filter((r) => matches(r.name, filter));
  const shownWorkspaces = workspaces.filter((e) => matches(e.name, filter));
  const shownCount = tab === "workspaces" ? shownWorkspaces.length : shownRefs.length;
  const emptyText =
    refsOfTab.length === 0
      ? `No ${tabLabels[tab].toLowerCase()}.`
      : `No ${tabLabels[tab].toLowerCase()} match “${filter.trim()}”.`;

  return (
    <section className={styles.root} aria-label={repo.id}>
      <PaneHeader
        title={
          <>
            <span className={styles.prefix}>{ownerOf(repo.id)}/</span>
            {nameOf(repo.id)}
          </>
        }
        actions={actions}
        overflow={overflow}
      />
      <div className={styles.content}>
        <dl className={styles.facts}>
          <dt>URL</dt>
          <dd className={styles.mono}>{repo.upstream}</dd>
          <dt>Cache path</dt>
          <dd className={styles.pathRow}>
            <span className={styles.mono}>{repo.path}</span>
            <Button size="small" aria-label="Copy cache path" onClick={() => void copyPath()}>
              Copy
            </Button>
          </dd>
          <dt>Default branch</dt>
          <dd className={styles.mono}>{repo.defaultBranch}</dd>
          <dt>Size</dt>
          <dd>{formatSize(repo.sizeBytes)}</dd>
          <dt>Last fetch</dt>
          <dd>{fetching ? "Fetching…" : age(repo.lastFetchedAt)}</dd>
        </dl>
        {Card !== undefined && <Card repoId={repo.id} />}
        {fetchError !== undefined && (
          <Alert severity="error">
            Fetching {nameOf(repo.id)} failed: {fetchError.message}
          </Alert>
        )}
        {refsState?.error != null && <Alert severity="error">{refsState.error.message}</Alert>}
        <Tabs
          value={tab}
          onChange={(_event, value: RepoTab) => dispatch(tabChosen(value))}
          aria-label="Refs"
          className={styles.tabs}
        >
          {tabs.map((t) => (
            <Tab
              key={t}
              value={t}
              id={`repo-tab-${t}`}
              aria-controls={`repo-panel-${t}`}
              label={
                <>
                  {tabLabels[t]} <span className={styles.n}>{counts[t]}</span>
                </>
              }
            />
          ))}
        </Tabs>
        <div role="tabpanel" id={`repo-panel-${tab}`} aria-labelledby={`repo-tab-${tab}`} className={styles.panel}>
          <SearchField
            label={`Filter ${tabLabels[tab].toLowerCase()}`}
            value={filter}
            onChange={setFilter}
            resultCount={filter.trim() === "" ? undefined : shownCount}
          />
          {tab === "workspaces" ? (
            <ul className={styles.workspaces} aria-label="Workspaces">
              {workspaces.length === 0 && <li className={styles.none}>No workspace has this repo.</li>}
              {shownWorkspaces.map((entry) => (
                <li key={entry.key}>
                  <EntryRow entry={entry} current={false} onClick={() => void dispatch(openInAgents(entry.key))} />
                </li>
              ))}
            </ul>
          ) : (
            <RefsTable
              repoId={repo.id}
              kind={tab === "branches" ? "branch" : "tag"}
              refs={shownRefs}
              defaultBranch={repo.defaultBranch}
              entries={entries}
              empty={refsState?.listing == null ? undefined : emptyText}
            />
          )}
        </div>
      </div>
      <RemoveRepoDialog repo={repo} workspaces={workspaces} open={confirming} onClose={() => setConfirming(false)} />
    </section>
  );
};

/** The selected repo's detail, or the section's empty and error states. */
export const ReposPane = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const repo = useAppSelector((s) => s.repos.repos.find((r) => r.id === s.repos.selectedId));
  const loaded = useAppSelector((s) => s.repos.loaded);
  const repoCount = useAppSelector((s) => s.repos.repos.length);
  const error = useAppSelector((s) => s.repos.error);
  if (repo !== undefined) {
    return <RepoDetail key={repo.id} repo={repo} />;
  }
  if (error !== null) {
    return (
      <div className={styles.empty}>
        <ErrorState
          title="Couldn't read the repo cache."
          detail={error.message}
        >
          {error.code === "ws_missing" ? "Install ws (make build in this repo) and put it on your PATH." : undefined}
        </ErrorState>
      </div>
    );
  }
  if (loaded && repoCount === 0) {
    return (
      <div className={styles.empty}>
        <EmptyState
          title="Cache a repo to start"
          action={
            <Button variant="contained" onClick={() => dispatch(addOpened())}>
              Add repo…
            </Button>
          }
        >
          Repos you use in workspaces are cached here so new workspaces start fast. Add one to get started.
        </EmptyState>
      </div>
    );
  }
  return <div className={styles.empty}>{loaded ? <p className={styles.muted}>Select a repo to see its branches.</p> : null}</div>;
};
