import { Button } from "@mui/material";
import { useMemo, useState, type JSX } from "react";
import { useAppDispatch, useAppSelector } from "../../store";
import { EmptyState } from "../../ui/EmptyState";
import { ListSkeleton } from "../../ui/ListSkeleton";
import { Tree, type TreeNode } from "../../ui/Tree";
import { buildTree, type WikiTreeNode } from "./tree";
import { pageSelected, wikiModeChosen } from "./wikiSlice";
import styles from "./WikiTree.module.css";

const folderKeyPrefix = "folder:";

/** A row's key: the page's id, or the path of a folder that is not a page. */
const keyOf = (node: WikiTreeNode): string => node.page?.id ?? `${folderKeyPrefix}${node.path}`;

const toTreeNodes = (nodes: readonly WikiTreeNode[]): readonly TreeNode<WikiTreeNode>[] =>
  nodes.map((node) => ({ key: keyOf(node), item: node, children: toTreeNodes(node.children) }));

/** The keys of every node with children: the rows that can open and close. */
const parentKeys = (nodes: readonly WikiTreeNode[]): readonly string[] =>
  nodes.flatMap((node) => (node.children.length > 0 ? [keyOf(node), ...parentKeys(node.children)] : []));

/**
 * The scope's pages as a tree built from their paths. Folders start open; a page opens in the detail pane when picked.
 * Folder rows only open and close (the chevron, ← and →), so moving focus over a folder changes nothing.
 */
export const WikiTree = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const scope = useAppSelector((s) => s.wiki.scope);
  const pages = useAppSelector((s) => (scope === null ? undefined : s.wiki.pagesByScope[scope]));
  const selected = useAppSelector((s) => s.wiki.selected);
  const [collapsed, setCollapsed] = useState<ReadonlySet<string>>(() => new Set());
  const tree = useMemo(() => buildTree(pages ?? []), [pages]);
  const nodes = useMemo(() => toTreeNodes(tree), [tree]);
  const expandedKeys = useMemo(() => new Set(parentKeys(tree).filter((key) => !collapsed.has(key))), [tree, collapsed]);
  const onToggle = (key: string, expanded: boolean): void => {
    setCollapsed((current) => {
      const next = new Set(current);
      if (expanded) {
        next.delete(key);
      } else {
        next.add(key);
      }
      return next;
    });
  };
  if (pages === undefined) {
    return <ListSkeleton label="Loading pages" />;
  }
  if (pages.length === 0) {
    return (
      <EmptyState
        title="No pages in this scope yet"
        action={
          <Button variant="contained" size="small" onClick={() => dispatch(wikiModeChosen("new"))}>
            New page…
          </Button>
        }
      >
        Start the first page in this scope.
      </EmptyState>
    );
  }
  return (
    <Tree
      label="Pages"
      nodes={nodes}
      expandedKeys={expandedKeys}
      onToggle={onToggle}
      selectedKey={selected}
      onSelect={(key) => {
        if (!key.startsWith(folderKeyPrefix)) {
          dispatch(pageSelected(key));
        }
      }}
      renderItem={(node) => <span className={node.page === null ? styles.folder : styles.page}>{node.page?.title ?? node.name}</span>}
    />
  );
};
