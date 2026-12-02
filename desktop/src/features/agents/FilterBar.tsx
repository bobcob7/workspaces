import { MenuItem, TextField } from "@mui/material";
import type { JSX } from "react";
import type { RemoteEnvironment } from "../../api";
import { ChipButton } from "../../ui/ChipButton";
import { SearchField } from "../../ui/SearchField";
import { EnvFilter } from "./EnvFilter";
import { statusFilterOptions, type StatusFilter } from "./status";
import styles from "./FilterBar.module.css";

export interface FilterBarProps {
  readonly query: string;
  readonly status: StatusFilter;
  readonly showHidden: boolean;
  /** How many entries are hidden, shown in the chip's label. */
  readonly hiddenCount: number;
  /** How many agents the search and status filters match. */
  readonly resultCount: number;
  /** The enrolled environments; the chip row shows only when there is at least one. */
  readonly environments: readonly RemoteEnvironment[];
  readonly environmentFilter: string | null;
  readonly onEnvironmentChange: (environment: string | null) => void;
  readonly onQueryChange: (query: string) => void;
  readonly onStatusChange: (status: StatusFilter) => void;
  readonly onShowHiddenChange: (showHidden: boolean) => void;
}

/** The Agents list's search, status filter, Show hidden toggle and environment chips (ADR 0058). */
export const FilterBar = (props: FilterBarProps): JSX.Element => {
  const {
    query,
    status,
    showHidden,
    hiddenCount,
    resultCount,
    environments,
    environmentFilter,
    onEnvironmentChange,
    onQueryChange,
    onStatusChange,
    onShowHiddenChange,
  } = props;
  return (
    <>
      <div role="search" aria-label="Filter agents" className={styles.bar}>
        <SearchField
          label="Search agents"
          value={query}
          onChange={onQueryChange}
          resultCount={resultCount}
          resultNoun={["agent", "agents"]}
          slashFocus
        />
        <TextField
          select
          size="small"
          label="Status"
          value={status}
          onChange={(e) => onStatusChange(e.target.value as StatusFilter)}
          className={styles.status}
        >
          {statusFilterOptions.map((o) => (
            <MenuItem key={o.value} value={o.value}>
              {o.label}
            </MenuItem>
          ))}
        </TextField>
        <ChipButton pressed={showHidden} onClick={() => onShowHiddenChange(!showHidden)}>
          {`Show hidden (${hiddenCount})`}
        </ChipButton>
      </div>
      {environments.length > 0 && (
        <EnvFilter environments={environments} value={environmentFilter} onChange={onEnvironmentChange} />
      )}
    </>
  );
};
