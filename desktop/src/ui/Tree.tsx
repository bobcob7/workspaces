import { useId, type JSX, type ReactNode } from "react";
import { ChevronRightIcon } from "./icons";
import { useRovingFocus } from "./useRovingFocus";
import styles from "./List.module.css";

export interface TreeNode<T> {
  readonly key: string;
  readonly item: T;
  readonly children: readonly TreeNode<T>[];
}

export interface TreeProps<T> {
  readonly label: string;
  readonly nodes: readonly TreeNode<T>[];
  readonly expandedKeys: ReadonlySet<string>;
  readonly onToggle: (key: string, expanded: boolean) => void;
  readonly selectedKey: string | null;
  readonly onSelect: (key: string) => void;
  readonly renderItem: (item: T, state: { readonly selected: boolean; readonly level: number }) => ReactNode;
}

// Keys of the rows on screen, in order: a node's children appear only while it is expanded.
const visibleKeys = <T,>(nodes: readonly TreeNode<T>[], expandedKeys: ReadonlySet<string>): string[] =>
  nodes.flatMap((node) => [
    node.key,
    ...(node.children.length > 0 && expandedKeys.has(node.key) ? visibleKeys(node.children, expandedKeys) : []),
  ]);

export const Tree = <T,>({
  label,
  nodes,
  expandedKeys,
  onToggle,
  selectedKey,
  onSelect,
  renderItem,
}: TreeProps<T>): JSX.Element => {
  const baseId = useId();
  const roving = useRovingFocus(visibleKeys(nodes, expandedKeys), selectedKey);

  const renderNodes = (
    siblings: readonly TreeNode<T>[],
    level: number,
    parentKey: string | null,
    path: string,
  ): JSX.Element[] =>
    siblings.map((node, index) => {
      const nodePath = `${path}.${index}`;
      const hasChildren = node.children.length > 0;
      const expanded = hasChildren && expandedKeys.has(node.key);
      const selected = node.key === selectedKey;
      const groupId = `${baseId}-${nodePath}-group`;
      const labelId = `${baseId}-${nodePath}-label`;
      const firstChildKey = node.children[0]?.key ?? null;
      return (
        <div key={node.key} role="none">
          <div
            role="treeitem"
            aria-level={level + 1}
            aria-expanded={hasChildren ? expanded : undefined}
            aria-selected={selected}
            aria-labelledby={labelId}
            aria-owns={expanded ? groupId : undefined}
            tabIndex={roving.tabIndexFor(node.key)}
            ref={roving.register(node.key)}
            className={styles.option}
            style={{ paddingLeft: `calc(var(--space-3) + ${level} * var(--space-4))` }}
            onClick={() => onSelect(node.key)}
            onKeyDown={(e) => {
              // Keys typed in a control inside the row (a button, a field) are not tree keys.
              if (e.target !== e.currentTarget) {
                return;
              }
              const next = roving.onKeyDown(e, {
                // ← collapses an open parent; otherwise it moves focus to the parent.
                ArrowLeft: () => {
                  if (expanded) {
                    onToggle(node.key, false);
                    return null;
                  }
                  return parentKey;
                },
                // → expands a closed parent; on an open parent it moves focus to the first child.
                ArrowRight: () => {
                  if (hasChildren && !expanded) {
                    onToggle(node.key, true);
                    return null;
                  }
                  return expanded ? firstChildKey : null;
                },
              });
              if (next !== null) {
                onSelect(next);
              }
            }}
          >
            <span
              aria-hidden="true"
              className={expanded ? `${styles.chevron} ${styles.chevronOpen}` : styles.chevron}
              onClick={(e) => {
                // A mouse click on the chevron opens or closes the node without selecting it.
                if (!hasChildren) {
                  return;
                }
                e.stopPropagation();
                onToggle(node.key, !expanded);
              }}
            >
              {hasChildren ? <ChevronRightIcon /> : null}
            </span>
            <div id={labelId} className={styles.rowMain}>
              {renderItem(node.item, { selected, level })}
            </div>
          </div>
          {expanded ? (
            <div role="group" id={groupId}>
              {renderNodes(node.children, level + 1, node.key, nodePath)}
            </div>
          ) : null}
        </div>
      );
    });

  return (
    <div role="tree" aria-label={label} className={styles.list}>
      {renderNodes(nodes, 0, null, "r")}
    </div>
  );
};
