import { useState, type JSX, type ReactNode } from "react";
import { CloseIcon, ErrorIcon, InfoIcon, SuccessIcon, WarningIcon } from "./icons";
import { IconButton } from "./IconButton";
import styles from "./states.module.css";

export type BannerSeverity = "info" | "success" | "warning" | "error";

export interface BannerProps {
  readonly severity: BannerSeverity;
  readonly children: ReactNode;
  readonly action?: ReactNode;
  /** Info only. A string message is remembered for the session in sessionStorage "ws.banner.dismissed". */
  readonly dismissible?: boolean;
}

const DISMISSED_KEY = "ws.banner.dismissed";

const readDismissed = (): readonly string[] => {
  try {
    const raw = window.sessionStorage.getItem(DISMISSED_KEY);
    const parsed: unknown = raw ? JSON.parse(raw) : [];
    return Array.isArray(parsed) ? parsed.filter((v): v is string => typeof v === "string") : [];
  } catch {
    return [];
  }
};

const rememberDismissed = (message: string): void => {
  try {
    const next = [...new Set([...readDismissed(), message])];
    window.sessionStorage.setItem(DISMISSED_KEY, JSON.stringify(next));
  } catch {
    // Without storage the dismissal lasts until the banner unmounts.
  }
};

const iconFor = (severity: BannerSeverity): JSX.Element => {
  switch (severity) {
    case "info":
      return <InfoIcon size={16} />;
    case "success":
      return <SuccessIcon size={16} />;
    case "warning":
      return <WarningIcon size={16} />;
    case "error":
      return <ErrorIcon size={16} />;
  }
};

// A lasting condition of a section or pane. Errors announce at once; the others are polite status.
export const Banner = ({ severity, children, action, dismissible = false }: BannerProps): JSX.Element | null => {
  // Only a plain string can identify a message across mounts; other content is dismissed for this mount only.
  const messageKey = typeof children === "string" ? children : null;
  const canDismiss = dismissible && severity === "info";
  const [dismissed, setDismissed] = useState<boolean>(
    () => canDismiss && messageKey !== null && readDismissed().includes(messageKey),
  );

  if (dismissed) return null;

  const dismiss = (): void => {
    if (messageKey !== null) rememberDismissed(messageKey);
    setDismissed(true);
  };

  const colourClass = severity === "error" ? styles.danger : styles[severity];
  return (
    <div className={`${styles.banner} ${colourClass}`} role={severity === "error" ? "alert" : "status"}>
      <span className={styles.bannerIcon} aria-hidden="true">
        {iconFor(severity)}
      </span>
      <span className={styles.bannerText}>{children}</span>
      {action ? <span className={styles.bannerAction}>{action}</span> : null}
      {canDismiss ? <IconButton label="Dismiss" icon={<CloseIcon size={16} />} onClick={dismiss} /> : null}
    </div>
  );
};
