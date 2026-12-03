import { useEffect, useRef, useState, type JSX } from "react";
import { CircularProgress } from "@mui/material";

export interface SpinnerProps {
  /** The accessible name, e.g. "Loading agents". */
  readonly label: string;
  readonly size?: 16 | 24;
  /** Renders nothing until this many ms have passed. */
  readonly delay?: number;
}

/** Shows a spinner for small regions and dialog bodies. Renders nothing until `delay` ms have passed. */
export const Spinner = ({ label, size = 24, delay = 400 }: SpinnerProps): JSX.Element | null => {
  const [visible, setVisible] = useState(delay <= 0);

  useEffect(() => {
    if (delay <= 0) return undefined;
    const timer = window.setTimeout(() => setVisible(true), delay);
    return () => window.clearTimeout(timer);
  }, [delay]);

  if (!visible) return null;
  return <CircularProgress size={size} aria-label={label} role="progressbar" />;
};

/**
 * Turns a loading flag into a display flag: false until `loading` has been true for `delay` ms, then true for at least
 * `minShow` ms after it was first shown, so a fast load does not flash a spinner. Callers render the spinner while this
 * is true and pass `delay={0}` to the Spinner, since the wait has already happened here.
 */
export const useDelayedFlag = (loading: boolean, delay: number, minShow: number): boolean => {
  const [shown, setShown] = useState(false);
  const shownAt = useRef<number | null>(null);

  useEffect(() => {
    if (loading) {
      const timer = window.setTimeout(() => {
        shownAt.current = Date.now();
        setShown(true);
      }, delay);
      return () => window.clearTimeout(timer);
    }
    if (shownAt.current === null) {
      setShown(false);
      return undefined;
    }
    const remaining = shownAt.current + minShow - Date.now();
    if (remaining <= 0) {
      shownAt.current = null;
      setShown(false);
      return undefined;
    }
    const timer = window.setTimeout(() => {
      shownAt.current = null;
      setShown(false);
    }, remaining);
    return () => window.clearTimeout(timer);
  }, [loading, delay, minShow]);

  return shown;
};
