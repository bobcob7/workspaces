import type { JSX } from "react";
import { List, ListRow } from "../../ui/List";
import { useAppDispatch, useAppSelector } from "../../store";
import { statsWindows, windowChosen, windowLabels } from "./statsSlice";

/** The windows the Stats section shows, in list order. */
export const StatsList = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const current = useAppSelector((s) => s.stats.window);
  return (
    <List
      label="Stats windows"
      items={statsWindows}
      getKey={(option) => option}
      selectedKey={current}
      onSelect={(key) => {
        const next = statsWindows.find((option) => option === key);
        if (next !== undefined) {
          dispatch(windowChosen(next));
        }
      }}
      renderItem={(option) => <ListRow primary={windowLabels[option]} />}
    />
  );
};
