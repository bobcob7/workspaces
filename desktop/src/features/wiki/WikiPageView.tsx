import { useState, type JSX } from "react";
import type { WikiBacklink, WikiConversation, WikiOutgoingLink, WikiPage } from "../../api";
import type { MenuItemSpec } from "../../ui/OverflowMenu";
import { PaneHeader, type PaneAction } from "../../ui/PaneHeader";
import { age } from "../../format";
import { useAppDispatch } from "../../store";
import { BacklinksPanel } from "./BacklinksPanel";
import { DeletePageDialog } from "./DeletePageDialog";
import { MovePageDialog } from "./MovePageDialog";
import { WikiConversations } from "./WikiConversations";
import { WikiMarkdown } from "./WikiMarkdown";
import { wikiModeChosen, wikiPageGraphChosen } from "./wikiSlice";
import styles from "./WikiPageView.module.css";

export interface WikiPageViewProps {
  readonly page: WikiPage;
  readonly outgoing: readonly WikiOutgoingLink[];
  readonly backlinks: readonly WikiBacklink[];
  readonly conversations?: readonly WikiConversation[];
}

/** A page's header (title, scope, path, tags, updated, stale), its Markdown body, backlinks and conversations. */
export const WikiPageView = ({ page, outgoing, backlinks, conversations = [] }: WikiPageViewProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const [dialog, setDialog] = useState<"move" | "delete" | null>(null);
  const actions: readonly PaneAction[] = [
    { id: "edit", label: "Edit", onSelect: () => dispatch(wikiModeChosen("edit")) },
    { id: "graph", label: "Graph", onSelect: () => dispatch(wikiPageGraphChosen(page.id)) },
  ];
  const overflow: readonly MenuItemSpec[] = [
    { label: "Move…", onSelect: () => setDialog("move") },
    { divider: true },
    { label: "Delete…", danger: true, onSelect: () => setDialog("delete") },
  ];
  return (
    <article className={styles.root} aria-label={page.title}>
      <PaneHeader
        title={page.title}
        actions={actions}
        overflow={overflow}
        tags={
          <div className={styles.header}>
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
          </div>
        }
      />
      {dialog === "move" && <MovePageDialog page={page} onClose={() => setDialog(null)} />}
      <WikiMarkdown source={page.body ?? ""} outgoing={outgoing} />
      <BacklinksPanel backlinks={backlinks} outgoing={outgoing} />
      <WikiConversations conversations={conversations} />
      {dialog === "delete" && <DeletePageDialog page={page} onClose={() => setDialog(null)} />}
    </article>
  );
};
