import { useId, useState, type JSX, type ReactNode } from "react";
import { CheckIcon, ChevronRightIcon } from "./icons";
import { useRovingFocus } from "./useRovingFocus";
import styles from "./List.module.css";

export interface TreeNode<T> {
  readonly key: string;
  readonly item: T;
  readonly children: readonly TreeNode<T>[];
}

export interface TreeMultiSelect {
  readonly checkedKeys: ReadonlySet<string>;
  /** The row Shift-click ranges from (the selection slice's anchor); without one, the selected row. */
  readonly anchorKey?: string | null;
  /** A click, Ctrl/⌘-click, Space or Enter on a row. */
  readonly onToggle: (key: string) => void;
  /** Shift-click: every visible key from the anchor to the clicked key, inclusive, in screen order. */
  readonly onRange: (keys: readonly string[]) => void;
}

export interface TreeProps<T> {
  readonly label: string;
  readonly nodes: readonly TreeNode<T>[];
  readonly expandedKeys: ReadonlySet<string>;
  readonly onToggle: (key: string, expanded: boolean) => void;
  readonly selectedKey: string | null;
  readonly onSelect: (key: string) => void;
  readonly renderItem: (item: T, state: { readonly selected: boolean; readonly level: number }) => ReactNode;
  /**
   * An optional line under the row's title, shown in multi-select only. It is not part of the row's accessible
   * name: the tree item is described by it (aria-describedby), and only when there is one.
   */
  readonly renderHint?: (item: T) => ReactNode;
  /** Turns rows into checkable items (aria-multiselectable); rows no longer call onSelect. */
  readonly multiSelect?: TreeMultiSelect;
  /** Without multiSelect: Ctrl/⌘-click ("toggle", [key]) or Shift-click ("range", keys from selectedKey to key). */
  readonly onModifierSelect?: (kind: "toggle" | "range", keys: readonly string[]) => void;
}

// Keys of the rows on screen, in order: a node's children appear only while it is expanded.
const visibleKeys = <T,>(nodes: readonly TreeNode<T>[], expandedKeys: ReadonlySet<string>): string[] =>
  nodes.flatMap((node) => [
    node.key,
    ...(node.children.length > 0 && expandedKeys.has(node.key) ? visibleKeys(node.children, expandedKeys) : []),
  ]);

/** `key` if it is on screen, else its deepest on-screen ancestor, else null. */
const nearestVisible = <T,>(nodes: readonly TreeNode<T>[], visible: readonly string[], key: string): string | null => {
  const path = (list: readonly TreeNode<T>[], trail: readonly string[]): readonly string[] | null => {
    for (const node of list) {
      if (node.key === key) {
        return [...trail, node.key];
      }
      const found = path(node.children, [...trail, node.key]);
      if (found !== null) {
        return found;
      }
    }
    return null;
  };
  const chain = path(nodes, []) ?? [];
  return chain.reduceRight<string | null>((found, k) => found ?? (visible.includes(k) ? k : null), null);
};

/** Visible keys from `from` to `to` inclusive, in screen order; [to] when from is null or not visible. */
export const rangeBetween = (
  visible: readonly string[],
  from: string | null,
  to: string,
): readonly string[] => {
  const start = from === null ? -1 : visible.indexOf(from);
  const end = visible.indexOf(to);
  if (start === -1 || end === -1) {
    return [to];
  }
  return visible.slice(Math.min(start, end), Math.max(start, end) + 1);
};

export const Tree = <T,>({
  label,
  nodes,
  expandedKeys,
  onToggle,
  selectedKey,
  onSelect,
  renderItem,
  renderHint,
  multiSelect,
  onModifierSelect,
}: TreeProps<T>): JSX.Element => {
  const baseId = useId();
  const visible = visibleKeys(nodes, expandedKeys);
  // In multi-select, focus is separate from the selection: arrows move it without selecting.
  const [focusKey, setFocusKey] = useState<string | null>(selectedKey);
  // If the focused row left the list (its parent collapsed), the tab stop moves to its nearest visible ancestor.
  const activeFocusKey = focusKey === null ? null : (nearestVisible(nodes, visible, focusKey) ?? null);
  const roving = useRovingFocus(visible, multiSelect ? activeFocusKey : selectedKey);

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
      const checked = multiSelect ? multiSelect.checkedKeys.has(node.key) : false;
      const selected = multiSelect ? checked : node.key === selectedKey;
      const groupId = `${baseId}-${nodePath}-group`;
      const labelId = `${baseId}-${nodePath}-label`;
      const hintId = `${baseId}-${nodePath}-hint`;
      const hint = multiSelect && renderHint ? renderHint(node.item) : null;
      const hasHint = hint !== null && hint !== undefined && hint !== false;
      const firstChildKey = node.children[0]?.key ?? null;
      return (
        <div key={node.key} role="none">
          <div
            role="treeitem"
            aria-level={level + 1}
            aria-expanded={hasChildren ? expanded : undefined}
            aria-selected={selected}
            aria-labelledby={labelId}
            aria-describedby={hasHint ? hintId : undefined}
            aria-owns={expanded ? groupId : undefined}
            tabIndex={roving.tabIndexFor(node.key)}
            ref={roving.register(node.key)}
            className={styles.option}
            style={{ paddingLeft: `calc(var(--space-3) + ${level} * var(--space-4))` }}
            onClick={(e) => {
              if (multiSelect) {
                if (e.shiftKey) {
                  multiSelect.onRange(rangeBetween(visible, multiSelect.anchorKey ?? selectedKey, node.key));
                  setFocusKey(node.key);
                  return;
                }
                multiSelect.onToggle(node.key);
                setFocusKey(node.key);
                return;
              }
              if (onModifierSelect && e.shiftKey) {
                onModifierSelect("range", rangeBetween(visible, selectedKey, node.key));
                return;
              }
              if (onModifierSelect && (e.ctrlKey || e.metaKey)) {
                onModifierSelect("toggle", [node.key]);
                return;
              }
              onSelect(node.key);
            }}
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
              if (next === null) {
                return;
              }
              if (!multiSelect) {
                onSelect(next);
                return;
              }
              if (e.key === "Enter" || e.key === " ") {
                multiSelect.onToggle(next);
                setFocusKey(next);
              } else {
                setFocusKey(next);
              }
            }}
          >
            {multiSelect ? (
              <span
                aria-hidden="true"
                className={checked ? `${styles.check} ${styles.checkOn}` : styles.check}
              >
                {checked ? <CheckIcon size={16} /> : null}
              </span>
            ) : null}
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
            <div className={styles.rowBody}>
              <div id={labelId} className={styles.rowMain}>
                {renderItem(node.item, { selected, level })}
              </div>
              {hasHint ? (
                <div id={hintId} className={styles.rowHint}>
                  {hint}
                </div>
              ) : null}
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
    <div
      role="tree"
      aria-label={label}
      aria-multiselectable={multiSelect ? "true" : undefined}
      className={styles.list}
    >
      {renderNodes(nodes, 0, null, "r")}
    </div>
  );
};
