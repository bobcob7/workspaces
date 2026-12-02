import { Button, Tooltip, useMediaQuery } from "@mui/material";
import type { JSX } from "react";
import { count, formatSize } from "../../format";
import { PHONE_QUERY } from "../../styles/breakpoints";
import { useAppDispatch, useAppSelector } from "../../store";
import { OverflowMenu } from "../../ui/OverflowMenu";
import { RefreshIcon } from "../../ui/icons";
import { addOpened, fetchAllRepos } from "./reposSlice";
import styles from "./ReposActions.module.css";

/** The Repos section's top-bar actions: the cache's size, Fetch all (in ⋯ on a phone), and Add repo. */
export const ReposActions = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const phone = useMediaQuery(PHONE_QUERY);
  const repos = useAppSelector((s) => s.repos.repos);
  const loaded = useAppSelector((s) => s.repos.loaded);
  const fetchingAll = useAppSelector((s) => s.repos.fetchingAll);
  const total = repos.reduce((sum, r) => sum + r.sizeBytes, 0);
  const fetchAll = (): void => void dispatch(fetchAllRepos());
  // A disabled action always says why: the fetch in progress, or that there is nothing cached to fetch yet.
  const fetchReason = fetchingAll ? "Fetching…" : repos.length === 0 ? "Add a repo first" : undefined;
  const fetchLabel = fetchingAll ? "Fetching…" : "Fetch all";
  return (
    <>
      {loaded && repos.length > 0 && (
        <span className={styles.summary}>
          {count(repos.length, "repo")} · {formatSize(total)}
        </span>
      )}
      {phone ? (
        <OverflowMenu
          items={[{ label: fetchLabel, icon: <RefreshIcon />, onSelect: fetchAll, disabledReason: fetchReason }]}
        />
      ) : (
        <Tooltip title={fetchReason ?? ""} disableHoverListener={fetchReason === undefined}>
          <span>
            <Button size="small" loading={fetchingAll} disabled={fetchReason !== undefined} onClick={fetchAll}>
              {fetchLabel}
            </Button>
          </span>
        </Tooltip>
      )}
      <Button size="small" variant="contained" onClick={() => dispatch(addOpened())}>
        Add repo…
      </Button>
    </>
  );
};
