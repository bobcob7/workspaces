import { Button } from "@mui/material";
import { useId, type JSX } from "react";
import type { WikiConversation } from "../../api";
import { DisabledReason } from "../../ui/DisabledReason";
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
  const baseId = useId();
  if (conversations.length === 0) {
    return null;
  }
  return (
    <section className={styles.root} aria-label="Conversations">
      <h2 className={styles.heading}>Conversations</h2>
      <ul className={styles.list}>
        {conversations.map((conversation, index) => {
          const entry = entries.find((item) => item.workspaceId === conversation.workspace);
          const reasonId = `${baseId}-open-${index}`;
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
                aria-describedby={entry === undefined ? reasonId : undefined}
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
              {entry === undefined && (
                <div className={styles.reasonRow}>
                  <DisabledReason id={reasonId}>This agent isn&apos;t listed in the Agents section, so it can&apos;t be opened here.</DisabledReason>
                </div>
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
};
