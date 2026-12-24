import { useEffect, useRef, useSyncExternalStore } from "react";
import { isMac } from "./platform";

export interface ShortcutRow {
  /** "Mod+1…8", "?", or alternatives separated by " / ". */
  readonly keys: string;
  readonly action: string;
  readonly where: string;
  readonly group: "Navigation" | "Lists" | "Findings" | "Reply box" | "Dialogs" | "Splitters";
}

/** Every row of navigation.md › Keyboard shortcuts, in the same order and words. */
export const shortcutTable: readonly ShortcutRow[] = [
  { keys: "Mod+1…8", action: "Go to Agents … Settings, in rail order after Inbox", where: "Anywhere", group: "Navigation" },
  { keys: "Mod+9", action: "Go to Inbox (first in the rail; Mod+1 … Mod+8 keep their sections)", where: "Anywhere", group: "Navigation" },
  { keys: "Mod+B", action: "Show or hide the list column", where: "Wide and compact; not in inputs or the terminal", group: "Navigation" },
  { keys: "↑ / ↓", action: "Previous / next item; selection follows", where: "Any list or tree with focus", group: "Lists" },
  { keys: "Home / End", action: "First / last item", where: "Lists and trees", group: "Lists" },
  { keys: "← / →", action: "Collapse / expand, or move to parent / first child", where: "Trees (Agents, Wiki)", group: "Lists" },
  { keys: "Enter / Space", action: "Open or toggle the focused item", where: "Lists, disclosures", group: "Lists" },
  { keys: "c / f / s", action: "Decide Comment / Fix / Skip on the focused finding", where: "Findings", group: "Findings" },
  { keys: "1 … 9", action: "Choose suggestion n", where: "Expanded finding", group: "Findings" },
  { keys: "Backspace", action: "Clear the decision", where: "Findings", group: "Findings" },
  { keys: "Esc", action: "Close the open menu, popover, drawer or dialog; clear a non-empty search box; clear a multi-selection", where: "Anywhere", group: "Dialogs" },
  { keys: "Enter / Shift+Enter", action: "Send / new line", where: "Reply box (desktop). On phone Enter is a new line", group: "Reply box" },
  { keys: "Mod+Enter", action: "Submit", where: "Any dialog with a multi-line field (Post a review, Fix, Memory, Profile, Role, Wiki editor)", group: "Dialogs" },
  { keys: "/", action: "Focus the list's search box", where: "Sections with a search box", group: "Lists" },
  { keys: "?", action: "Open the keyboard shortcuts panel", where: "Anywhere", group: "Navigation" },
  { keys: "Arrows / Shift+arrows / Home / End / Enter", action: "Resize, collapse, restore", where: "Focused splitter", group: "Splitters" },
];

/** Elements where a single key is text or menu input, so single-key shortcuts must not fire. */
const typingSelector = "input, textarea, select, [contenteditable]:not([contenteditable='false']), .xterm, [role='menu']";

/** True when the key belongs to text entry, the terminal or an open menu. */
export const isTypingTarget = (target: EventTarget | null): boolean =>
  target instanceof Element && target.closest(typingSelector) !== null;

type ModifierState = Pick<KeyboardEvent, "metaKey" | "ctrlKey" | "altKey" | "shiftKey">;

/** Mod is ⌘ on macOS and Ctrl elsewhere; no other modifier may be held. */
export const matchesMod = (event: ModifierState): boolean => {
  if (event.altKey || event.shiftKey) {
    return false;
  }
  return isMac() ? event.metaKey && !event.ctrlKey : event.ctrlKey && !event.metaKey;
};

export interface ShortcutOptions {
  /** Keys with Mod (⌘ on macOS, Ctrl elsewhere). Also implied by a "Mod+" prefix in the key. */
  readonly mod?: boolean;
  /** Mod shortcuts fire inside the terminal. Off by default. */
  readonly allowInTerminal?: boolean;
  readonly enabled?: boolean;
}

const inTerminal = (target: EventTarget | null): boolean => target instanceof Element && target.closest(".xterm") !== null;

/**
 * Registers a window-level shortcut. `key` is a KeyboardEvent.key value ("?", "Escape", "b"), or "Mod+<key>".
 * Single keys are ignored in typing targets and with Ctrl, Alt or Meta. Mod keys work in inputs, and in the
 * terminal only with allowInTerminal.
 */
export const useShortcut = (key: string, handler: (event: KeyboardEvent) => void, options: ShortcutOptions = {}): void => {
  const { mod = false, allowInTerminal = false, enabled = true } = options;
  const handlerRef = useRef(handler);
  useEffect(() => {
    handlerRef.current = handler;
  });
  useEffect(() => {
    if (!enabled) {
      return;
    }
    const isMod = mod || key.startsWith("Mod+");
    const bare = key.replace(/^Mod\+/, "").toLowerCase();
    const onKey = (event: KeyboardEvent): void => {
      if (event.key.toLowerCase() !== bare) {
        return;
      }
      if (isMod) {
        if (!matchesMod(event) || (inTerminal(event.target) && !allowInTerminal)) {
          return;
        }
      } else if (event.ctrlKey || event.altKey || event.metaKey || isTypingTarget(event.target)) {
        return;
      }
      handlerRef.current(event);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [key, mod, allowInTerminal, enabled]);
};

// The shortcuts panel's open state. A module store, so any component can open the panel without a provider.
let panelOpen = false;
const panelListeners = new Set<() => void>();

const subscribePanel = (listener: () => void): (() => void) => {
  panelListeners.add(listener);
  return () => {
    panelListeners.delete(listener);
  };
};

const setPanelOpen = (open: boolean): void => {
  panelOpen = open;
  panelListeners.forEach((listener) => listener());
};

/** Whether the shortcuts panel is open, and how to open or close it. */
export const useShortcutsPanel = (): { readonly open: boolean; readonly setOpen: (open: boolean) => void } => {
  const open = useSyncExternalStore(subscribePanel, () => panelOpen, () => false);
  return { open, setOpen: setPanelOpen };
};
