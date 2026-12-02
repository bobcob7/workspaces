import { useSyncExternalStore } from "react";
import { REDUCED_MOTION_QUERY } from "./breakpoints";

const query = (): MediaQueryList | undefined => window.matchMedia?.(REDUCED_MOTION_QUERY);

const subscribe = (onChange: () => void): (() => void) => {
  const list = query();
  list?.addEventListener("change", onChange);
  return () => list?.removeEventListener("change", onChange);
};

const getSnapshot = (): boolean => query()?.matches ?? false;

/** True while the user asks for less motion. Follows the setting live; false when matchMedia is missing (jsdom). */
export const useReducedMotion = (): boolean => useSyncExternalStore(subscribe, getSnapshot, () => false);
