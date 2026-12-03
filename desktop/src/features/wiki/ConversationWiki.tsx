import { Tooltip, useMediaQuery } from "@mui/material";
import { useEffect, useState, type JSX } from "react";
import type { WikiConversationPage } from "../../api";
import { PHONE_QUERY } from "../../styles/breakpoints";
import { ChipButton } from "../../ui/ChipButton";
import { WikiIcon } from "../../ui/icons";
import { useAppDispatch, useAppSelector } from "../../store";
import { loadConversationPages, wikiLinkOpened } from "./wikiSlice";
import styles from "./ConversationWiki.module.css";

/** How often the wiki pages a conversation read or cited are read again while its view is shown. */
export const wikiConversationsInterval = 15000;

/** How many chips show before "+n more", on a wide screen and on a phone. */
export const stripChips = 8;
export const phoneStripChips = 2;

const noPages: readonly WikiConversationPage[] = [];

/**
 * "Wiki pages in this conversation": the pages a workspace read or cited,
 * read with `wiki_conversations` when the view opens and every 15 s. Hidden
 * when there are none; a failed read keeps the last list.
 */
export const ConversationWiki = ({ workspaceId }: { readonly workspaceId: string }): JSX.Element | null => {
  const dispatch = useAppDispatch();
  const phone = useMediaQuery(PHONE_QUERY);
  const pages = useAppSelector((s) => s.wiki.conversationPages[workspaceId] ?? noPages);
  const [expanded, setExpanded] = useState(false);
  useEffect(() => {
    const read = (): void => {
      void dispatch(loadConversationPages(workspaceId));
    };
    read();
    const timer = window.setInterval(read, wikiConversationsInterval);
    return () => window.clearInterval(timer);
  }, [dispatch, workspaceId]);
  if (pages.length === 0) {
    return null;
  }
  const limit = phone ? phoneStripChips : stripChips;
  const shown = expanded ? pages : pages.slice(0, limit);
  const more = pages.length - shown.length;
  return (
    <nav className={styles.strip} aria-label="Wiki pages in this conversation">
      <span className={styles.label}>Wiki pages in this conversation</span>
      {shown.map((item) => (
        <Tooltip key={item.page.id} title={item.actions.join(", ")} describeChild>
          <span className={styles.chipWrap}>
            <ChipButton
              icon={<WikiIcon />}
              onClick={() => dispatch(wikiLinkOpened({ id: item.page.id, workspaceId }))}
            >
              {item.page.title}
            </ChipButton>
          </span>
        </Tooltip>
      ))}
      {more > 0 && <ChipButton onClick={() => setExpanded(true)}>{`+${more} more`}</ChipButton>}
    </nav>
  );
};
