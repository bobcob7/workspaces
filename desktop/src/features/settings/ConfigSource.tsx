import type { JSX } from "react";
import type { ConfigSetting } from "../../api";
import styles from "./SettingsPane.module.css";

/**
 * Where a config.toml setting lives, and whether the file leaves it at its default. The path is visible text
 * (not a tooltip), so touch and keyboard users read it too.
 */
export const ConfigSource = ({ setting, path }: { readonly setting: ConfigSetting | undefined; readonly path: string }): JSX.Element => (
  <span>
    from config.toml{setting?.set === false ? " · default" : ""}
    {path !== "" && (
      <>
        {" at "}
        <span className={styles.mono}>{path}</span>
      </>
    )}
  </span>
);
