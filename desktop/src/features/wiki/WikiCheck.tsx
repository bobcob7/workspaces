import { Button } from "@mui/material";
import { useEffect, type JSX } from "react";
import type { WikiCheckIssue, WikiPageSummary } from "../../api";
import { useAppDispatch, useAppSelector } from "../../store";
import { loadCheck, wikiLinkOpened } from "./wikiSlice";
import styles from "./WikiCheck.module.css";

const IssueRow = ({ issue }: { readonly issue: WikiCheckIssue }): JSX.Element => {
  const dispatch = useAppDispatch();
  return (
    <li className={styles.item}>
      <Button size="small" className={styles.action} onClick={() => dispatch(wikiLinkOpened({ id: issue.page.id }))}>
        {issue.page.title}
      </Button>
      <span className={styles.text}>{issue.text}</span>
      <span className={styles.meta}>{`line ${issue.line}, ${issue.reason}`}</span>
    </li>
  );
};

const PageRow = ({ page }: { readonly page: WikiPageSummary }): JSX.Element => {
  const dispatch = useAppDispatch();
  return (
    <li className={styles.item}>
      <Button size="small" className={styles.action} onClick={() => dispatch(wikiLinkOpened({ id: page.id }))}>
        {page.title}
      </Button>
      <span className={styles.meta}>{page.path}</span>
    </li>
  );
};

/** The wiki's check: broken links and orphan pages, each opening its page. */
export const WikiCheck = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const check = useAppSelector((s) => s.wiki.check);
  const error = useAppSelector((s) => s.wiki.error);
  useEffect(() => {
    void dispatch(loadCheck());
  }, [dispatch]);
  if (check === null) {
    return error === null ? <div className={styles.empty}>Checking...</div> : <div className={styles.empty} role="alert">{error.message}</div>;
  }
  return (
    <section className={styles.root} aria-label="Check">
      <h2 className={styles.heading}>Broken links</h2>
      {check.broken.length === 0 && <p className={styles.empty}>No broken links.</p>}
      <ul className={styles.list}>
        {check.broken.map((issue, index) => (
          <IssueRow key={`${issue.page.id}-${issue.line}-${index}`} issue={issue} />
        ))}
      </ul>
      <h2 className={styles.heading}>Orphans</h2>
      {check.orphans.length === 0 && <p className={styles.empty}>No orphan pages.</p>}
      <ul className={styles.list}>
        {check.orphans.map((page) => (
          <PageRow key={page.id} page={page} />
        ))}
      </ul>
    </section>
  );
};
