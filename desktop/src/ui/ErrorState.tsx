import { useId, type JSX, type ReactNode } from "react";
import { Button } from "@mui/material";
import { Disclosure } from "./Disclosure";
import { ErrorIcon } from "./icons";
import styles from "./states.module.css";

export interface ErrorStateProps {
  /** "Couldn't load {thing}." */
  readonly title: string;
  /** One plain sentence. */
  readonly children?: ReactNode;
  /** The raw message; shown in mono inside a Details disclosure. */
  readonly detail?: string;
  readonly onRetry?: () => void;
  /** Puts the Retry button in its loading state. */
  readonly retrying?: boolean;
}

// A region that failed to load. The raw text stays behind Details until the user opens it.
export const ErrorState = ({ title, children, detail, onRetry, retrying = false }: ErrorStateProps): JSX.Element => {
  // Each ErrorState needs its own disclosure body id when several share a screen.
  const detailsId = useId();
  return (
    <div role="alert" className={styles.error}>
      <span className={styles.errorIcon} aria-hidden="true">
        <ErrorIcon size={20} />
      </span>
      <p className={styles.errorTitle}>{title}</p>
      {children ? <p className={styles.errorSentence}>{children}</p> : null}
      {detail ? (
        <div className={styles.details}>
          <Disclosure id={`error-${detailsId}`} title="Details">
            <p className={styles.raw}>{detail}</p>
          </Disclosure>
        </div>
      ) : null}
      {onRetry ? (
        <Button variant="outlined" loading={retrying} onClick={onRetry}>
          Retry
        </Button>
      ) : null}
    </div>
  );
};
