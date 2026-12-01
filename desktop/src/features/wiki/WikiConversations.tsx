import { Button } from "@mui/material";
import type { JSX } from "react";
import type { WikiConversation } from "../../api";
import { sectionChosen, selected } from "../ui/uiSlice";
import { useAppDispatch, useAppSelector } from "../../store";
import styles from "./WikiConversations.module.css";

export interface WikiConversationsProps {
  readonly conversations: readonly WikiConversation[];
}

/** The conversations that read or cited the page, each opening its agent in the Agents section. */
export const WikiConversations = ({ conversations }: WikiConversationsProps): JSX.Element | null => {
  const dispatch = useAppDispatch();
  const entries = useAppSelector((s) => s.agents.entries);
  if (conversations.length === 0) {
    return null;
  }
  return (
    <section className={styles.root} aria-label="Conversations">
      <h2 className={styles.heading}>Conversations</h2>
      <ul className={styles.list}>
        {conversations.map((conversation) => {
          const entry = entries.find((item) => item.workspaceId === conversation.workspace);
          return (
            <li key={conversation.workspace} className={styles.item}>
              <span className={styles.name}>{conversation.name}</span>
              <span className={styles.meta}>
                {conversation.actions.join(", ")}
                {conversation.removed ? ", removed" : ""}
              </span>
              <Button
                size="small"
                className={styles.action}
                disabled={entry === undefined}
                title={entry === undefined ? "This workspace isn't listed in the Agents section" : undefined}
                onClick={() => {
                  if (entry === undefined) {
                    return;
                  }
                  dispatch(sectionChosen("agents"));
                  dispatch(selected(entry.key));
                }}
              >
                Open
              </Button>
            </li>
          );
        })}
      </ul>
    </section>
  );
};
