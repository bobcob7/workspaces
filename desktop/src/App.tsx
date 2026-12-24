import { useMediaQuery } from "@mui/material";
import { useEffect, type JSX, type MouseEvent } from "react";
import { AgentsActions } from "./features/agents/AgentsActions";
import { AgentsMain } from "./features/agents/AgentsMain";
import { fetchEntries } from "./features/agents/agentsSlice";
import { Sidebar } from "./features/agents/Sidebar";
import { needsAttention } from "./features/agents/status";
import { NewAgentDialog } from "./features/create/NewAgentDialog";
import { NewShellDialog } from "./features/create/NewShellDialog";
import { useEnvironmentsPolling } from "./features/environments/useEnvironmentsPolling";
import { BottomNav } from "./features/rail/BottomNav";
import { Rail } from "./features/rail/Rail";
import { ReposActions } from "./features/repos/ReposActions";
import { ReposList } from "./features/repos/ReposList";
import { ReposPane } from "./features/repos/ReposPane";
import { CommentDialog } from "./features/reviews/CommentDialog";
import { FixDialog } from "./features/reviews/FixDialog";
import { ArtifactsActions } from "./features/artifacts/ArtifactsActions";
import { ArtifactsList } from "./features/artifacts/ArtifactsList";
import { ArtifactsPane } from "./features/artifacts/ArtifactsPane";
import { InboxList } from "./features/inbox/InboxList";
import { InboxPane } from "./features/inbox/InboxPane";
import { LoopsActions } from "./features/loops/LoopsActions";
import { LoopsList } from "./features/loops/LoopsList";
import { LoopsPane } from "./features/loops/LoopsPane";
import { ReviewsActions } from "./features/reviews/ReviewsActions";
import { ReviewsList } from "./features/reviews/ReviewsList";
import { ReviewsPane } from "./features/reviews/ReviewsPane";
import { fetchReviews } from "./features/reviews/reviewsSlice";
import { AddPullRequestDialog } from "./features/reviews/AddPullRequestDialog";
import { AskDialog } from "./features/reviews/AskDialog";
import { StartReviewDialog } from "./features/reviews/StartReviewDialog";
import { WatchedReposDialog } from "./features/reviews/WatchedReposDialog";
import { SettingsList } from "./features/settings/SettingsList";
import { SettingsPane } from "./features/settings/SettingsPane";
import { fetchSettings } from "./features/settings/settingsSlice";
import { StatsBar } from "./features/stats/StatsBar";
import { StatsList } from "./features/stats/StatsList";
import { StatsPane } from "./features/stats/StatsPane";
import { WikiActions } from "./features/wiki/WikiActions";
import { WikiList } from "./features/wiki/WikiList";
import { WikiPane } from "./features/wiki/WikiPane";
import { followTray } from "./features/ui/tray";
import { SidebarToggle } from "./features/ui/SidebarToggle";
import { sidebarToggled, type Section } from "./features/ui/uiSlice";
import { Banner } from "./ui/Banner";
import { SplitPane } from "./ui/SplitPane";
import { ShortcutsPanel } from "./ui/ShortcutsPanel";
import { PaneBackProvider } from "./features/ui/PaneBackProvider";
import { ToastHostContainer } from "./features/ui/ToastHostContainer";
import { PHONE_QUERY, WIDE_QUERY } from "./styles/breakpoints";
import { useAppDispatch, useAppSelector } from "./store";
import styles from "./App.module.css";

/**
 * How often the list is refreshed. Each refresh runs ws list and claude
 * agents, then reads the Reviews view joined with that listing.
 */
export const pollInterval = 4000;

/** Each section's top-bar actions, list, and detail pane (ADR 0031). */
interface SectionView {
  readonly actions: () => JSX.Element | null;
  readonly list: () => JSX.Element;
  readonly pane: () => JSX.Element | null;
}

const agentsView: SectionView = { actions: AgentsActions, list: Sidebar, pane: AgentsMain };

const sectionViews: Readonly<Partial<Record<Section, SectionView>>> = {
  inbox: { actions: () => null, list: InboxList, pane: InboxPane },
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

/** One warning banner per warning message, not one joined line. */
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
      case "inbox":
      case "reviews":
      case "settings":
        return noWarnings;
    }
  });
  if (warnings.length === 0) {
    return null;
  }
  return (
    <div className={styles.warnings}>
      {warnings.map((warning, index) => (
        <Banner key={`${index}-${warning}`} severity="warning">
          {warning}
        </Banner>
      ))}
    </div>
  );
};

export const App = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const section = useAppSelector((s) => s.ui.section);
  const attention = useAppSelector((s) => s.agents.entries.filter(needsAttention).length);
  const narrowPane = useAppSelector((s) => s.ui.narrowPane);
  const sidebarCollapsed = useAppSelector((s) => s.ui.sidebarCollapsed);
  const phone = useMediaQuery(PHONE_QUERY);
  const wide = useMediaQuery(WIDE_QUERY);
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
  const skipToMain = (event: MouseEvent<HTMLAnchorElement>): void => {
    event.preventDefault();
    document.getElementById("main")?.focus();
  };
  return (
    <PaneBackProvider>
      <div className={styles.root} data-narrow-pane={narrowPane}>
        <a href="#main" className={styles.skip} onClick={skipToMain}>
          Skip to content
        </a>
        <header className={styles.topBar}>
          <SidebarToggle />
          <span className={styles.brand}>Workspaces</span>
          {attention > 0 && (
            <span className={styles.badge}>
              {attention} <span className={styles.badgeWord}>need input</span>
            </span>
          )}
          <span className={styles.spacer} />
          <view.actions />
        </header>
        {!phone && <Warnings section={section} />}
        <div className={styles.body} data-narrow-pane={narrowPane}>
          <Rail />
          <div className={styles.area}>
            <SplitPane
              id="listWidth"
              orientation="vertical"
              defaultSize={wide ? 300 : 260}
              min={220}
              max={520}
              secondaryMin={360}
              label="Resize list"
              primaryId="app-list"
              collapsible
              collapsed={sidebarCollapsed}
              onCollapsedChange={() => dispatch(sidebarToggled())}
              disabled={phone}
              primary={
                <aside className={styles.sidebar}>
                  <view.list />
                </aside>
              }
              secondary={
                <main id="main" tabIndex={-1} className={styles.main}>
                  {phone && <Warnings section={section} />}
                  <view.pane />
                </main>
              }
            />
          </div>
        </div>
        <StatsBar />
        <BottomNav />
        <ShortcutsPanel />
        <NewAgentDialog />
        <NewShellDialog />
        <WatchedReposDialog />
        <StartReviewDialog />
        <AddPullRequestDialog />
        <AskDialog />
        <CommentDialog />
        <FixDialog />
        <ToastHostContainer />
      </div>
    </PaneBackProvider>
  );
};
