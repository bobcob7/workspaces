import { Fragment, type JSX } from "react";
import type { Entry } from "../../api";
import { repoLabel } from "../../format";
import { ConfirmDialog } from "../../ui/ConfirmDialog";
import { Disclosure } from "../../ui/Disclosure";
import { ArrowReturnIcon } from "../../ui/icons";
import { plural, type BulkPlan, type PlannedItem } from "./selection";
import { descendantsOf, statusLabels } from "./status";
import styles from "./BulkRemoveDialog.module.css";

const WARNING =
  "Their agents are stopped and deleted, and their workspaces removed with anything not pushed: uncommitted changes, unpushed commits and stashes.";
const UNDONE = "This can't be undone.";
const SESSIONS = "Sessions outside a workspace are deleted; their transcripts stay available to resume in Claude Code.";

const describe = (entry: Entry): string => {
  const repos = entry.repos.map((r) => repoLabel(r.id, r.ref)).join(", ");
  const kind = entry.review !== null ? "review · its findings are kept" : statusLabels[entry.status].toLowerCase();
  return repos === "" ? kind : `${repos} · ${kind}`;
};

const titleFor = ({ items, total }: BulkPlan): string => {
  const n = items.length;
  const m = total - n;
  const [first] = items;
  if (n === 1 && first !== undefined) {
    return m === 0
      ? `Remove agent ${first.entry.name}?`
      : `Remove ${first.entry.name} and ${plural(m, "agent")} it started?`;
  }
  return m === 0 ? `Remove ${n} agents?` : `Remove ${n} agents and ${m} they started?`;
};

const pathOf = (entry: Entry): string => (entry.environment === "local" ? entry.path : `${entry.environment}: ${entry.path}`);

const otherEnvironmentsOf = (items: readonly PlannedItem[]): readonly string[] => [
  ...new Set(
    items.flatMap(({ entry, included }) =>
      included.map((d) => d.environment).filter((environment) => environment !== entry.environment),
    ),
  ),
].sort();

export interface BulkRemoveDialogProps {
  readonly plan: BulkPlan;          // action "remove"
  readonly entries: readonly Entry[]; // for descendant depths (descendantsOf)
  readonly open: boolean;
  readonly onClose: () => void;
  /** Starts the run; must not throw. The dialog closes right after. */
  readonly onConfirm: () => void;
}

/**
 * Confirms a bulk remove. Lists every agent that goes, with the ones it started under it, and what is deleted.
 * The run itself is started by the caller; progress is shown in the bulk bar.
 */
export const BulkRemoveDialog = ({ plan, entries, open, onClose, onConfirm }: BulkRemoveDialogProps): JSX.Element => {
  const removed = plan.items.flatMap(({ entry, included }) => [entry, ...included]);
  const workspaces = removed.filter((e) => e.workspaceId !== null);
  const hasBareSession = removed.some((e) => e.workspaceId === null);
  const otherEnvironments = otherEnvironmentsOf(plan.items);
  const keptCount = plan.items.reduce((n, item) => n + item.kept.length, 0);

  return (
    <ConfirmDialog
      open={open}
      title={titleFor(plan)}
      tone="danger"
      confirmLabel={plan.total === 1 ? "Remove" : `Remove ${plan.total} agents`}
      onClose={onClose}
      onConfirm={() => {
        onConfirm();
      }}
    >
      <ul className={styles.tree} aria-label="Removed">
        {plan.items.map(({ entry, kept, included }) => (
          <Fragment key={entry.key}>
            <li>
              <b>{entry.name}</b> <span className={styles.muted}>{describe(entry)}</span>
              {kept.length > 0 && (
                <p className={styles.kept}>{`Kept as top-level: ${kept.map((child) => child.name).join(", ")}`}</p>
              )}
            </li>
            {descendantsOf(entries, entry)
              .filter(({ entry: d }) => included.some((i) => i.key === d.key))
              .map(({ entry: d, depth }) => (
              <li key={d.key} style={{ paddingLeft: `calc(var(--space-4) * ${depth})` }}>
                <ArrowReturnIcon /> <b>{d.name}</b> <span className={styles.muted}>{describe(d)}</span>
              </li>
            ))}
          </Fragment>
        ))}
      </ul>
      {keptCount > 0 && (
        <p>
          {keptCount === 1
            ? "1 unselected child is kept and becomes a top-level agent."
            : `${keptCount} unselected children are kept and become top-level agents.`}
        </p>
      )}
      <p>
        {WARNING} <strong>{UNDONE}</strong>
      </p>
      {hasBareSession && <p>{SESSIONS}</p>}
      {workspaces.length > 0 && (
        <Disclosure id="bulk-remove-paths" level="row" title="Workspaces deleted" count={workspaces.length}>
          <ul className={styles.paths} aria-label="Workspaces deleted">
            {workspaces.map((e) => (
              <li key={e.key}>
                <span className={styles.mono}>{pathOf(e)}</span>
              </li>
            ))}
          </ul>
        </Disclosure>
      )}
      {otherEnvironments.length > 0 && (
        <p>
          {`Workspaces on other environments (${otherEnvironments.join(", ")}) are removed by the controller about a minute after their parent, once their environment is online.`}
        </p>
      )}
      {plan.skipped.length > 0 && (
        <>
          <p>{`${plural(plan.skipped.length, "selected agent")} won't be removed:`}</p>
          <ul className={styles.tree} aria-label="Not removed">
            {plan.skipped.map(({ entry, reason }) => (
              <li key={entry.key}>{`${entry.name} — ${reason}`}</li>
            ))}
          </ul>
        </>
      )}
    </ConfirmDialog>
  );
};
