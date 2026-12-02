import type { JSX } from "react";
import { List } from "../../ui/List";
import { useAppDispatch, useAppSelector } from "../../store";
import { groupChosen, type SettingsGroup } from "./settingsSlice";
import styles from "./SettingsList.module.css";

interface GroupSpec {
  readonly id: SettingsGroup;
  readonly title: string;
}

/** The settings groups, in list order. Appearance is always first. */
const groups: readonly GroupSpec[] = [
  { id: "appearance", title: "Appearance" },
  { id: "repos", title: "Repos" },
  { id: "reviews", title: "Reviews" },
  { id: "forges", title: "Forges" },
  { id: "models", title: "Models" },
  { id: "roles", title: "Agent roles" },
  { id: "notifications", title: "Notifications" },
  { id: "workspaces", title: "Workspaces" },
  { id: "environments", title: "Environments" },
  { id: "about", title: "About" },
];

export const SettingsList = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const current = useAppSelector((s) => s.settings.group);
  return (
    <div className={styles.root}>
      <List
        label="Settings groups"
        items={groups}
        getKey={(group) => group.id}
        selectedKey={current}
        onSelect={(key) => dispatch(groupChosen(key as SettingsGroup))}
        renderItem={(group) => group.title}
      />
    </div>
  );
};
