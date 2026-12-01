import { Button } from "@mui/material";
import type { JSX } from "react";
import type { WikiOutgoingLink, WikiPage } from "../../api";
import { age } from "../../format";
import { useAppDispatch } from "../../store";
import { WikiMarkdown } from "./WikiMarkdown";
import { wikiModeChosen } from "./wikiSlice";
import styles from "./WikiPageView.module.css";

export interface WikiPageViewProps {
  readonly page: WikiPage;
  readonly outgoing: readonly WikiOutgoingLink[];
}

/** A page's header (title, scope, path, tags, updated, stale) and its Markdown body. */
export const WikiPageView = ({ page, outgoing }: WikiPageViewProps): JSX.Element => {
  const dispatch = useAppDispatch();
  return (
    <article className={styles.root} aria-label={page.title}>
      <header className={styles.header}>
        <h1 className={styles.title}>{page.title}</h1>
        <div className={styles.meta}>
          <span className={styles.scope}>{page.scope}</span>
          <span className={styles.path}>{page.path}</span>
          <span>{`Updated ${age(page.updated_at)}`}</span>
          {page.stale && <span className={styles.stale}>stale</span>}
        </div>
        {page.tags.length > 0 && (
          <ul className={styles.tags} aria-label="Tags">
            {page.tags.map((tag) => (
              <li key={tag} className={styles.tag}>
                {tag}
              </li>
            ))}
          </ul>
        )}
        <div className={styles.actions}>
          <Button size="small" className={styles.action} onClick={() => dispatch(wikiModeChosen("edit"))}>
            Edit
          </Button>
          <Button size="small" className={styles.action} onClick={() => dispatch(wikiModeChosen("graph"))}>
            Graph
          </Button>
        </div>
      </header>
      <WikiMarkdown source={page.body ?? ""} outgoing={outgoing} />
    </article>
  );
};
