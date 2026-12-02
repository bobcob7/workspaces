import type { WikiPageSummary } from "./wikiTypes";

/** A folder or page in the wiki tree. A page that is also a folder has both a page and children. */
export interface WikiTreeNode {
  readonly name: string;
  readonly path: string;
  readonly page: WikiPageSummary | null;
  readonly children: readonly WikiTreeNode[];
}

interface MutableNode {
  readonly name: string;
  readonly path: string;
  page: WikiPageSummary | null;
  readonly children: Map<string, MutableNode>;
}

const childAt = (level: Map<string, MutableNode>, name: string, path: string): MutableNode => {
  const existing = level.get(name);
  if (existing !== undefined) {
    return existing;
  }
  const created: MutableNode = { name, path, page: null, children: new Map() };
  level.set(name, created);
  return created;
};

const insert = (roots: Map<string, MutableNode>, page: WikiPageSummary): void => {
  let level = roots;
  let path = "";
  let node: MutableNode | null = null;
  for (const segment of page.path.split("/")) {
    path = path === "" ? segment : `${path}/${segment}`;
    node = childAt(level, segment, path);
    level = node.children;
  }
  if (node !== null) {
    node.page = page;
  }
};

const freeze = (node: MutableNode): WikiTreeNode => ({
  name: node.name,
  path: node.path,
  page: node.page,
  children: [...node.children.values()].map(freeze).sort((left, right) => left.name.localeCompare(right.name)),
});

/** The pages of one scope as a tree of folders and pages, siblings sorted by name. */
export const buildTree = (pages: readonly WikiPageSummary[]): readonly WikiTreeNode[] => {
  const roots = new Map<string, MutableNode>();
  for (const page of pages) {
    insert(roots, page);
  }
  return [...roots.values()].map(freeze).sort((left, right) => left.name.localeCompare(right.name));
};
