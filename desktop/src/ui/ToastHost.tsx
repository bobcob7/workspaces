import { Button, useMediaQuery } from "@mui/material";
import { useCallback, useEffect, useRef, useState, type JSX, type KeyboardEvent } from "react";
import type { NoticeAction, Toast as ToastEntry, UndoAction } from "../notice";
import { PHONE_QUERY } from "../styles/breakpoints";
import { CloseIcon, ErrorIcon, InfoIcon, SuccessIcon, WarningIcon } from "./icons";
import { Disclosure } from "./Disclosure";
import { IconButton } from "./IconButton";
import styles from "./ToastHost.module.css";

/** Toasts visible at once: 3 on desktop (--toast-max-stack), 1 on phone. Extra toasts wait in the queue. */
const DESKTOP_STACK = 3;
const PHONE_STACK = 1;
/** The exit animation length: --duration-base (150ms). JS needs the number; CSS uses the token. */
const EXIT_MS = 150;

/** Info and success stay 4 s; warning, anything with an action or Undo, 6 s; errors never auto-hide. */
const durationFor = (toast: ToastEntry): number | null => {
  if (toast.severity === "error") {
    return null;
  }
  if (toast.severity === "warning" || toast.action !== undefined || toast.undo !== undefined) {
    return 6000;
  }
  return 4000;
};

const severityIcon = {
  info: InfoIcon,
  success: SuccessIcon,
  warning: WarningIcon,
  error: ErrorIcon,
} as const;

const severityClass = {
  info: styles.toastInfo,
  success: styles.toastSuccess,
  warning: styles.toastWarning,
  error: styles.toastError,
} as const;

/** What a toast does besides show text; the store-connected wrapper in features/ui supplies these. */
export interface ToastActions {
  /** Runs the reversible command of an Undo or a command action. */
  readonly onUndo: (action: UndoAction) => void;
  /** Opens a link in the browser. */
  readonly onOpenLink: (href: string) => void;
  /** Selects an agent on the Agents section. */
  readonly onOpenAgent: (agent: string) => void;
}

interface ToastItemProps extends ToastActions {
  readonly toast: ToastEntry;
  readonly paused: boolean;
  readonly leaving: boolean;
  readonly onDismiss: (id: number) => void;
}

/** One toast: its message, Details, action and Undo, its close button and its auto-hide timer. */
const ToastItem = ({
  toast,
  paused,
  leaving,
  onDismiss,
  onUndo,
  onOpenLink,
  onOpenAgent,
}: ToastItemProps): JSX.Element => {
  const duration = durationFor(toast);
  const remaining = useRef<number | null>(duration);
  const undoAction = toast.undo;
  const action = toast.action;
  const Icon = severityIcon[toast.severity];

  // Restart the timer when the same toast is shown again (count changes), and when its duration changes.
  useEffect(() => {
    remaining.current = duration;
  }, [toast.id, toast.count, duration]);

  // Runs while nothing pauses it. Pausing subtracts the time already run, so resuming continues where it stopped.
  useEffect(() => {
    if (leaving || paused || remaining.current === null) {
      return undefined;
    }
    const started = Date.now();
    const timer = window.setTimeout(() => onDismiss(toast.id), remaining.current);
    return () => {
      window.clearTimeout(timer);
      remaining.current = Math.max(0, (remaining.current ?? 0) - (Date.now() - started));
    };
  }, [duration, paused, leaving, onDismiss, toast.id, toast.count]);

  const runAction = (action: NoticeAction): void => {
    if ("href" in action) {
      onOpenLink(action.href);
    } else if ("agent" in action) {
      onOpenAgent(action.agent);
    } else {
      onUndo(action.command);
    }
    onDismiss(toast.id);
  };

  const undo = (): void => {
    if (undoAction !== undefined) {
      onUndo(undoAction);
    }
    onDismiss(toast.id);
  };

  const classes = [styles.toast, severityClass[toast.severity], leaving ? styles.leaving : ""].filter(Boolean).join(" ");

  return (
    <div className={classes}>
      <span className={styles.icon}>
        <Icon size={20} />
      </span>
      <div className={styles.body}>
        <p className={styles.message}>
          {toast.message}
          {toast.count > 1 && <span className={styles.repeat}> ×{toast.count}</span>}
        </p>
        {toast.detail !== undefined && (
          <div className={styles.details}>
            <Disclosure id={`toast-${toast.id}`} title="Details" level="row">
              <p className={styles.detail}>{toast.detail}</p>
            </Disclosure>
          </div>
        )}
        {(action !== undefined || undoAction !== undefined) && (
          <div className={styles.actions}>
            {action !== undefined && (
              <Button size="small" onClick={() => runAction(action)}>
                {action.label}
              </Button>
            )}
            {undoAction !== undefined && (
              <Button size="small" onClick={undo}>
                Undo
              </Button>
            )}
          </div>
        )}
      </div>
      <IconButton label="Dismiss" icon={<CloseIcon size={16} />} onClick={() => onDismiss(toast.id)} />
    </div>
  );
};

export interface ToastHostProps extends ToastActions {
  /** The queue, oldest first. */
  readonly toasts: readonly ToastEntry[];
  /** Removes a toast from the queue; called once its exit animation has played. */
  readonly onRemove: (id: number) => void;
}

/**
 * The toast stack: the queue it is given, shown bottom-right on desktop and bottom-centre above the
 * bottom navigation on phone. Two live regions stay mounted so screen readers hear each new toast.
 */
export const ToastHost = ({ toasts, onRemove, ...actions }: ToastHostProps): JSX.Element => {
  const phone = useMediaQuery(PHONE_QUERY);
  const visible = toasts.slice(0, phone ? PHONE_STACK : DESKTOP_STACK);
  const stackRef = useRef<HTMLElement>(null);
  const [hovered, setHovered] = useState(false);
  const [focused, setFocused] = useState(false);
  const [hidden, setHidden] = useState(() => document.visibilityState === "hidden");
  const [leavingIds, setLeavingIds] = useState<readonly number[]>([]);
  const [status, setStatus] = useState("");
  const [alert, setAlert] = useState("");
  const announced = useRef(new Set<string>());

  // Removing the focused toast moves focus without a blur event, so re-check where focus is.
  useEffect(() => {
    if (!stackRef.current?.contains(document.activeElement)) {
      setFocused(false);
    }
  }, [toasts]);

  useEffect(() => {
    const onVisibility = (): void => setHidden(document.visibilityState === "hidden");
    document.addEventListener("visibilitychange", onVisibility);
    return () => document.removeEventListener("visibilitychange", onVisibility);
  }, []);

  useEffect(() => {
    for (const toast of toasts) {
      const id = `${toast.id}:${toast.count}`;
      if (announced.current.has(id)) {
        continue;
      }
      announced.current.add(id);
      if (toast.severity === "error") {
        setAlert(toast.message);
      } else {
        setStatus(toast.message);
      }
    }
  }, [toasts]);

  // Leaving plays the exit animation, then removes the toast from the queue.
  const dismiss = useCallback(
    (id: number): void => {
      setLeavingIds((ids) => (ids.includes(id) ? ids : [...ids, id]));
      window.setTimeout(() => {
        onRemove(id);
        setLeavingIds((ids) => ids.filter((leaving) => leaving !== id));
      }, EXIT_MS);
    },
    [onRemove],
  );

  const paused = hovered || focused || hidden;

  const onKeyDown = (event: KeyboardEvent<HTMLElement>): void => {
    const newest = visible[visible.length - 1];
    if (event.key === "Escape" && newest !== undefined) {
      event.stopPropagation();
      dismiss(newest.id);
    }
  };

  return (
    <>
      <div role="status" className="sr-only">
        {status}
      </div>
      <div role="alert" className="sr-only">
        {alert}
      </div>
      <section
        aria-label="Notifications"
        className={styles.stack}
        ref={stackRef}
        onPointerEnter={() => setHovered(true)}
        onPointerLeave={() => setHovered(false)}
        onFocus={() => setFocused(true)}
        onBlur={(event) => {
          if (!event.currentTarget.contains(event.relatedTarget as Node | null)) {
            setFocused(false);
          }
        }}
        onKeyDown={onKeyDown}
      >
        {visible.map((toast) => (
          <ToastItem
            key={toast.id}
            toast={toast}
            paused={paused}
            leaving={leavingIds.includes(toast.id)}
            onDismiss={dismiss}
            {...actions}
          />
        ))}
      </section>
    </>
  );
};
