import { useState } from "react";

/**
 * A number kept in `localStorage`. The stored value is read once, when the component mounts; a missing, unreadable or
 * invalid value gives `fallback`. The setter writes the new value to storage inside try/catch, so without storage the
 * value still lasts until the component unmounts.
 */
export const useStoredNumber = (
  key: string,
  fallback: number,
  valid: (n: number) => boolean,
): readonly [number, (n: number) => void] => {
  const [value, setValue] = useState(() => readStoredNumber(key, fallback, valid));
  const write = (n: number): void => {
    setValue(n);
    try {
      window.localStorage.setItem(key, String(n));
    } catch {
      // Without storage the value lasts until the component unmounts.
    }
  };
  return [value, write] as const;
};

const readStoredNumber = (key: string, fallback: number, valid: (n: number) => boolean): number => {
  try {
    const raw = window.localStorage.getItem(key);
    if (raw === null) return fallback;
    const n = Number(raw);
    return Number.isFinite(n) && valid(n) ? n : fallback;
  } catch {
    return fallback;
  }
};
