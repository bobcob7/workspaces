import { useState } from "react";

/**
 * A boolean kept in `localStorage`. A null key keeps the value in component state only. The stored value is read once,
 * when the component mounts; a missing, unreadable or invalid value gives `initial`. The setter writes the new value to
 * storage inside try/catch, so without storage the value still lasts until the component unmounts.
 */
export const useStoredBoolean = (key: string | null, initial: boolean): readonly [boolean, (v: boolean) => void] => {
  const [value, setValue] = useState(() => (key === null ? initial : readStoredBoolean(key, initial)));
  const write = (v: boolean): void => {
    setValue(v);
    if (key === null) return;
    try {
      window.localStorage.setItem(key, String(v));
    } catch {
      // Without storage the value lasts until the component unmounts.
    }
  };
  return [value, write] as const;
};

const readStoredBoolean = (key: string, initial: boolean): boolean => {
  try {
    const raw = window.localStorage.getItem(key);
    if (raw === "true") return true;
    if (raw === "false") return false;
    return initial;
  } catch {
    return initial;
  }
};
