import { Fragment, type JSX } from "react";
import { Drawer } from "./Drawer";
import { Kbd } from "./Kbd";
import { shortcutTable, useShortcut, useShortcutsPanel, type ShortcutRow } from "./shortcuts";
import styles from "./ShortcutsPanel.module.css";

const groups: readonly ShortcutRow["group"][] = ["Navigation", "Lists", "Findings", "Reply box", "Dialogs", "Splitters"];

/** Alternatives separated by " / " each get their own key caps. */
const Keys = ({ keys }: { readonly keys: string }): JSX.Element => (
  <>
    {keys.split(" / ").map((alternative, index) => (
      <Fragment key={alternative}>
        {index > 0 ? " / " : null}
        <Kbd keys={alternative} />
      </Fragment>
    ))}
  </>
);

/** The `?` panel: every shortcut in shortcutTable, grouped. Non-modal, so the page stays usable behind it. */
export const ShortcutsPanel = (): JSX.Element => {
  const { open, setOpen } = useShortcutsPanel();
  useShortcut("?", () => setOpen(true));
  useShortcut("Escape", () => setOpen(false), { enabled: open });
  return (
    <Drawer open={open} title="Keyboard shortcuts" onClose={() => setOpen(false)} modal={false}>
      <p className={styles.note}>
        In a browser tab, the browser may keep Ctrl+1–8 for its own tabs; the desktop app and the installed web app get them.
      </p>
      {groups.map((group) => {
        const rows = shortcutTable.filter((row) => row.group === group);
        if (rows.length === 0) {
          return null;
        }
        return (
          <section key={group} className={styles.group}>
            <h3 className={styles.heading}>{group}</h3>
            <table className={styles.table} aria-label={`${group} shortcuts`}>
              <tbody>
                {rows.map((row) => (
                  <tr key={row.keys}>
                    <th scope="row" className={styles.keys}>
                      <Keys keys={row.keys} />
                    </th>
                    <td className={styles.action}>{row.action}</td>
                    <td className={styles.where}>{row.where}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>
        );
      })}
    </Drawer>
  );
};
