import type { JSX } from "react";
import { Button } from "@mui/material";
import type { FeedItem } from "../../api";
import { plainText } from "./agentText";
import { ItemCard } from "./MessageCard";
import { hasTerminal, useOpenSession } from "./openSession";
import styles from "./Inbox.module.css";

/** A folder ws couldn't trust: Claude asks about it in the agent's terminal. */
export const UntrustedCard = ({ item }: { readonly item: FeedItem }): JSX.Element => {
  const openSession = useOpenSession(item.workspace, item.runner);
  const { untrusted } = item;
  return (
    <ItemCard
      item={item}
      tag="Folder not trusted"
      body={
        untrusted === null ? undefined : (
          <>
            <p className={styles.muted}>Folder</p>
            <p className={styles.text}>{plainText(untrusted.directory)}</p>
            <p className={styles.muted}>Why</p>
            <p className={styles.text}>{plainText(untrusted.reason)}</p>
          </>
        )
      }
    >
      <div className={styles.reply}>
        {!item.open && <span className={styles.muted}>This is resolved.</span>}
        {item.open && openSession !== null && (
          <Button variant="contained" className={styles.start} onClick={openSession.open}>
            {/* Claude asks about a folder in its terminal, so the button names that. */}
            {hasTerminal(item.runner) ? "Open terminal" : openSession.label}
          </Button>
        )}
      </div>
    </ItemCard>
  );
};
