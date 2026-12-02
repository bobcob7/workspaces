import { Tab, Tabs, useMediaQuery } from "@mui/material";
import { useEffect, type JSX } from "react";
import type { WikiConversation } from "../../api";
import { Banner } from "../../ui/Banner";
import { ErrorState } from "../../ui/ErrorState";
import { PaneHeader } from "../../ui/PaneHeader";
import { Spinner } from "../../ui/Spinner";
import { PHONE_QUERY } from "../../styles/breakpoints";
import { useAppDispatch, useAppSelector } from "../../store";
import { WikiCheck } from "./WikiCheck";
import { WikiEditor } from "./WikiEditor";
import { WikiGraph } from "./WikiGraph";
import { WikiPageView } from "./WikiPageView";
import { WikiSearch } from "./WikiSearch";
import { openPage, wikiModeChosen } from "./wikiSlice";
import { wikiModeViews, type WikiMode } from "./wikiTypes";
import styles from "./WikiPane.module.css";

const noConversations: readonly WikiConversation[] = [];
const modeViewNames: ReadonlySet<WikiMode> = new Set(wikiModeViews.map((view) => view.mode));

/** The phone's tabs between the four views, so the user moves between them without going Back. */
const ModeTabs = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const mode = useAppSelector((s) => s.wiki.mode);
  return (
    <Tabs
      className={styles.tabs}
      value={mode}
      variant="fullWidth"
      aria-label="Wiki views"
      onChange={(_event, value: WikiMode) => dispatch(wikiModeChosen(value))}
    >
      {wikiModeViews.map((view) => (
        <Tab key={view.mode} value={view.mode} label={view.label} />
      ))}
    </Tabs>
  );
};

/** The detail area: a page in read mode, the editor in edit and new modes, and the search, graph and check views. */
export const WikiPane = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const phone = useMediaQuery(PHONE_QUERY);
  const mode = useAppSelector((s) => s.wiki.mode);
  const selected = useAppSelector((s) => s.wiki.selected);
  const page = useAppSelector((s) => (selected === null ? undefined : s.wiki.pages[selected]));
  const links = useAppSelector((s) => (selected === null ? undefined : s.wiki.links[selected]));
  const conversations = useAppSelector((s) => (selected === null ? undefined : s.wiki.conversations[selected])) ?? noConversations;
  const error = useAppSelector((s) => s.wiki.error);
  const warnings = useAppSelector((s) => s.wiki.warnings);
  const showsPage = mode === "read" || mode === "edit";
  // A page in read mode brings its own PaneHeader (WikiPageView); every other state needs one here, so Back shows on phone.
  const ownsHeader = mode === "read" && selected !== null && page !== undefined && links !== undefined;
  const headerTitle = wikiModeViews.find((view) => view.mode === mode)?.label ?? page?.title ?? "Wiki";
  useEffect(() => {
    if (showsPage && selected !== null && page === undefined) {
      void dispatch(openPage(selected));
    }
  }, [dispatch, showsPage, selected, page]);
  const renderView = (): JSX.Element | null => {
    if (mode === "new") {
      return <WikiEditor page={null} />;
    }
    if (mode === "graph") {
      return <WikiGraph />;
    }
    if (mode === "check") {
      return <WikiCheck />;
    }
    if (mode === "search") {
      return <WikiSearch />;
    }
    if (!showsPage) {
      return null;
    }
    if (selected === null) {
      return <div className={styles.empty}>Select a page.</div>;
    }
    if (page === undefined || links === undefined) {
      return error === null ? (
        <div className={styles.loading}>
          <Spinner label="Loading page" />
        </div>
      ) : (
        <div className={styles.empty}>
          <ErrorState title="Couldn't load the page" detail={error.message} onRetry={() => void dispatch(openPage(selected))} />
        </div>
      );
    }
    if (mode === "edit") {
      return <WikiEditor page={page} />;
    }
    return <WikiPageView page={page} outgoing={links.outgoing} backlinks={links.backlinks} conversations={conversations} />;
  };
  return (
    <div className={styles.pane}>
      {warnings.map((warning) => (
        <Banner key={warning} severity="warning">
          {warning}
        </Banner>
      ))}
      {!ownsHeader && <PaneHeader title={headerTitle} actions={[]} />}
      {phone && modeViewNames.has(mode) && <ModeTabs />}
      {renderView()}
    </div>
  );
};
