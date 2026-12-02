import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { ListRow } from "./List";
import { Tree, type TreeNode } from "./Tree";

const nodes: readonly TreeNode<string>[] = [
  {
    key: "parent",
    item: "Parent",
    children: [
      { key: "child-1", item: "First child", children: [] },
      { key: "child-2", item: "Second child", children: [] },
    ],
  },
  { key: "leaf", item: "Leaf", children: [] },
];

const renderTree = (
  { expanded = new Set<string>(), selectedKey = null as string | null } = {},
  onToggle = vi.fn(),
  onSelect = vi.fn(),
) => {
  render(
    <Tree<string>
      label="Pages"
      nodes={nodes}
      expandedKeys={expanded}
      onToggle={onToggle}
      selectedKey={selectedKey}
      onSelect={onSelect}
      renderItem={(item) => <ListRow primary={item} />}
    />,
  );
  return { onToggle, onSelect };
};

describe("Tree", () => {
  it("is a tree named by its label with a treeitem per visible node", () => {
    renderTree();
    const tree = screen.getByRole("tree", { name: "Pages" });
    expect(within(tree).getAllByRole("treeitem")).toHaveLength(2);
  });

  it("hides children until their parent is expanded", () => {
    renderTree({ expanded: new Set(["parent"]) });
    expect(screen.getByRole("treeitem", { name: "First child" })).toBeInTheDocument();
    expect(screen.getByRole("group")).toContainElement(screen.getByRole("treeitem", { name: "Second child" }));
  });

  it("gives one tab stop: the selected node, else the first", () => {
    renderTree({ selectedKey: "leaf" });
    expect(screen.getByRole("treeitem", { name: "Leaf" })).toHaveAttribute("tabindex", "0");
    expect(screen.getByRole("treeitem", { name: "Parent" })).toHaveAttribute("tabindex", "-1");
  });

  it("sets aria-level from the depth of each node", () => {
    renderTree({ expanded: new Set(["parent"]) });
    expect(screen.getByRole("treeitem", { name: "Parent" })).toHaveAttribute("aria-level", "1");
    expect(screen.getByRole("treeitem", { name: "First child" })).toHaveAttribute("aria-level", "2");
  });

  it("sets aria-expanded only on parents", () => {
    renderTree({ expanded: new Set(["parent"]) });
    expect(screen.getByRole("treeitem", { name: "Parent" })).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByRole("treeitem", { name: "Leaf" })).not.toHaveAttribute("aria-expanded");
    expect(screen.getByRole("treeitem", { name: "First child" })).not.toHaveAttribute("aria-expanded");
  });

  it("marks only the selected node with aria-selected true", () => {
    renderTree({ selectedKey: "leaf" });
    expect(screen.getByRole("treeitem", { name: "Leaf" })).toHaveAttribute("aria-selected", "true");
    expect(screen.getByRole("treeitem", { name: "Parent" })).toHaveAttribute("aria-selected", "false");
  });

  it("expands a collapsed parent on ArrowRight", async () => {
    const user = userEvent.setup();
    const { onToggle } = renderTree();
    screen.getByRole("treeitem", { name: "Parent" }).focus();
    await user.keyboard("{ArrowRight}");
    expect(onToggle).toHaveBeenCalledWith("parent", true);
  });

  it("moves focus to the first child on ArrowRight of an open parent", async () => {
    const user = userEvent.setup();
    renderTree({ expanded: new Set(["parent"]) });
    screen.getByRole("treeitem", { name: "Parent" }).focus();
    await user.keyboard("{ArrowRight}");
    expect(screen.getByRole("treeitem", { name: "First child" })).toHaveFocus();
  });

  it("collapses an open parent on ArrowLeft", async () => {
    const user = userEvent.setup();
    const { onToggle } = renderTree({ expanded: new Set(["parent"]) });
    screen.getByRole("treeitem", { name: "Parent" }).focus();
    await user.keyboard("{ArrowLeft}");
    expect(onToggle).toHaveBeenCalledWith("parent", false);
  });

  it("moves focus from a child to its parent on ArrowLeft", async () => {
    const user = userEvent.setup();
    const { onSelect } = renderTree({ expanded: new Set(["parent"]) });
    screen.getByRole("treeitem", { name: "Second child" }).focus();
    await user.keyboard("{ArrowLeft}");
    expect(onSelect).toHaveBeenLastCalledWith("parent");
    expect(screen.getByRole("treeitem", { name: "Parent" })).toHaveFocus();
  });

  it("moves focus down the visible rows on ArrowDown and selects the row it lands on", async () => {
    const user = userEvent.setup();
    const { onSelect } = renderTree({ expanded: new Set(["parent"]) });
    screen.getByRole("treeitem", { name: "Parent" }).focus();
    await user.keyboard("{ArrowDown}");
    expect(onSelect).toHaveBeenCalledWith("child-1");
    expect(screen.getByRole("treeitem", { name: "First child" })).toHaveFocus();
  });

  it("selects the focused node on Enter", async () => {
    const user = userEvent.setup();
    const { onSelect } = renderTree();
    screen.getByRole("treeitem", { name: "Leaf" }).focus();
    await user.keyboard("{Enter}");
    expect(onSelect).toHaveBeenCalledWith("leaf");
  });

  it("opens a parent when its chevron is clicked, without selecting it", async () => {
    const user = userEvent.setup();
    const { onToggle, onSelect } = renderTree();
    const parent = screen.getByRole("treeitem", { name: "Parent" });
    await user.click(parent.querySelector("span[aria-hidden='true']") as HTMLElement);
    expect(onToggle).toHaveBeenCalledWith("parent", true);
    expect(onSelect).not.toHaveBeenCalled();
  });

  it("never sets aria-current on a node", () => {
    const { container } = render(
      <Tree<string>
        label="Pages"
        nodes={nodes}
        expandedKeys={new Set(["parent"])}
        onToggle={vi.fn()}
        selectedKey="parent"
        onSelect={vi.fn()}
        renderItem={(item) => <ListRow primary={item} />}
      />,
    );
    expect(container.querySelector("[aria-current]")).toBeNull();
  });
});
