import { Button } from "@mui/material";
import { useEffect, type JSX } from "react";
import type { WikiConversation } from "../../api";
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

/** The phone's mode switcher: the four views, so the user can move between them without going Back. */
const ModeSwitcher = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const mode = useAppSelector((s) => s.wiki.mode);
  return (
    <nav className={styles.switcher} aria-label="Wiki views">
      {wikiModeViews.map((view) => (
        <Button
          key={view.mode}
          size="small"
          className={styles.modeButton}
          aria-pressed={view.mode === mode}
          onClick={() => dispatch(wikiModeChosen(view.mode))}
        >
          {view.label}
        </Button>
      ))}
    </nav>
  );
};

/** The detail area: a page in read mode, the editor in edit and new modes, and the search, graph and check views. */
export const WikiPane = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const mode = useAppSelector((s) => s.wiki.mode);
  const selected = useAppSelector((s) => s.wiki.selected);
  const page = useAppSelector((s) => (selected === null ? undefined : s.wiki.pages[selected]));
  const links = useAppSelector((s) => (selected === null ? undefined : s.wiki.links[selected]));
  const conversations = useAppSelector((s) => (selected === null ? undefined : s.wiki.conversations[selected])) ?? noConversations;
  const error = useAppSelector((s) => s.wiki.error);
  const showsPage = mode === "read" || mode === "edit";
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
      return error === null ? <div className={styles.empty}>Loading...</div> : <div className={styles.empty} role="alert">{error.message}</div>;
    }
    if (mode === "edit") {
      return <WikiEditor page={page} />;
    }
    return <WikiPageView page={page} outgoing={links.outgoing} backlinks={links.backlinks} conversations={conversations} />;
  };
  return (
    <div className={styles.pane}>
      {modeViewNames.has(mode) && <ModeSwitcher />}
      {renderView()}
    </div>
  );
};
