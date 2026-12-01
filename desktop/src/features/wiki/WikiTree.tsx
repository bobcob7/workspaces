import { useMemo, useState, type JSX } from "react";
import { useAppDispatch, useAppSelector } from "../../store";
import { buildTree, type WikiTreeNode } from "./tree";
import { pageSelected } from "./wikiSlice";
import styles from "./WikiTree.module.css";

const indentPerLevel = 14;

interface TreeItemProps {
  readonly node: WikiTreeNode;
  readonly depth: number;
  readonly selected: string | null;
  readonly collapsed: ReadonlySet<string>;
  readonly onToggle: (path: string) => void;
  readonly onPick: (id: string) => void;
}

/** A folder or page row, and the rows under it when it is open. */
const TreeItem = ({ node, depth, selected, collapsed, onToggle, onPick }: TreeItemProps): JSX.Element => {
  const isOpen = !collapsed.has(node.path);
  const hasChildren = node.children.length > 0;
  const page = node.page;
  const toggle = (): void => onToggle(node.path);
  return (
    <li>
      <div className={styles.row} style={{ paddingLeft: `${8 + depth * indentPerLevel}px` }}>
        {hasChildren && page !== null && (
          <button type="button" className={styles.toggle} aria-expanded={isOpen} aria-label={`Toggle ${node.name}`} onClick={toggle}>
            {isOpen ? "▾" : "▸"}
          </button>
        )}
        {page !== null && (
          <button
            type="button"
            className={styles.page}
            aria-current={page.id === selected ? "page" : undefined}
            onClick={() => onPick(page.id)}
          >
            {page.title}
          </button>
        )}
        {page === null && hasChildren && (
          <button type="button" className={styles.folder} aria-expanded={isOpen} onClick={toggle}>
            {node.name}
          </button>
        )}
        {page === null && !hasChildren && <span className={styles.folder}>{node.name}</span>}
      </div>
      {hasChildren && isOpen && (
        <ul className={styles.list}>
          {node.children.map((child) => (
            <TreeItem
              key={child.path}
              node={child}
              depth={depth + 1}
              selected={selected}
              collapsed={collapsed}
              onToggle={onToggle}
              onPick={onPick}
            />
          ))}
        </ul>
      )}
    </li>
  );
};

/** The scope's pages as a collapsible tree built from their paths. Picking a page shows it in the detail pane. */
export const WikiTree = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const scope = useAppSelector((s) => s.wiki.scope);
  const pages = useAppSelector((s) => (scope === null ? undefined : s.wiki.pagesByScope[scope]));
  const selected = useAppSelector((s) => s.wiki.selected);
  const [collapsed, setCollapsed] = useState<ReadonlySet<string>>(() => new Set());
  const tree = useMemo(() => buildTree(pages ?? []), [pages]);
  const toggle = (path: string): void => {
    setCollapsed((current) => {
      const next = new Set(current);
      if (next.has(path)) {
        next.delete(path);
      } else {
        next.add(path);
      }
      return next;
    });
  };
  if (pages === undefined) {
    return <p className={styles.status}>Loading pages...</p>;
  }
  if (pages.length === 0) {
    return <p className={styles.status}>No pages in this scope yet.</p>;
  }
  return (
    <nav aria-label="Pages">
      <ul className={styles.list}>
        {tree.map((node) => (
          <TreeItem
            key={node.path}
            node={node}
            depth={0}
            selected={selected}
            collapsed={collapsed}
            onToggle={toggle}
            onPick={(id) => dispatch(pageSelected(id))}
          />
        ))}
      </ul>
    </nav>
  );
};
