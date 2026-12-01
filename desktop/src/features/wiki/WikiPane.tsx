import { useEffect, type JSX } from "react";
import { useAppDispatch, useAppSelector } from "../../store";
import { WikiCheck } from "./WikiCheck";
import { WikiEditor } from "./WikiEditor";
import { WikiGraph } from "./WikiGraph";
import { WikiPageView } from "./WikiPageView";
import { openPage } from "./wikiSlice";
import styles from "./WikiPane.module.css";

/** The detail area: a page in read mode, the editor in edit and new modes, and the graph and check views. */
export const WikiPane = (): JSX.Element | null => {
  const dispatch = useAppDispatch();
  const mode = useAppSelector((s) => s.wiki.mode);
  const selected = useAppSelector((s) => s.wiki.selected);
  const page = useAppSelector((s) => (selected === null ? undefined : s.wiki.pages[selected]));
  const links = useAppSelector((s) => (selected === null ? undefined : s.wiki.links[selected]));
  const error = useAppSelector((s) => s.wiki.error);
  const showsPage = mode === "read" || mode === "edit";
  useEffect(() => {
    if (showsPage && selected !== null && page === undefined) {
      void dispatch(openPage(selected));
    }
  }, [dispatch, showsPage, selected, page]);
  if (mode === "new") {
    return <WikiEditor page={null} />;
  }
  if (mode === "graph") {
    return <WikiGraph />;
  }
  if (mode === "check") {
    return <WikiCheck />;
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
  return <WikiPageView page={page} outgoing={links.outgoing} backlinks={links.backlinks} />;
};
