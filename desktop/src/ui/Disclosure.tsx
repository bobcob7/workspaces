import type { JSX, ReactNode } from "react";
import { ChevronRightIcon } from "./icons";
import { useStoredBoolean } from "./useStoredBoolean";
import styles from "./Disclosure.module.css";

export interface DisclosureProps {
  /** Names the body id and, with `remember`, the storage key `ws.disclosure.<id>`. */
  readonly id: string;
  readonly title: ReactNode;
  /** Shown as a plain number after the title. */
  readonly count?: number;
  /** Plain text only: it sits inside the header button. */
  readonly meta?: ReactNode;
  readonly defaultOpen?: boolean;
  /** Stores the open state under `ws.disclosure.<id>` (uncontrolled mode only). */
  readonly remember?: boolean;
  readonly level?: "row" | "card" | "group";
  /** Controlled mode: the parent owns the state (e.g. `ws.agentDetailsExpanded`). */
  readonly open?: boolean;
  readonly onOpenChange?: (open: boolean) => void;
  readonly children: ReactNode;
}

// A header row that shows or hides its body in place. The whole header is the button; the body stays mounted so the
// height can animate, and is inert and hidden from assistive tech while closed.
export const Disclosure = ({
  id,
  title,
  count,
  meta,
  defaultOpen = false,
  remember = false,
  level = "row",
  open,
  onOpenChange,
  children,
}: DisclosureProps): JSX.Element => {
  const isControlled = open !== undefined;
  const [storedOpen, setStoredOpen] = useStoredBoolean(
    remember && !isControlled ? `ws.disclosure.${id}` : null,
    defaultOpen,
  );
  const isOpen = isControlled ? open : storedOpen;
  const bodyId = `disclosure-${id}-body`;

  const toggle = (): void => {
    const next = !isOpen;
    if (!isControlled) setStoredOpen(next);
    onOpenChange?.(next);
  };

  return (
    <div className={`${styles.disclosure} ${styles[level]}`}>
      <button
        type="button"
        className={styles.header}
        aria-expanded={isOpen}
        aria-controls={bodyId}
        onClick={toggle}
      >
        <span className={styles.chevron} aria-hidden="true">
          <ChevronRightIcon size={16} />
        </span>
        <span className={styles.title}>{title}</span>
        {count !== undefined ? <span className={styles.count}>{count}</span> : null}
        {meta !== undefined && meta !== null ? <span className={styles.meta}>{meta}</span> : null}
      </button>
      <div id={bodyId} className={styles.body} data-open={isOpen} inert={!isOpen} aria-hidden={!isOpen || undefined}>
        <div className={styles.content}>{children}</div>
      </div>
    </div>
  );
};
