import { Button } from "@mui/material";
import type { JSX, ReactNode } from "react";
import type { Entry, RefKind, RepoRef } from "../../api";
import { age } from "../../format";
import { useAppDispatch } from "../../store";
import { ChipButton } from "../../ui/ChipButton";
import { DataTable, type DataTableColumn } from "../../ui/DataTable";
import { Tag } from "../../ui/Tag";
import { dialogOpened } from "../ui/uiSlice";
import { specFor, workspacesOn } from "./repos";
import { openInAgents } from "./reposSlice";
import styles from "./RefsTable.module.css";

export interface RefsTableProps {
  readonly repoId: string;
  readonly kind: RefKind;
  readonly refs: readonly RepoRef[];
  readonly defaultBranch: string;
  readonly entries: readonly Entry[];
  /** Shown when there are no refs of this kind. */
  readonly empty?: ReactNode;
}

/**
 * A repo's branches or tags. Each row lists the workspaces on it as chips, and its New agent here and New shell here
 * actions, always visible.
 */
export const RefsTable = ({ repoId, kind, refs, defaultBranch, entries, empty }: RefsTableProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const branches = kind === "branch";
  const columns: DataTableColumn<RepoRef>[] = [
    {
      key: "name",
      header: branches ? "Branch" : "Tag",
      render: (ref) => (
        <span className={styles.mono}>
          {ref.name}
          {branches && ref.name === defaultBranch ? <Tag>default</Tag> : null}
        </span>
      ),
    },
    {
      key: "subject",
      header: "Last commit",
      render: (ref) => (
        <>
          {ref.subject} <span className={styles.muted}>{ref.commit.slice(0, 7)}</span>
        </>
      ),
    },
    ...(branches
      ? [
          {
            key: "author",
            header: "Author",
            render: (ref: RepoRef): ReactNode => <span className={styles.muted}>{ref.author}</span>,
          },
        ]
      : []),
    {
      key: "updated",
      header: "Updated",
      render: (ref) => <span className={styles.muted}>{age(ref.date)}</span>,
    },
    {
      key: "workspaces",
      header: "Workspaces",
      render: (ref) => {
        const spec = specFor(repoId, ref.name);
        const on = workspacesOn(entries, repoId, ref);
        return (
          <div className={styles.cell}>
            {on.map((entry) => (
              <ChipButton key={entry.key} onClick={() => void dispatch(openInAgents(entry.key))}>
                {entry.name}
              </ChipButton>
            ))}
            <Button size="small" onClick={() => dispatch(dialogOpened("agent", [spec]))} aria-label={`New agent here on ${ref.name}`}>
              New agent here
            </Button>
            <Button size="small" onClick={() => dispatch(dialogOpened("shell", [spec]))} aria-label={`New shell here on ${ref.name}`}>
              New shell here
            </Button>
          </div>
        );
      },
    },
  ];
  return (
    <DataTable
      label={branches ? "Branches" : "Tags"}
      columns={columns}
      rows={refs}
      rowKey={(ref) => `${ref.kind}:${ref.name}`}
      empty={empty}
    />
  );
};
