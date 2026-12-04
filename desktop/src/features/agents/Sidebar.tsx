import { Button } from "@mui/material";
import { useEffect, useMemo, type JSX } from "react";
import type { Entry } from "../../api";
import { useAppDispatch, useAppSelector } from "../../store";
import { EmptyState } from "../../ui/EmptyState";
import { ListSkeleton } from "../../ui/ListSkeleton";
import { Tree, type TreeNode as UiTreeNode } from "../../ui/Tree";
import { useShortcut } from "../../ui/shortcuts";
import { useNow } from "../../ui/useNow";
import { dialogOpened, selected } from "../ui/uiSlice";
import {
  environmentFilterChanged,
  filtersCleared,
  hiddenShown,
  nodeToggled,
  queryChanged,
  statusFilterChanged,
} from "./agentsSlice";
import { BulkBar } from "./BulkBar";
import { BulkRemoveDialog } from "./BulkRemoveDialog";
import { EntryRow } from "./EntryRow";
import { FilterBar } from "./FilterBar";
import { hasOpenOverlay } from "./openOverlay";
import { SelectionHeader } from "./SelectionHeader";
import {
  removeConfirmClosed,
  removeConfirmOpened,
  runBulk,
  stopRequested,
  type BulkItemStatus,
} from "./bulkSlice";
import { eligibilityContext, planBulk, retainedKeys, subtreeKeys, treeOrder, withDescendants } from "./selection";
import {
  allSelected as selectAllKeys,
  keyToggled,
  rangeSelected,
  selectionCleared,
  selectionEnded,
  selectionPruned,
  selectionStarted,
} from "./selectionSlice";
import { attentionEntries, statusFilterOptions, type StatusFilter } from "./status";
import {
  autoExpandedKeys,
  buildForest,
  isFiltering,
  isOpen,
  matchesFilter,
  parentOf,
  type TreeFilter,
  type TreeNode,
} from "./tree";
import styles from "./Sidebar.module.css";

/** What one row of the tree shows: the agent, whether it matches the filter, and the parent it's listed under. */
export interface AgentRowItem {
  readonly entry: Entry;
  readonly match: boolean;
  readonly parentName: string | null;
  readonly parentEnvironment: string | null;
}

/** The parent's name, and the parent's environment when it differs from the agent's (ADR 0082). */
const parentFor = (entries: readonly Entry[], entry: Entry): Pick<AgentRowItem, "parentName" | "parentEnvironment"> => {
  const parent = parentOf(entries, entry);
  if (parent === undefined) {
    return { parentName: null, parentEnvironment: null };
  }
  return {
    parentName: parent.name,
    parentEnvironment: parent.environment !== entry.environment ? parent.environment : null,
  };
};

/** The filter-tree as the ui Tree's nodes: keys are the agents' keys, and the parent labels come from the list. */
const toUiNodes = (nodes: readonly TreeNode[], entries: readonly Entry[]): UiTreeNode<AgentRowItem>[] =>
  nodes.map((node) => ({
    key: node.entry.key,
    item: { entry: node.entry, match: node.match, ...parentFor(entries, node.entry) },
    children: toUiNodes(node.children, entries),
  }));

/** The keys of the nodes that show their children now. */
const openKeys = (nodes: readonly TreeNode[], expanded: Readonly<Record<string, boolean>>, auto: ReadonlySet<string>): Set<string> => {
  const keys = new Set<string>();
  const walk = (list: readonly TreeNode[]): void => {
    for (const node of list) {
      if (node.children.length > 0 && isOpen(node.entry.key, expanded, auto)) {
        keys.add(node.entry.key);
      }
      walk(node.children);
    }
  };
  walk(nodes);
  return keys;
};

/** The rows on screen, in order: a node's children appear only while it is expanded (the Tree's own rule). */
const visibleTreeRows = (
  nodes: readonly UiTreeNode<AgentRowItem>[],
  expanded: ReadonlySet<string>,
): UiTreeNode<AgentRowItem>[] =>
  nodes.flatMap((node) => [
    node,
    ...(node.children.length > 0 && expanded.has(node.key) ? visibleTreeRows(node.children, expanded) : []),
  ]);

/** The text under a checked parent: how many of its descendants are selected ("3 children selected", "2 of 3 children selected"). */
const selectionHintOf = (m: number, k: number): string | null => {
  if (m === 0) {
    return null;
  }
  if (k === m) {
    return `${m} ${m === 1 ? "child" : "children"} selected`;
  }
  return `${k} of ${m} children selected`;
};

/** `keys` and their descendants, with the last given key still last, so it stays the anchor for a Shift-click range. */
const expandedKeepingLast = (entries: readonly Entry[], keys: readonly string[]): string[] => {
  const all = withDescendants(entries, keys);
  const last = keys.at(-1);
  return last === undefined ? all : [...all.filter((key) => key !== last), last];
};

/** The filters in words, for the empty state's sentence. */
const describeFilters = (query: string, status: StatusFilter, environment: string | null): string => {
  const parts: string[] = [];
  if (query.trim() !== "") {
    parts.push(`Search "${query.trim()}"`);
  }
  if (status !== "all") {
    parts.push(`Status: ${statusFilterOptions.find((o) => o.value === status)?.label ?? status}`);
  }
  if (environment !== null) {
    parts.push(`Environment: ${environment === "local" ? "This machine" : environment}`);
  }
  return parts.join(" · ");
};

/** The Agents list: Needs input, the filter bar, and the tree of root agents (ADR 0058). */
export const Sidebar = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const allEntries = useAppSelector((s) => s.agents.entries);
  const environments = useAppSelector((s) => s.environments.items);
  const chosenEnvironment = useAppSelector((s) => s.agents.environmentFilter);
  const enrolled = useMemo(() => environments.filter((env) => env.state === "enrolled"), [environments]);
  // A choice whose environment was removed no longer filters.
  const environmentFilter =
    chosenEnvironment === "local" || enrolled.some((env) => env.name === chosenEnvironment) ? chosenEnvironment : null;
  const entries = useMemo(
    () => (environmentFilter === null ? allEntries : allEntries.filter((e) => e.environment === environmentFilter)),
    [allEntries, environmentFilter],
  );
  const loaded = useAppSelector((s) => s.agents.loaded);
  const selectedKey = useAppSelector((s) => s.ui.selectedKey);
  const query = useAppSelector((s) => s.agents.query);
  const statusFilter = useAppSelector((s) => s.agents.statusFilter);
  const showHidden = useAppSelector((s) => s.agents.showHidden);
  const expanded = useAppSelector((s) => s.agents.expanded);
  const filter = useMemo<TreeFilter>(
    () => ({ query, status: statusFilter, showHidden }),
    [query, statusFilter, showHidden],
  );
  const attention = useMemo(() => attentionEntries(entries), [entries]);
  const forest = useMemo(() => buildForest(entries, filter, selectedKey), [entries, filter, selectedKey]);
  const auto = useMemo(() => autoExpandedKeys(entries, filter, selectedKey), [entries, filter, selectedKey]);
  const uiForest = useMemo(() => toUiNodes(forest, entries), [forest, entries]);
  const expandedKeys = useMemo(() => openKeys(forest, expanded, auto), [forest, expanded, auto]);
  const attentionNodes = useMemo<UiTreeNode<AgentRowItem>[]>(
    () => attention.map((entry) => ({ key: entry.key, item: { entry, match: true, ...parentFor(entries, entry) }, children: [] })),
    [attention, entries],
  );
  const matchCount = useMemo(() => entries.filter((e) => matchesFilter(e, filter)).length, [entries, filter]);
  const hiddenCount = useMemo(() => entries.filter((e) => e.hidden).length, [entries]);
  const filtering = isFiltering(filter) || environmentFilter !== null;
  const selection = useAppSelector((s) => s.selection);
  const selectionActive = selection.active;
  const checkedKeys = useMemo(() => new Set(selection.keys), [selection.keys]);
  // Only the rows on screen can be selected; Select all takes the matching ones (dimmed context rows are left out).
  const visibleRows = useMemo(() => visibleTreeRows(uiForest, expandedKeys), [uiForest, expandedKeys]);
  const selectableAllKeys = useMemo(
    () => visibleRows.filter((row) => row.item.match).map((row) => row.key),
    [visibleRows],
  );
  // With nothing selectable, "all selected" would be vacuously true and offer Clear for an empty selection.
  const allMatchingSelected = selectableAllKeys.length > 0 && selectableAllKeys.every((key) => checkedKeys.has(key));
  // Bulk actions: the selection in screen order, planned over every entry (children on other environments included).
  const busy = useAppSelector((s) => s.agents.busy);
  const bulkRun = useAppSelector((s) => s.bulk.run);
  const confirmKeys = useAppSelector((s) => s.bulk.confirmKeys);
  // The clock is part of the context (offline reasons quote it), so it ticks while the selection sits idle.
  const now = useNow();
  const ctxFor = useMemo(
    () => eligibilityContext({ busy, environments, run: bulkRun, now }),
    [busy, environments, bulkRun, now],
  );
  // Tree order over every entry, so selected children that are hidden, filtered out or collapsed are planned too.
  const orderedSelected = useMemo(
    () => treeOrder(allEntries).filter((key) => checkedKeys.has(key)),
    [allEntries, checkedKeys],
  );
  const resumePlan = useMemo(() => planBulk("resume", allEntries, orderedSelected, ctxFor), [allEntries, orderedSelected, ctxFor]);
  const removePlan = useMemo(() => planBulk("remove", allEntries, orderedSelected, ctxFor), [allEntries, orderedSelected, ctxFor]);
  // Retry reopens the confirmation with exactly the failed and cancelled keys: no expansion here, because Retry does not add a parent's children.
  const confirmPlan = useMemo(
    () => planBulk("remove", allEntries, confirmKeys ?? [], ctxFor),
    [allEntries, confirmKeys, ctxFor],
  );
  // The status of each row in the run, so its row can show a spinner, a failed tag or not started.
  const bulkStatusByKey = useMemo(
    () => new Map<string, BulkItemStatus>((bulkRun?.items ?? []).map((item) => [item.key, item.status])),
    [bulkRun],
  );
  const bulkActionOf = bulkRun?.action;
  const visibleKeys = useMemo(() => visibleRows.map((row) => row.key), [visibleRows]);
  const selectedKeys = selection.keys;
  const visibleSet = useMemo(() => new Set(visibleKeys), [visibleKeys]);
  const notShown = useMemo(() => selectedKeys.filter((key) => !visibleSet.has(key)).length, [selectedKeys, visibleSet]);
  // The selected agents in tree order, for the bar's Selected agents panel.
  const selectedAgents = useMemo(() => {
    const byKey = new Map(allEntries.map((e) => [e.key, e] as const));
    return orderedSelected.flatMap((key) => {
      const entry = byKey.get(key);
      return entry === undefined
        ? []
        : [{ key, name: entry.name, parentName: parentOf(allEntries, entry)?.name ?? null, shown: visibleSet.has(key) }];
    });
  }, [allEntries, orderedSelected, visibleSet]);
  // A filter, a collapse or a refresh can take a selected row off screen: drop it, unless a selected ancestor that stays brought it in.
  useEffect(() => {
    if (selectionActive) {
      dispatch(selectionPruned(retainedKeys(allEntries, selectedKeys, visibleKeys)));
    }
  }, [dispatch, selectionActive, allEntries, selectedKeys, visibleKeys]);
  // How many of a checked row's descendants are selected, for its hint.
  const hintFor = (key: string): string | null => {
    if (!checkedKeys.has(key)) {
      return null;
    }
    const below = subtreeKeys(allEntries, key);
    return selectionHintOf(below.length, below.filter((k) => checkedKeys.has(k)).length);
  };
  const toggleKey = (key: string): void => {
    dispatch(keyToggled({ key, subtree: subtreeKeys(allEntries, key) }));
  };
  useShortcut(
    "Escape",
    () => {
      // Esc belongs to an open dialog or menu first.
      if (hasOpenOverlay()) {
        return;
      }
      dispatch(selectionEnded());
    },
    { enabled: selectionActive },
  );
  return (
    <nav className={styles.root} aria-label="Agents">
      {!loaded && allEntries.length === 0 && <ListSkeleton rows={6} lines={2} label="Loading agents" />}
      {loaded && allEntries.length === 0 && (
        <EmptyState
          title="No agents yet"
          action={
            <Button size="small" variant="contained" onClick={() => dispatch(dialogOpened("agent"))}>
              New agent…
            </Button>
          }
        >
          Start an agent or a shell in a new workspace.
        </EmptyState>
      )}
      {/* The filters apply to the whole list, so they come first, above Needs input (T38; impl-check.md deviation). */}
      {allEntries.length > 0 && (
        <FilterBar
          query={query}
          status={statusFilter}
          showHidden={showHidden}
          hiddenCount={hiddenCount}
          resultCount={matchCount}
          environments={enrolled}
          environmentFilter={environmentFilter}
          onEnvironmentChange={(name) => dispatch(environmentFilterChanged(name))}
          onQueryChange={(text) => dispatch(queryChanged(text))}
          onStatusChange={(value: StatusFilter) => dispatch(statusFilterChanged(value))}
          onShowHiddenChange={(value) => dispatch(hiddenShown(value))}
        />
      )}
      {attention.length > 0 && !selectionActive && (
        <section className={styles.group} aria-label="Needs input">
          <h2 id="agents-needs-input" className={styles.heading}>
            Needs input
            <span className={styles.count}>{attention.length}</span>
          </h2>
          <Tree
            label="Needs input"
            nodes={attentionNodes}
            expandedKeys={new Set<string>()}
            onToggle={() => undefined}
            selectedKey={selectedKey}
            onSelect={(key) => dispatch(selected(key))}
            renderItem={(item) => (
              <EntryRow
                entry={item.entry}
                parentName={item.parentName}
                parentEnvironment={item.parentEnvironment}
                bulkStatus={bulkStatusByKey.get(item.entry.key)}
                bulkAction={bulkActionOf}
              />
            )}
          />
        </section>
      )}
      {allEntries.length > 0 && (
        <>
          <section className={styles.group} aria-label="All agents">
            <h2 id="agents-all" className={styles.heading}>
              All agents
              <span className={styles.count}>{matchCount}</span>
              <SelectionHeader
                active={selectionActive}
                count={selection.keys.length}
                notShown={notShown}
                allSelected={allMatchingSelected}
                onStart={() => dispatch(selectionStarted([]))}
                onSelectAll={() => dispatch(selectAllKeys(withDescendants(allEntries, selectableAllKeys)))}
                onClear={() => dispatch(selectionCleared())}
                onDone={() => dispatch(selectionEnded())}
              />
            </h2>
            {uiForest.length > 0 ? (
              <Tree
                label="All agents"
                nodes={uiForest}
                expandedKeys={expandedKeys}
                onToggle={(key, open) => dispatch(nodeToggled({ key, open }))}
                selectedKey={selectedKey}
                onSelect={(key) => dispatch(selected(key))}
                multiSelect={
                  selectionActive
                    ? {
                        checkedKeys,
                        anchorKey: selection.anchor,
                        onToggle: toggleKey,
                        onRange: (keys) => dispatch(rangeSelected(withDescendants(allEntries, keys))),
                      }
                    : undefined
                }
                onModifierSelect={selectionActive ? undefined : (_kind, keys) => dispatch(selectionStarted(expandedKeepingLast(allEntries, keys)))}
                renderHint={(item) => hintFor(item.entry.key)}
                renderItem={(item) => (
                  <EntryRow
                    entry={item.entry}
                    muted={!item.match}
                    parentName={item.parentEnvironment === null ? null : item.parentName}
                    parentEnvironment={item.parentEnvironment}
                    bulkStatus={bulkStatusByKey.get(item.entry.key)}
                    bulkAction={bulkActionOf}
                  />
                )}
              />
            ) : filtering ? (
              <EmptyState
                title="No agents match"
                action={
                  <Button size="small" onClick={() => dispatch(filtersCleared())}>
                    Clear filters
                  </Button>
                }
              >
                {describeFilters(query, statusFilter, environmentFilter)}
              </EmptyState>
            ) : (
              <EmptyState
                title="Every agent is hidden"
                action={
                  <Button size="small" onClick={() => dispatch(hiddenShown(true))}>
                    Show hidden
                  </Button>
                }
              />
            )}
          </section>
          {selectionActive || (bulkRun !== null && !bulkRun.finished) ? (
            <BulkBar
              selectedCount={orderedSelected.length}
              selectedAgents={selectedAgents}
              onToggleSelected={toggleKey}
              resumePlan={resumePlan}
              removePlan={removePlan}
              run={bulkRun}
              onResume={() => void dispatch(runBulk({ plan: resumePlan }))}
              onRemove={() => dispatch(removeConfirmOpened(orderedSelected))}
              onStop={() => dispatch(stopRequested())}
            />
          ) : null}
          <BulkRemoveDialog
            plan={confirmPlan}
            entries={allEntries}
            open={confirmKeys !== null}
            onClose={() => dispatch(removeConfirmClosed())}
            onConfirm={() => {
              dispatch(removeConfirmClosed());
              void dispatch(runBulk({ plan: confirmPlan }));
            }}
          />
        </>
      )}
    </nav>
  );
};
