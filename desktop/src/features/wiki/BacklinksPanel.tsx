import { Button } from "@mui/material";
import type { JSX } from "react";
import type { WikiBacklink, WikiOutgoingLink } from "../../api";
import { useAppDispatch } from "../../store";
import { wikiLinkOpened } from "./wikiSlice";
import styles from "./BacklinksPanel.module.css";

export interface BacklinksPanelProps {
  readonly backlinks: readonly WikiBacklink[];
  readonly outgoing: readonly WikiOutgoingLink[];
}

interface ScopeGroup {
  readonly scope: string;
  readonly links: readonly WikiBacklink[];
}

const groupByScope = (backlinks: readonly WikiBacklink[]): readonly ScopeGroup[] => {
  const scopes = [...new Set(backlinks.map((backlink) => backlink.page.scope))];
  return scopes.map((scope) => ({ scope, links: backlinks.filter((backlink) => backlink.page.scope === scope) }));
};

/** Pages that link to this page, grouped by scope, and this page's broken outgoing links. */
export const BacklinksPanel = ({ backlinks, outgoing }: BacklinksPanelProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const groups = groupByScope(backlinks);
  const broken = outgoing.filter((link) => link.status === "broken");
  return (
    <section className={styles.root} aria-label="Backlinks">
      <h2 className={styles.heading}>Backlinks</h2>
      {groups.length === 0 && <p className={styles.empty}>No pages link here.</p>}
      {groups.map((group) => (
        <div key={group.scope} role="group" aria-label={group.scope} className={styles.group}>
          <h3 className={styles.scope}>{group.scope}</h3>
          <ul className={styles.list}>
            {group.links.map((link, index) => (
              <li key={`${link.page.id}-${link.line}-${index}`} className={styles.item}>
                <Button size="small" className={styles.action} onClick={() => dispatch(wikiLinkOpened({ id: link.page.id }))}>
                  {link.page.title}
                </Button>
                <span className={styles.text}>{link.text}</span>
                <span className={styles.line}>{`line ${link.line}`}</span>
              </li>
            ))}
          </ul>
        </div>
      ))}
      {broken.length > 0 && (
        <section className={styles.broken} aria-label="Broken links">
          <h3 className={styles.scope}>Broken links</h3>
          <ul className={styles.list}>
            {broken.map((link, index) => (
              <li key={`${link.text}-${link.line}-${index}`} className={styles.item}>
                <span className={styles.text}>{link.text}</span>
                <span className={styles.line}>{`line ${link.line}`}</span>
              </li>
            ))}
          </ul>
        </section>
      )}
    </section>
  );
};
