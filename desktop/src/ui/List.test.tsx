import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { List, ListRow } from "./List";

interface Fruit {
  readonly id: string;
  readonly name: string;
}

const fruits: readonly Fruit[] = [
  { id: "a", name: "Apple" },
  { id: "b", name: "Banana" },
  { id: "c", name: "Cherry" },
];

const renderList = (selectedKey: string | null, onSelect = vi.fn(), extra: Partial<Parameters<typeof List<Fruit>>[0]> = {}) => {
  const view = render(
    <List<Fruit>
      label="Fruit"
      items={fruits}
      getKey={(fruit) => fruit.id}
      selectedKey={selectedKey}
      onSelect={onSelect}
      renderItem={(fruit) => <ListRow primary={fruit.name} />}
      {...extra}
    />,
  );
  return { ...view, onSelect };
};

describe("List", () => {
  it("is a listbox named by its label with one option per item", () => {
    renderList("a");
    const listbox = screen.getByRole("listbox", { name: "Fruit" });
    expect(within(listbox).getAllByRole("option")).toHaveLength(3);
  });

  it("puts the selected option in the tab order and keeps the others out of it", () => {
    renderList("b");
    expect(screen.getByRole("option", { name: "Banana" })).toHaveAttribute("tabindex", "0");
    expect(screen.getByRole("option", { name: "Apple" })).toHaveAttribute("tabindex", "-1");
    expect(screen.getByRole("option", { name: "Cherry" })).toHaveAttribute("tabindex", "-1");
  });

  it("gives one tab stop, the first option, when nothing is selected", () => {
    renderList(null);
    const stops = screen.getAllByRole("option").filter((option) => option.getAttribute("tabindex") === "0");
    expect(stops).toHaveLength(1);
    expect(stops[0]).toHaveTextContent("Apple");
  });

  it("marks only the selected option with aria-selected true", () => {
    renderList("c");
    expect(screen.getByRole("option", { name: "Cherry" })).toHaveAttribute("aria-selected", "true");
    expect(screen.getByRole("option", { name: "Apple" })).toHaveAttribute("aria-selected", "false");
  });

  it("selects the next option and moves focus to it on ArrowDown", async () => {
    const user = userEvent.setup();
    const { onSelect } = renderList("a");
    screen.getByRole("option", { name: "Apple" }).focus();
    await user.keyboard("{ArrowDown}");
    expect(onSelect).toHaveBeenCalledWith("b");
    expect(screen.getByRole("option", { name: "Banana" })).toHaveFocus();
  });

  it("selects the previous option on ArrowUp", async () => {
    const user = userEvent.setup();
    const { onSelect } = renderList("c");
    screen.getByRole("option", { name: "Cherry" }).focus();
    await user.keyboard("{ArrowUp}");
    expect(onSelect).toHaveBeenCalledWith("b");
  });

  it("moves to the last option on End and to the first on Home", async () => {
    const user = userEvent.setup();
    const { onSelect } = renderList("b");
    screen.getByRole("option", { name: "Banana" }).focus();
    await user.keyboard("{End}");
    expect(onSelect).toHaveBeenLastCalledWith("c");
    await user.keyboard("{Home}");
    expect(onSelect).toHaveBeenLastCalledWith("a");
  });

  it("selects the focused option on Enter", async () => {
    const user = userEvent.setup();
    const { onSelect } = renderList("a");
    screen.getByRole("option", { name: "Apple" }).focus();
    await user.keyboard("{Enter}");
    expect(onSelect).toHaveBeenCalledWith("a");
  });

  it("selects the focused option on Space", async () => {
    const user = userEvent.setup();
    const { onSelect } = renderList("a");
    screen.getByRole("option", { name: "Apple" }).focus();
    await user.keyboard(" ");
    expect(onSelect).toHaveBeenCalledWith("a");
  });

  it("selects an option on click", async () => {
    const user = userEvent.setup();
    const { onSelect } = renderList("a");
    await user.click(screen.getByRole("option", { name: "Cherry" }));
    expect(onSelect).toHaveBeenCalledWith("c");
  });

  it("leaves Enter inside a control in a row to that control", async () => {
    const user = userEvent.setup();
    const onPress = vi.fn();
    render(
      <List<Fruit>
        label="Fruit"
        items={fruits}
        getKey={(fruit) => fruit.id}
        selectedKey="a"
        onSelect={vi.fn()}
        renderItem={(fruit) => (
          <>
            <ListRow primary={fruit.name} />
            <button type="button" onClick={onPress}>
              Open {fruit.name}
            </button>
          </>
        )}
      />,
    );
    screen.getByRole("button", { name: "Open Apple" }).focus();
    await user.keyboard("{Enter}");
    expect(onPress).toHaveBeenCalledTimes(1);
  });

  it("puts each group's options under a heading naming the group", () => {
    renderList("a", vi.fn(), {
      groups: [
        { id: "red", label: "Red", keys: ["c"] },
        { id: "yellow", label: "Yellow", keys: ["a", "b"] },
      ],
    });
    expect(screen.getByRole("group", { name: "Yellow" })).toHaveTextContent("Apple");
    expect(screen.getByRole("group", { name: "Red" })).toHaveTextContent("Cherry");
  });

  it("moves through options in group order with the arrow keys", async () => {
    const user = userEvent.setup();
    const { onSelect } = renderList("a", vi.fn(), {
      groups: [
        { id: "red", label: "Red", keys: ["c"] },
        { id: "yellow", label: "Yellow", keys: ["a", "b"] },
      ],
    });
    screen.getByRole("option", { name: "Apple" }).focus();
    await user.keyboard("{ArrowDown}");
    expect(onSelect).toHaveBeenLastCalledWith("b");
  });

  it("shows the empty content instead of an empty listbox when there are no items", () => {
    render(
      <List<Fruit>
        label="Fruit"
        items={[]}
        getKey={(fruit) => fruit.id}
        selectedKey={null}
        onSelect={vi.fn()}
        renderItem={(fruit) => <ListRow primary={fruit.name} />}
        empty={<p>No fruit yet.</p>}
      />,
    );
    expect(screen.getByText("No fruit yet.")).toBeInTheDocument();
    expect(screen.queryByRole("listbox")).not.toBeInTheDocument();
  });

  it("never sets aria-current on a row", () => {
    const { container } = renderList("a");
    expect(container.querySelector("[aria-current]")).toBeNull();
  });
});

describe("ListRow", () => {
  it("shows the primary text, secondary text and trailing content", () => {
    render(<ListRow primary="Apple" secondary="Red fruit" trailing={<span>3 days</span>} />);
    expect(screen.getByText("Apple")).toBeInTheDocument();
    expect(screen.getByText("Red fruit")).toBeInTheDocument();
    expect(screen.getByText("3 days")).toBeInTheDocument();
  });

  it("draws the footer in the text column, after the secondary text and outside the trailing slot", () => {
    render(<ListRow primary="Apple" secondary="Red fruit" footer={<span>half eaten</span>} trailing={<span>3 days</span>} />);
    const secondary = screen.getByText("Red fruit");
    const footer = screen.getByText("half eaten");
    expect(footer.parentElement?.parentElement).toBe(secondary.parentElement);
    expect(secondary.compareDocumentPosition(footer) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(screen.getByText("3 days").parentElement).not.toContainElement(footer);
  });
});
