import { FormControl, FormControlLabel, FormLabel, Radio, RadioGroup } from "@mui/material";
import { useId, type JSX } from "react";
import { PaneHeader } from "../../ui/PaneHeader";
import { SegmentedControl, type SegmentedOption } from "../../ui/SegmentedControl";
import { useThemeControls, type Scheme, type ThemePreference } from "../../styles/useTheme";
import styles from "./AppearanceGroup.module.css";

const themeOptions: readonly SegmentedOption<ThemePreference>[] = [
  { value: "system", label: "System" },
  { value: "light", label: "Light" },
  { value: "dark", label: "Dark" },
];

const schemeOptions: readonly { readonly value: Scheme; readonly label: string; readonly description: string }[] = [
  { value: "default", label: "Default", description: "Blue accent." },
  { value: "contrast", label: "High contrast", description: "Stronger text and borders for low vision and bright rooms." },
  { value: "graphite", label: "Graphite", description: "Neutral accent; colour only for status." },
];

/** Settings › Appearance. Changes apply at once and persist; there is no Save and no toast. */
export const AppearanceGroup = (): JSX.Element => {
  const { preference, scheme, setPreference, setScheme } = useThemeControls();
  const schemeLabelId = useId();
  return (
    <section className={styles.group} aria-label="Appearance">
      <PaneHeader title="Appearance" actions={[]} />
      <div className={styles.row}>
        <span className={styles.label}>Theme</span>
        <SegmentedControl<ThemePreference> label="Theme" value={preference} options={themeOptions} onChange={setPreference} />
      </div>
      <FormControl className={styles.row} component="fieldset">
        <FormLabel id={schemeLabelId} className={styles.label}>
          Scheme
        </FormLabel>
        <RadioGroup
          aria-labelledby={schemeLabelId}
          value={scheme}
          onChange={(event) => setScheme(event.target.value as Scheme)}
        >
          {schemeOptions.map((option) => (
            <FormControlLabel
              key={option.value}
              value={option.value}
              control={<Radio size="small" />}
              label={
                <span className={styles.option}>
                  <span>{option.label}</span>
                  <span className={styles.description}>{option.description}</span>
                </span>
              }
            />
          ))}
        </RadioGroup>
      </FormControl>
    </section>
  );
};
