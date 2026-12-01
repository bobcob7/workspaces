import { Alert, Button, Snackbar, SvgIcon } from "@mui/material";
import { useEffect, type JSX } from "react";
import { api } from "./api";
import { AgentsActions } from "./features/agents/AgentsActions";
import { EntryPane } from "./features/agents/EntryPane";
import { fetchEntries } from "./features/agents/agentsSlice";
import { Sidebar } from "./features/agents/Sidebar";
import { needsAttention } from "./features/agents/status";
import { NewAgentDialog } from "./features/create/NewAgentDialog";
import { NewShellDialog } from "./features/create/NewShellDialog";
import { useEnvironmentsPolling } from "./features/environments/useEnvironmentsPolling";
import { Rail } from "./features/rail/Rail";
import { AddRepoDialog } from "./features/repos/AddRepoDialog";
import { ReposActions } from "./features/repos/ReposActions";
import { ReposList } from "./features/repos/ReposList";
import { ReposPane } from "./features/repos/ReposPane";
import { CommentDialog } from "./features/reviews/CommentDialog";
import { FixDialog } from "./features/reviews/FixDialog";
import { ArtifactsActions } from "./features/artifacts/ArtifactsActions";
import { ArtifactsList } from "./features/artifacts/ArtifactsList";
import { ArtifactsPane } from "./features/artifacts/ArtifactsPane";
import { LoopsActions } from "./features/loops/LoopsActions";
import { LoopsList } from "./features/loops/LoopsList";
import { LoopsPane } from "./features/loops/LoopsPane";
import { ReviewsActions } from "./features/reviews/ReviewsActions";
import { ReviewsList } from "./features/reviews/ReviewsList";
import { ReviewsPane } from "./features/reviews/ReviewsPane";
import { fetchReviews } from "./features/reviews/reviewsSlice";
import { StartReviewDialog } from "./features/reviews/StartReviewDialog";
import { WatchedReposDialog } from "./features/reviews/WatchedReposDialog";
import { SettingsList } from "./features/settings/SettingsList";
import { SettingsPane } from "./features/settings/SettingsPane";
import { fetchSettings } from "./features/settings/settingsSlice";
import { StatsBar } from "./features/stats/StatsBar";
import { StatsList } from "./features/stats/StatsList";
import { StatsPane } from "./features/stats/StatsPane";
import { TerminalView } from "./features/terminals/TerminalView";
import { WikiActions } from "./features/wiki/WikiActions";
import { WikiList } from "./features/wiki/WikiList";
import { WikiPane } from "./features/wiki/WikiPane";
import { closeTerminal } from "./features/terminals/terminalsSlice";
import { followTray } from "./features/ui/tray";
import { SidebarToggle } from "./features/ui/SidebarToggle";
import { narrowBack, noticeDismissed, sectionChosen, selected, type NoticeAction, type Section } from "./features/ui/uiSlice";
import { useAppDispatch, useAppSelector } from "./store";
import styles from "./App.module.css";

const ArrowBackIcon = (): JSX.Element => (
  <SvgIcon fontSize="small">
    <path d="M20 11H7.83l5.59-5.59L12 4l-8 8 8 8 1.41-1.41L7.83 13H20v-2z" />
  </SvgIcon>
);

/**
 * How often the list is refreshed. Each refresh runs ws list and claude
 * agents, then reads the Reviews view joined with that listing.
 */
export const pollInterval = 4000;

/**
 * A shell terminal with no workspace in the list: one ws list doesn't show
 * yet, or whose workspace went when the shell exited. selectedKey is the
 * terminal's key or, once linked, its workspace's id.
 */
const OrphanShell = ({ selectedKey }: { readonly selectedKey: string }): JSX.Element => {
  const dispatch = useAppDispatch();
  const terminal = useAppSelector((s) =>
    s.terminals.items.find((t) => t.key === selectedKey || (t.spec.kind === "shell" && t.workspaceId === selectedKey)),
  );
  if (terminal === undefined) {
    return <div className={styles.empty}>Select a workspace.</div>;
  }
  return (
    <section className={styles.orphan} aria-label={terminal.title}>
      <header className={styles.orphanHeader}>
        <h1>{terminal.title}</h1>
        <span className={styles.muted}>{terminal.state === "exited" ? "shell exited; workspace removed" : "shell"}</span>
        <span className={styles.spacer} />
        {terminal.state === "exited" && (
          <Button
            size="small"
            onClick={() => {
              void dispatch(closeTerminal(terminal.key));
              dispatch(selected(null));
            }}
          >
            Close
          </Button>
        )}
      </header>
      <TerminalView terminalKey={terminal.key} generation={terminal.generation} />
    </section>
  );
};

const Main = (): JSX.Element => {
  const selectedKey = useAppSelector((s) => s.ui.selectedKey);
  const entry = useAppSelector((s) => s.agents.entries.find((e) => e.key === selectedKey));
  const error = useAppSelector((s) => s.agents.error);
  if (entry !== undefined) {
    return <EntryPane key={entry.key} entry={entry} />;
  }
  if (selectedKey !== null) {
    return <OrphanShell selectedKey={selectedKey} />;
  }
  if (error !== null) {
    return (
      <div className={styles.empty}>
        <Alert severity="error">
          {error.message}
          {error.code === "ws_missing" && <div>Install ws (make build in this repo) and put it on your PATH.</div>}
        </Alert>
      </div>
    );
  }
  return <div className={styles.empty}>Select a workspace, or start a new agent.</div>;
};

interface SectionView {
  readonly actions: () => JSX.Element | null;
  readonly list: () => JSX.Element;
  readonly pane: () => JSX.Element | null;
}

const agentsView: SectionView = { actions: AgentsActions, list: Sidebar, pane: Main };

/** Each section's top-bar actions, list, and detail pane (ADR 0031). */
const sectionViews: Readonly<Partial<Record<Section, SectionView>>> = {
  agents: agentsView,
  repos: { actions: ReposActions, list: ReposList, pane: ReposPane },
  reviews: { actions: ReviewsActions, list: ReviewsList, pane: ReviewsPane },
  loops: { actions: LoopsActions, list: LoopsList, pane: LoopsPane },
  artifacts: { actions: ArtifactsActions, list: ArtifactsList, pane: ArtifactsPane },
  wiki: { actions: WikiActions, list: WikiList, pane: WikiPane },
  stats: { actions: () => null, list: StatsList, pane: StatsPane },
  settings: { actions: () => null, list: SettingsList, pane: SettingsPane },
};

const noWarnings: readonly string[] = [];

const Warnings = ({ section }: { readonly section: Section }): JSX.Element | null => {
  const warnings = useAppSelector((s) => {
    switch (section) {
      case "agents":
        return s.agents.warnings;
      case "repos":
        return s.repos.warnings;
      case "loops":
        return s.loops.warnings;
      case "artifacts":
        return s.artifacts.warnings;
      case "wiki":
        return s.wiki.warnings;
      case "stats":
        return s.stats.results[s.stats.window].data?.warnings ?? noWarnings;
      case "reviews":
      case "settings":
        return noWarnings;
    }
  });
  if (warnings.length === 0) {
    return null;
  }
  return (
    <Alert severity="warning" className={styles.warnings}>
      {warnings.join(" · ")}
    </Alert>
  );
};

/** A notice's button, which opens its link or selects its agent. */
const NoticeButton = ({ action }: { readonly action: NoticeAction }): JSX.Element => {
  const dispatch = useAppDispatch();
  const run = (): void => {
    dispatch(noticeDismissed());
    if ("href" in action) {
      void api.openExternal(action.href).catch(() => undefined);
      return;
    }
    dispatch(sectionChosen("agents"));
    dispatch(selected(action.agent));
  };
  return (
    <Button color="inherit" size="small" onClick={run}>
      {action.label}
    </Button>
  );
};

export const App = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const section = useAppSelector((s) => s.ui.section);
  const attention = useAppSelector((s) => s.agents.entries.filter(needsAttention).length);
  const notice = useAppSelector((s) => s.ui.notice);
  const narrowPane = useAppSelector((s) => s.ui.narrowPane);
  const sidebarCollapsed = useAppSelector((s) => s.ui.sidebarCollapsed);
  const view = sectionViews[section] ?? agentsView;
  useEnvironmentsPolling();
  useEffect(() => {
    const poll = async (): Promise<void> => {
      await dispatch(fetchEntries());
      await dispatch(fetchReviews());
    };
    void poll();
    void dispatch(fetchSettings());
    const timer = window.setInterval(() => void poll(), pollInterval);
    return () => window.clearInterval(timer);
  }, [dispatch]);
  useEffect(() => {
    const stop = dispatch(followTray());
    return () => {
      void stop.then((unlisten) => unlisten());
    };
  }, [dispatch]);
  useEffect(() => {
    document.title = attention > 0 ? `Workspaces (${attention} need${attention === 1 ? "s" : ""} input)` : "Workspaces";
  }, [attention]);
  return (
    <div className={styles.root} data-narrow-pane={narrowPane}>
      <header className={styles.topBar}>
        <SidebarToggle />
        <span className={styles.brand}>Workspaces</span>
        {attention > 0 && <span className={styles.badge}>{attention} waiting for you</span>}
        <span className={styles.spacer} />
        <view.actions />
      </header>
      <Warnings section={section} />
      <div className={styles.body} data-narrow-pane={narrowPane}>
        <Rail />
        <aside className={styles.sidebar} data-section={section} data-collapsed={sidebarCollapsed}>
          <view.list />
        </aside>
        <main className={styles.main}>
          <div className={styles.backBar}>
            <Button size="small" startIcon={<ArrowBackIcon />} onClick={() => dispatch(narrowBack())}>
              Back
            </Button>
            {attention > 0 && <span className={styles.badge}>{attention} waiting</span>}
          </div>
          <view.pane />
        </main>
      </div>
      <StatsBar />
      <NewAgentDialog />
      <NewShellDialog />
      <AddRepoDialog />
      <WatchedReposDialog />
      <StartReviewDialog />
      <CommentDialog />
      <FixDialog />
      <Snackbar
        open={notice !== null}
        autoHideDuration={notice?.severity === "error" ? 8000 : 4000}
        onClose={() => dispatch(noticeDismissed())}
        anchorOrigin={{ vertical: "bottom", horizontal: "left" }}
      >
        <Alert
          severity={notice?.severity ?? "info"}
          onClose={() => dispatch(noticeDismissed())}
          variant="filled"
          action={notice?.action !== undefined ? <NoticeButton action={notice.action} /> : undefined}
        >
          {notice?.message}
        </Alert>
      </Snackbar>
    </div>
  );
};
