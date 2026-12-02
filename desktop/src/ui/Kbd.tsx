import type { JSX } from "react";
import { modLabel } from "./platform";
import styles from "./Kbd.module.css";

// Shortcut keys such as "Mod+B": each part is one key cap; Mod is ⌘ on macOS, Ctrl elsewhere.
export const Kbd = ({ keys }: { readonly keys: string }): JSX.Element => (
  <span className={styles.keys}>
    {keys.split("+").map((part, index) => (
      <kbd key={`${index}-${part}`} className={styles.key}>
        {part === "Mod" ? modLabel() : part}
      </kbd>
    ))}
  </span>
);
