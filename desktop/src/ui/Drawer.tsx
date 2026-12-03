import { useId, useState, type JSX, type ReactNode } from "react";
import { Drawer as MuiDrawer, useMediaQuery } from "@mui/material";
import { PHONE_QUERY, WIDE_QUERY } from "../styles/breakpoints";
import { ConfirmDialog } from "./ConfirmDialog";
import { IconButton } from "./IconButton";
import { CloseIcon } from "./icons";
import styles from "./Drawer.module.css";

export interface DrawerProps {
  readonly open: boolean;
  readonly title: string;
  readonly onClose: () => void;
  readonly children: ReactNode;
  readonly footer?: ReactNode;
  readonly width?: "default" | "wide";
  /** Closing asks "Discard changes?" first. */
  readonly dirty?: boolean;
  /** Esc, the scrim and Close do nothing while a submit runs. */
  readonly busy?: boolean;
  /** Default true. False for the shortcuts panel, which leaves the page usable. */
  readonly modal?: boolean;
  /** Phone only: shown in the header on the right, in place of the footer. */
  readonly primary?: ReactNode;
}

// A side sheet for a create flow or a decision that needs the page behind it visible.
export const Drawer = ({
  open,
  title,
  onClose,
  children,
  footer,
  width = "default",
  dirty = false,
  busy = false,
  modal = true,
  primary,
}: DrawerProps): JSX.Element => {
  const titleId = useId();
  const phone = useMediaQuery(PHONE_QUERY);
  const wideScreen = useMediaQuery(WIDE_QUERY);
  const [confirmingDiscard, setConfirmingDiscard] = useState(false);

  const requestClose = (): void => {
    if (busy) return;
    if (dirty) {
      setConfirmingDiscard(true);
      return;
    }
    onClose();
  };

  const headerPrimary = phone && primary ? primary : null;
  const closeButton = <IconButton label="Close" icon={<CloseIcon />} onClick={requestClose} />;
  const paperClasses = [styles.paper, width === "wide" ? styles.wide : "", styles.belowTopbar]
    .filter(Boolean)
    .join(" ");

  return (
    <>
      <MuiDrawer
        anchor="right"
        variant={modal ? "temporary" : "persistent"}
        open={open}
        onClose={requestClose}
        hideBackdrop={wideScreen}
        sx={{ zIndex: "var(--z-drawer)" }}
        slotProps={{
          paper: {
            role: "dialog",
            "aria-modal": modal ? true : undefined,
            "aria-labelledby": titleId,
            tabIndex: -1,
            className: paperClasses,
            sx: {
              bgcolor: "var(--color-surface-raised)",
              boxShadow: "var(--shadow-3)",
              borderLeft: phone ? 0 : "1px solid var(--color-border)",
            },
          },
        }}
      >
        <header className={styles.header}>
          {headerPrimary ? closeButton : null}
          <h2 id={titleId} className={styles.title}>
            {title}
          </h2>
          {headerPrimary ?? closeButton}
        </header>
        <div className={styles.body}>{children}</div>
        {headerPrimary || !footer ? null : <footer className={styles.footer}>{footer}</footer>}
      </MuiDrawer>
      <ConfirmDialog
        open={confirmingDiscard}
        title="Discard changes?"
        confirmLabel="Discard"
        cancelLabel="Keep editing"
        tone="danger"
        onConfirm={() => {
          setConfirmingDiscard(false);
          onClose();
        }}
        onClose={() => setConfirmingDiscard(false)}
      >
        Your changes to this form will be lost.
      </ConfirmDialog>
    </>
  );
};

export interface BottomSheetProps {
  readonly open: boolean;
  readonly title: string;
  readonly onClose: () => void;
  readonly children: ReactNode;
}

// The phone sheet for a menu of actions, such as the More sheet.
export const BottomSheet = ({ open, title, onClose, children }: BottomSheetProps): JSX.Element => {
  const titleId = useId();
  return (
    <MuiDrawer
      anchor="bottom"
      variant="temporary"
      open={open}
      onClose={onClose}
      sx={{ zIndex: "var(--z-drawer)" }}
      slotProps={{
        paper: {
          role: "dialog",
          "aria-modal": true,
          "aria-labelledby": titleId,
          tabIndex: -1,
          className: styles.sheet,
          sx: {
            bgcolor: "var(--color-surface-raised)",
            boxShadow: "var(--shadow-3)",
          },
        },
      }}
    >
      <div className={styles.grip} aria-hidden="true" />
      <h2 id={titleId} className={styles.sheetTitle}>
        {title}
      </h2>
      <div className={styles.sheetBody}>{children}</div>
    </MuiDrawer>
  );
};
