import { useRef, type KeyboardEvent } from "react";

// Handlers for ← and →. Return the key to focus and select, or null to leave focus where it is.
export type RovingArrowHandler = () => string | null;

// One tab stop for a list or tree: the active item, else the first. Arrows, Home and End move focus.
export const useRovingFocus = (keys: readonly string[], activeKey: string | null) => {
  const elements = useRef(new Map<string, HTMLElement>());
  const focusKey = activeKey !== null && keys.includes(activeKey) ? activeKey : (keys[0] ?? null);

  const tabIndexFor = (key: string): 0 | -1 => (key === focusKey ? 0 : -1);

  const register =
    (key: string) =>
    (el: HTMLElement | null): void => {
      if (el) {
        elements.current.set(key, el);
      } else {
        elements.current.delete(key);
      }
    };

  const keyOf = (el: HTMLElement): string | null => {
    for (const [key, candidate] of elements.current) {
      if (candidate === el) {
        return key;
      }
    }
    return null;
  };

  const focusAndReturn = (key: string | null): string | null => {
    if (key !== null) {
      elements.current.get(key)?.focus();
    }
    return key;
  };

  // Returns the key the caller should select (focus has already moved), or null when the key is not handled here.
  const onKeyDown = (
    e: KeyboardEvent<HTMLElement>,
    extra: { readonly ArrowLeft?: RovingArrowHandler; readonly ArrowRight?: RovingArrowHandler } = {},
  ): string | null => {
    if (e.altKey || e.ctrlKey || e.metaKey) {
      return null;
    }
    const current = keyOf(e.currentTarget) ?? focusKey;
    if (current === null) {
      return null;
    }
    if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
      const handler = extra[e.key];
      if (!handler) {
        return null;
      }
      e.preventDefault();
      return focusAndReturn(handler());
    }
    const index = keys.indexOf(current);
    switch (e.key) {
      case "ArrowDown":
        e.preventDefault();
        return focusAndReturn(keys[Math.min(index + 1, keys.length - 1)] ?? current);
      case "ArrowUp":
        e.preventDefault();
        return focusAndReturn(keys[Math.max(index - 1, 0)] ?? current);
      case "Home":
        e.preventDefault();
        return focusAndReturn(keys[0] ?? current);
      case "End":
        e.preventDefault();
        return focusAndReturn(keys[keys.length - 1] ?? current);
      case "Enter":
      case " ":
        e.preventDefault();
        return current;
      default:
        return null;
    }
  };

  return { focusKey, tabIndexFor, onKeyDown, register } as const;
};
