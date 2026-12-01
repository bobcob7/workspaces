import { Button } from "@mui/material";
import { useState, type JSX } from "react";
import type { WikiBacklink, WikiConversation, WikiOutgoingLink, WikiPage } from "../../api";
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
          <Button size="small" className={styles.action} onClick={() => dispatch(wikiPageGraphChosen(page.id))}>
            Graph
          </Button>
          <Button size="small" className={styles.action} onClick={() => setDialog("move")}>
            Move
          </Button>
          <Button size="small" className={styles.action} onClick={() => setDialog("delete")}>
            Delete
          </Button>
        </div>
      </header>
      <WikiMarkdown source={page.body ?? ""} outgoing={outgoing} />
      <BacklinksPanel backlinks={backlinks} outgoing={outgoing} />
      <WikiConversations conversations={conversations} />
      {dialog === "move" && <MovePageDialog page={page} onClose={() => setDialog(null)} />}
      {dialog === "delete" && <DeletePageDialog page={page} onClose={() => setDialog(null)} />}
    </article>
  );
};
