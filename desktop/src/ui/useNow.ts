import { useEffect, useState } from "react";

/** The current time in ms, refreshed every `intervalMs` (default 30 s) so values derived from it don't go stale while the screen sits idle. */
export const useNow = (intervalMs: number = 30_000): number => {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), intervalMs);
    return () => window.clearInterval(timer);
  }, [intervalMs]);
  return now;
};
