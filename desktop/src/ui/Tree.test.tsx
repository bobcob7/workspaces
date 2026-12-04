import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState, type JSX } from "react";
import { describe, expect, it, vi } from "vitest";
import { ListRow } from "./List";
import { rangeBetween, Tree, type TreeNode, type TreeProps } from "./Tree";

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

  describe("multi-select", () => {
    const treeProps = (overrides: Partial<TreeProps<string>> = {}): TreeProps<string> => ({
      label: "Pages",
      nodes,
      expandedKeys: new Set<string>(),
      onToggle: vi.fn(),
      selectedKey: null,
      onSelect: vi.fn(),
      renderItem: (item) => <ListRow primary={item} />,
      ...overrides,
    });

    const multi = (checkedKeys: string[] = []) => ({
      checkedKeys: new Set(checkedKeys),
      onToggle: vi.fn(),
      onRange: vi.fn(),
    });

    // Mirrors the selection slice: a toggle moves the anchor, a range does not.
    const Anchored = ({
      props,
      checks,
      anchor = null,
    }: {
      props: TreeProps<string>;
      checks: ReturnType<typeof multi>;
      anchor?: string | null;
    }): JSX.Element => {
      const [anchorKey, setAnchorKey] = useState<string | null>(anchor);
      return (
        <Tree<string>
          {...props}
          multiSelect={{
            ...checks,
            anchorKey,
            onToggle: (key) => {
              checks.onToggle(key);
              setAnchorKey(key);
            },
          }}
        />
      );
    };

    it("describes a row by its hint only when it has one, and keeps the hint out of its name", () => {
      const renderHint: NonNullable<TreeProps<string>["renderHint"]> = (item) =>
        item === "Leaf" ? `hint for ${item}` : null;
      const { rerender } = render(
        <Tree<string> {...treeProps({ expandedKeys: new Set(["parent"]), multiSelect: multi([]), renderHint })} />,
      );
      const leaf = screen.getByRole("treeitem", { name: "Leaf" });
      expect(leaf).toHaveAccessibleName("Leaf");
      expect(leaf).toHaveAccessibleDescription("hint for Leaf");
      expect(screen.getByRole("treeitem", { name: "Parent" })).not.toHaveAttribute("aria-describedby");
      rerender(<Tree<string> {...treeProps({ expandedKeys: new Set(["parent"]), renderHint })} />);
      expect(screen.getByRole("treeitem", { name: "Leaf" })).not.toHaveAttribute("aria-describedby");
      expect(screen.queryByText("hint for Leaf")).not.toBeInTheDocument();
    });

    it("marks the tree multiselectable and each checked row selected", () => {
      render(<Tree<string> {...treeProps({ expandedKeys: new Set(["parent"]), multiSelect: multi(["leaf"]) })} />);
      expect(screen.getByRole("tree", { name: "Pages" })).toHaveAttribute("aria-multiselectable", "true");
      expect(screen.getByRole("treeitem", { name: "Leaf" })).toHaveAttribute("aria-selected", "true");
      expect(screen.getByRole("treeitem", { name: "Parent" })).toHaveAttribute("aria-selected", "false");
    });

    it("a click toggles the row and does not open it", async () => {
      const user = userEvent.setup();
      const onSelect = vi.fn();
      const onToggle = vi.fn();
      const checks = multi();
      render(<Tree<string> {...treeProps({ onSelect, onToggle, multiSelect: checks })} />);
      await user.click(screen.getByRole("treeitem", { name: "Parent" }));
      expect(checks.onToggle).toHaveBeenCalledWith("parent");
      expect(onSelect).not.toHaveBeenCalled();
      expect(onToggle).not.toHaveBeenCalled();
    });

    it("Space and Enter toggle the focused row", async () => {
      const user = userEvent.setup();
      const onSelect = vi.fn();
      const checks = multi();
      render(<Tree<string> {...treeProps({ onSelect, multiSelect: checks })} />);
      screen.getByRole("treeitem", { name: "Leaf" }).focus();
      await user.keyboard(" ");
      await user.keyboard("{Enter}");
      expect(checks.onToggle).toHaveBeenNthCalledWith(1, "leaf");
      expect(checks.onToggle).toHaveBeenNthCalledWith(2, "leaf");
      expect(onSelect).not.toHaveBeenCalled();
    });

    it("Space on the focused row sets the anchor for a later Shift-click", async () => {
      const user = userEvent.setup();
      const checks = multi();
      render(<Anchored props={treeProps({ expandedKeys: new Set(["parent"]) })} checks={checks} />);
      screen.getByRole("treeitem", { name: "Leaf" }).focus();
      await user.keyboard(" ");
      await user.keyboard("{Shift>}");
      await user.click(screen.getByRole("treeitem", { name: "Parent" }));
      await user.keyboard("{/Shift}");
      expect(checks.onRange).toHaveBeenCalledWith(["parent", "child-1", "child-2", "leaf"]);
    });

    it("Enter on the focused row sets the anchor for a later Shift-click", async () => {
      const user = userEvent.setup();
      const checks = multi();
      render(<Anchored props={treeProps({ expandedKeys: new Set(["parent"]) })} checks={checks} />);
      screen.getByRole("treeitem", { name: "Leaf" }).focus();
      await user.keyboard("{Enter}");
      await user.keyboard("{Shift>}");
      await user.click(screen.getByRole("treeitem", { name: "Parent" }));
      await user.keyboard("{/Shift}");
      expect(checks.onRange).toHaveBeenCalledWith(["parent", "child-1", "child-2", "leaf"]);
    });

    it("arrows move focus without selecting", async () => {
      const user = userEvent.setup();
      const onSelect = vi.fn();
      const checks = multi(["leaf"]);
      render(<Tree<string> {...treeProps({ expandedKeys: new Set(["parent"]), onSelect, multiSelect: checks })} />);
      screen.getByRole("treeitem", { name: "Parent" }).focus();
      await user.keyboard("{ArrowDown}");
      expect(screen.getByRole("treeitem", { name: "First child" })).toHaveFocus();
      expect(screen.getByRole("treeitem", { name: "First child" })).toHaveAttribute("tabIndex", "0");
      expect(screen.getByRole("treeitem", { name: "Leaf" })).toHaveAttribute("tabIndex", "-1");
      expect(onSelect).not.toHaveBeenCalled();
      expect(checks.onToggle).not.toHaveBeenCalled();
    });

    it("puts the check box before the chevron", () => {
      render(<Tree<string> {...treeProps({ expandedKeys: new Set(["parent"]), multiSelect: multi(["leaf"]) })} />);
      const leafRow = screen.getByRole("treeitem", { name: "Leaf" });
      expect(leafRow.firstElementChild?.querySelector("svg")).not.toBeNull();
    });

    it("shows the check glyph only on checked rows", () => {
      render(<Tree<string> {...treeProps({ expandedKeys: new Set(["parent"]), multiSelect: multi(["leaf"]) })} />);
      const checkBoxOf = (name: string) => screen.getByRole("treeitem", { name }).firstElementChild;
      expect(checkBoxOf("Leaf")?.querySelector("svg")).not.toBeNull();
      expect(checkBoxOf("First child")?.querySelector("svg")).toBeNull();
      expect(checkBoxOf("Leaf")).toHaveClass("checkOn");
      expect(checkBoxOf("First child")).not.toHaveClass("checkOn");
    });

    it("Shift-click selects the visible range from the last toggled row", async () => {
      const user = userEvent.setup();
      const checks = multi();
      render(<Anchored props={treeProps({  })} checks={checks} />);
      await user.click(screen.getByRole("treeitem", { name: "Parent" }));
      await user.keyboard("{Shift>}");
      await user.click(screen.getByRole("treeitem", { name: "Leaf" }));
      await user.keyboard("{/Shift}");
      expect(checks.onRange).toHaveBeenCalledWith(["parent", "leaf"]);
    });

    it("Shift-click leaves out visible rows beyond the clicked row", async () => {
      const user = userEvent.setup();
      const checks = multi();
      render(<Anchored props={treeProps({ expandedKeys: new Set(["parent"]) })} checks={checks} />);
      await user.click(screen.getByRole("treeitem", { name: "First child" }));
      await user.keyboard("{Shift>}");
      await user.click(screen.getByRole("treeitem", { name: "Second child" }));
      await user.keyboard("{/Shift}");
      expect(checks.onRange).toHaveBeenCalledWith(["child-1", "child-2"]);
    });

    it("two Shift-clicks in a row extend from the same anchor", async () => {
      const user = userEvent.setup();
      const checks = multi();
      render(<Anchored props={treeProps({ expandedKeys: new Set(["parent"]) })} checks={checks} />);
      await user.click(screen.getByRole("treeitem", { name: "First child" }));
      await user.keyboard("{Shift>}");
      await user.click(screen.getByRole("treeitem", { name: "Second child" }));
      await user.click(screen.getByRole("treeitem", { name: "Leaf" }));
      await user.keyboard("{/Shift}");
      expect(checks.onRange).toHaveBeenNthCalledWith(1, ["child-1", "child-2"]);
      expect(checks.onRange).toHaveBeenNthCalledWith(2, ["child-1", "child-2", "leaf"]);
    });

    it("with no anchor, Shift-click ranges from the selected row", async () => {
      const user = userEvent.setup();
      const checks = multi();
      render(<Tree<string> {...treeProps({ selectedKey: "leaf", multiSelect: { ...checks, anchorKey: null } })} />);
      await user.keyboard("{Shift>}");
      await user.click(screen.getByRole("treeitem", { name: "Parent" }));
      await user.keyboard("{/Shift}");
      expect(checks.onRange).toHaveBeenCalledWith(["parent", "leaf"]);
    });

    it("Shift-click uses the anchor it is given, and only the clicked row when there is none", async () => {
      const user = userEvent.setup();
      const checks = multi();
      const open = new Set(["parent"]);
      const { rerender } = render(<Tree<string> {...treeProps({ expandedKeys: open, multiSelect: { ...checks, anchorKey: "child-1" } })} />);
      await user.click(screen.getByRole("treeitem", { name: "Leaf" }));
      // The click above toggled (no Shift); the store then clears the selection and its anchor.
      rerender(<Tree<string> {...treeProps({ expandedKeys: open, multiSelect: { ...checks, anchorKey: null } })} />);
      await user.keyboard("{Shift>}");
      await user.click(screen.getByRole("treeitem", { name: "Second child" }));
      expect(checks.onRange).toHaveBeenLastCalledWith(["child-2"]);
      rerender(<Tree<string> {...treeProps({ expandedKeys: open, multiSelect: { ...checks, anchorKey: "parent" } })} />);
      await user.click(screen.getByRole("treeitem", { name: "Second child" }));
      await user.keyboard("{/Shift}");
      expect(checks.onRange).toHaveBeenLastCalledWith(["parent", "child-1", "child-2"]);
    });

    it("a Shift-click moves the tab stop to the clicked row", async () => {
      const user = userEvent.setup();
      const checks = multi();
      render(<Anchored props={treeProps()} checks={checks} />);
      await user.click(screen.getByRole("treeitem", { name: "Parent" }));
      await user.keyboard("{Shift>}");
      await user.click(screen.getByRole("treeitem", { name: "Leaf" }));
      await user.keyboard("{/Shift}");
      expect(screen.getByRole("treeitem", { name: "Leaf" })).toHaveAttribute("tabIndex", "0");
      expect(screen.getByRole("treeitem", { name: "Parent" })).toHaveAttribute("tabIndex", "-1");
    });

    it("collapsing the parent of the focused row moves the tab stop to that parent", async () => {
      const user = userEvent.setup();
      const checks = multi();
      const tall: readonly TreeNode<string>[] = [
        { key: "first", item: "First", children: [] },
        { key: "group", item: "Group", children: [{ key: "inner", item: "Inner", children: [] }] },
      ];
      const props = (expandedKeys: Set<string>) => treeProps({ nodes: tall, expandedKeys, multiSelect: checks });
      const { rerender } = render(<Tree<string> {...props(new Set(["group"]))} />);
      await user.click(screen.getByRole("treeitem", { name: "Inner" }));
      expect(screen.getByRole("treeitem", { name: "Inner" })).toHaveAttribute("tabIndex", "0");
      rerender(<Tree<string> {...props(new Set())} />);
      expect(screen.getByRole("treeitem", { name: "Group" })).toHaveAttribute("tabIndex", "0");
      expect(screen.getByRole("treeitem", { name: "First" })).toHaveAttribute("tabIndex", "-1");
    });

    it("Ctrl-click and ⌘-click toggle", async () => {
      const user = userEvent.setup();
      const onSelect = vi.fn();
      const checks = multi();
      render(<Tree<string> {...treeProps({ onSelect, multiSelect: checks })} />);
      await user.keyboard("{Control>}");
      await user.click(screen.getByRole("treeitem", { name: "Leaf" }));
      await user.keyboard("{/Control}");
      await user.keyboard("{Meta>}");
      await user.click(screen.getByRole("treeitem", { name: "Parent" }));
      await user.keyboard("{/Meta}");
      expect(checks.onToggle).toHaveBeenNthCalledWith(1, "leaf");
      expect(checks.onToggle).toHaveBeenNthCalledWith(2, "parent");
      expect(onSelect).not.toHaveBeenCalled();
    });

    it("outside multi-select, Ctrl-click and Shift-click call onModifierSelect, not onSelect", async () => {
      const user = userEvent.setup();
      const onSelect = vi.fn();
      const onModifierSelect = vi.fn();
      render(
        <Tree<string>
          {...treeProps({
            expandedKeys: new Set(["parent"]),
            selectedKey: "parent",
            onSelect,
            onModifierSelect,
          })}
        />,
      );
      await user.keyboard("{Control>}");
      await user.click(screen.getByRole("treeitem", { name: "Leaf" }));
      await user.keyboard("{/Control}");
      await user.keyboard("{Shift>}");
      await user.click(screen.getByRole("treeitem", { name: "Leaf" }));
      await user.keyboard("{/Shift}");
      expect(onModifierSelect).toHaveBeenNthCalledWith(1, "toggle", ["leaf"]);
      expect(onModifierSelect).toHaveBeenNthCalledWith(2, "range", ["parent", "child-1", "child-2", "leaf"]);
      expect(onSelect).not.toHaveBeenCalled();
    });

    it("outside multi-select, a ⌘-click calls onModifierSelect toggle, not onSelect", async () => {
      const user = userEvent.setup();
      const onSelect = vi.fn();
      const onModifierSelect = vi.fn();
      render(<Tree<string> {...treeProps({ onSelect, onModifierSelect })} />);
      await user.keyboard("{Meta>}");
      await user.click(screen.getByRole("treeitem", { name: "Leaf" }));
      await user.keyboard("{/Meta}");
      expect(onModifierSelect).toHaveBeenCalledTimes(1);
      expect(onModifierSelect).toHaveBeenCalledWith("toggle", ["leaf"]);
      expect(onSelect).not.toHaveBeenCalled();
    });

    it("outside multi-select without onModifierSelect, a Ctrl-click still selects", async () => {
      const user = userEvent.setup();
      const onSelect = vi.fn();
      render(<Tree<string> {...treeProps({ onSelect })} />);
      await user.keyboard("{Control>}");
      await user.click(screen.getByRole("treeitem", { name: "Leaf" }));
      await user.keyboard("{/Control}");
      expect(onSelect).toHaveBeenCalledWith("leaf");
    });

    it("outside multi-select without onModifierSelect, a Shift-click still selects", async () => {
      const user = userEvent.setup();
      const onSelect = vi.fn();
      render(<Tree<string> {...treeProps({ onSelect })} />);
      await user.keyboard("{Shift>}");
      await user.click(screen.getByRole("treeitem", { name: "Leaf" }));
      await user.keyboard("{/Shift}");
      expect(onSelect).toHaveBeenCalledWith("leaf");
    });

    it("rangeBetween works both ways and falls back to the clicked key", () => {
      const visible = ["a", "b", "c", "d"];
      expect(rangeBetween(visible, "a", "c")).toEqual(["a", "b", "c"]);
      expect(rangeBetween(visible, "d", "b")).toEqual(["b", "c", "d"]);
      expect(rangeBetween(visible, null, "c")).toEqual(["c"]);
      expect(rangeBetween(visible, "gone", "c")).toEqual(["c"]);
    });
  });
});
