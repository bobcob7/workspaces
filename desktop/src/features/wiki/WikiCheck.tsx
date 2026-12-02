import { Button } from "@mui/material";
import { useEffect, type JSX } from "react";
import type { WikiCheckIssue, WikiPageSummary } from "../../api";
import { DataTable, type DataTableColumn } from "../../ui/DataTable";
import { ErrorState } from "../../ui/ErrorState";
import { Spinner } from "../../ui/Spinner";
import { useAppDispatch, useAppSelector } from "../../store";
import { loadCheck, wikiLinkOpened } from "./wikiSlice";
import styles from "./WikiCheck.module.css";

const openPageButton = (id: string, title: string, dispatch: ReturnType<typeof useAppDispatch>): JSX.Element => (
  <Button variant="text" size="small" className={styles.action} onClick={() => dispatch(wikiLinkOpened({ id }))}>
    {title}
  </Button>
);

/** The wiki's check: broken links and orphan pages, each as a table whose page name opens the page. */
export const WikiCheck = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const check = useAppSelector((s) => s.wiki.check);
  const error = useAppSelector((s) => s.wiki.error);
  useEffect(() => {
    void dispatch(loadCheck());
  }, [dispatch]);
  if (check === null) {
    return error === null ? (
      <div className={styles.loading}>
        <Spinner label="Checking the wiki" />
      </div>
    ) : (
      <div className={styles.empty}>
        <ErrorState title="Couldn't check the wiki" detail={error.message} onRetry={() => void dispatch(loadCheck())} />
      </div>
    );
  }
  const brokenColumns: readonly DataTableColumn<WikiCheckIssue>[] = [
    { key: "page", header: "Page", render: (issue) => openPageButton(issue.page.id, issue.page.title, dispatch) },
    { key: "problem", header: "Link", render: (issue) => <code className={styles.text}>{issue.text}</code> },
    { key: "line", header: "Line", numeric: true, render: (issue) => issue.line },
    { key: "reason", header: "Reason", render: (issue) => issue.reason },
  ];
  const orphanColumns: readonly DataTableColumn<WikiPageSummary>[] = [
    { key: "page", header: "Page", render: (page) => openPageButton(page.id, page.title, dispatch) },
    { key: "path", header: "Path", render: (page) => <span className={styles.meta}>{page.path}</span> },
  ];
  return (
    <section className={styles.root} aria-label="Check">
      <h2 className={styles.heading}>Broken links</h2>
      <DataTable
        label="Broken links"
        columns={brokenColumns}
        rows={check.broken}
        rowKey={(issue) => `${issue.page.id}-${issue.line}-${issue.text}`}
        empty={<p className={styles.empty}>No broken links.</p>}
      />
      <h2 className={styles.heading}>Orphans</h2>
      <DataTable
        label="Orphan pages"
        columns={orphanColumns}
        rows={check.orphans}
        rowKey={(page) => page.id}
        empty={<p className={styles.empty}>No orphan pages.</p>}
      />
    </section>
  );
};
