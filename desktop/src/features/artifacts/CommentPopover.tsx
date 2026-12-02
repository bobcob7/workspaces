import { Popover, useMediaQuery } from "@mui/material";
import { useEffect, useRef, useState, type JSX, type ReactNode } from "react";
import { PHONE_QUERY } from "../../styles/breakpoints";
import { BottomSheet } from "../../ui/Drawer";
import styles from "./CommentPopover.module.css";

export interface CommentPopoverProps {
  /** The element the popover opens beside. Null, or detached from the document, shows the bottom sheet instead. */
  readonly anchorEl: HTMLElement | null;
  readonly onDismiss: () => void;
  readonly children: ReactNode;
}

/**
 * The new-comment form: a Popover beside the selection on desktop, a bottom sheet on phone or when there is no
 * anchor to open beside. The composer takes focus when it mounts (autoFocus); focus goes back to the selection when the
 * form closes.
 */
export const CommentPopover = ({ anchorEl, onDismiss, children }: CommentPopoverProps): JSX.Element => {
  const phone = useMediaQuery(PHONE_QUERY);
  const [opener] = useState(() => (document.activeElement instanceof HTMLElement ? document.activeElement : null));

  // Every way out (Escape, Cancel, Post) unmounts the form: give focus back to the selection then. The latest anchor
  // is read through a ref so a new anchor mid-draft does not run this cleanup and pull focus out of the textarea.
  const anchorRef = useRef(anchorEl);
  anchorRef.current = anchorEl;
  useEffect(
    () => () => {
      const anchor = anchorRef.current;
      const candidates = [opener === document.body ? null : opener, anchor, anchor?.closest<HTMLElement>("article")];
      for (const candidate of candidates) {
        if (candidate?.isConnected === true) {
          candidate.focus();
          if (document.activeElement === candidate) {
            return;
          }
        }
      }
    },
    [opener],
  );

  const body = <div className={styles.body}>{children}</div>;

  if (phone || anchorEl === null || !anchorEl.isConnected) {
    return (
      <BottomSheet open title="New comment" onClose={onDismiss}>
        {body}
      </BottomSheet>
    );
  }

  return (
    <Popover
      open
      anchorEl={anchorEl}
      onClose={onDismiss}
      anchorOrigin={{ vertical: "bottom", horizontal: "left" }}
      transformOrigin={{ vertical: "top", horizontal: "left" }}
      sx={{ zIndex: "var(--z-modal)" }}
      slotProps={{ paper: { role: "dialog", "aria-label": "New comment" } }}
    >
      {body}
    </Popover>
  );
};
