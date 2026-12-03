import { useState, type JSX } from "react";
import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Card } from "./Card";
import { DataTable } from "./DataTable";
import { SearchField } from "./SearchField";

const SearchHarness = ({ initial = "", onChange }: { readonly initial?: string; readonly onChange?: (v: string) => void }): JSX.Element => {
  const [value, setValue] = useState(initial);
  return (
    <SearchField
      label="Search agents"
      value={value}
      onChange={(next) => {
        setValue(next);
        onChange?.(next);
      }}
    />
  );
};

describe("SearchField", () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it("is a named search box", () => {
    render(<SearchHarness />);
    expect(screen.getByRole("searchbox", { name: "Search agents" })).toBeInTheDocument();
  });

  it("clears on Escape when it has text", async () => {
    const user = userEvent.setup();
    render(<SearchHarness initial="build" />);
    const box = screen.getByRole("searchbox", { name: "Search agents" });
    box.focus();
    await user.keyboard("{Escape}");
    expect(box).toHaveValue("");
  });

  it("shows a Clear search button only when there is text, and it clears", async () => {
    const user = userEvent.setup();
    render(<SearchHarness initial="build" />);
    await user.click(screen.getByRole("button", { name: "Clear search" }));
    expect(screen.getByRole("searchbox", { name: "Search agents" })).toHaveValue("");
    expect(screen.queryByRole("button", { name: "Clear search" })).not.toBeInTheDocument();
  });

  it("focuses the field on / when slashFocus is set", async () => {
    const user = userEvent.setup();
    render(<SearchField label="Search agents" value="" onChange={() => {}} slashFocus />);
    await user.keyboard("/");
    expect(screen.getByRole("searchbox", { name: "Search agents" })).toHaveFocus();
  });

  it("does not take / while the user is typing in another field", async () => {
    const user = userEvent.setup();
    render(
      <>
        <input aria-label="Other" />
        <SearchField label="Search agents" value="" onChange={() => {}} slashFocus />
      </>,
    );
    const other = screen.getByRole("textbox", { name: "Other" });
    await user.click(other);
    await user.keyboard("/");
    expect(other).toHaveValue("/");
    expect(screen.getByRole("searchbox", { name: "Search agents" })).not.toHaveFocus();
  });

  it("does not take / while focus is inside the terminal", async () => {
    const user = userEvent.setup();
    render(
      <>
        <div className="xterm">
          <div tabIndex={0} data-testid="terminal" />
        </div>
        <SearchField label="Search agents" value="" onChange={() => {}} slashFocus />
      </>,
    );
    const terminal = screen.getByTestId("terminal");
    terminal.focus();
    await user.keyboard("/");
    expect(terminal).toHaveFocus();
    expect(screen.getByRole("searchbox", { name: "Search agents" })).not.toHaveFocus();
  });

  it("does not take / when Ctrl, Alt or Meta is held", async () => {
    const user = userEvent.setup();
    render(<SearchField label="Search agents" value="" onChange={() => {}} slashFocus />);
    document.body.focus();
    await user.keyboard("{Control>}/{/Control}");
    expect(screen.getByRole("searchbox", { name: "Search agents" })).not.toHaveFocus();
  });

  it("debounces onChange: nothing before 150ms, then the typed text once", () => {
    vi.useFakeTimers();
    const onChange = vi.fn();
    render(<SearchHarness onChange={onChange} />);
    const box = screen.getByRole("searchbox", { name: "Search agents" });
    fireEvent.change(box, { target: { value: "ab" } });
    vi.advanceTimersByTime(149);
    expect(onChange).not.toHaveBeenCalled();
    vi.advanceTimersByTime(1);
    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange).toHaveBeenCalledWith("ab");
  });

  it("restarts the pause on each keystroke, so a burst reports only its last text", () => {
    vi.useFakeTimers();
    const onChange = vi.fn();
    render(<SearchHarness onChange={onChange} />);
    const box = screen.getByRole("searchbox", { name: "Search agents" });
    fireEvent.change(box, { target: { value: "a" } });
    vi.advanceTimersByTime(100);
    fireEvent.change(box, { target: { value: "ab" } });
    vi.advanceTimersByTime(100);
    expect(onChange).not.toHaveBeenCalled();
    vi.advanceTimersByTime(50);
    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange).toHaveBeenCalledWith("ab");
  });

  it("announces the result count with the singular noun for one", () => {
    render(<SearchField label="Search agents" value="" onChange={() => {}} resultCount={1} resultNoun={["agent", "agents"]} />);
    expect(screen.getByRole("status")).toHaveTextContent(/^1 agent$/);
  });

  it("announces the result count with the plural noun for three", () => {
    render(<SearchField label="Search agents" value="" onChange={() => {}} resultCount={3} resultNoun={["agent", "agents"]} />);
    expect(screen.getByRole("status")).toHaveTextContent(/^3 agents$/);
  });

  it("announces no status when no result count is given", () => {
    render(<SearchField label="Search agents" value="" onChange={() => {}} />);
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
  });
});

describe("Card", () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it("gives its title a level-2 heading", () => {
    render(<Card title="Schedule">body</Card>);
    expect(screen.getByRole("heading", { level: 2, name: "Schedule" })).toBeInTheDocument();
  });

  it("renders actions beside the title", () => {
    render(
      <Card title="Schedule" actions={<button type="button">Edit schedule</button>}>
        body
      </Card>,
    );
    expect(screen.getByRole("button", { name: "Edit schedule" })).toBeInTheDocument();
  });

  it("renders no heading without a title", () => {
    render(<Card>body</Card>);
    expect(screen.queryByRole("heading")).not.toBeInTheDocument();
    expect(screen.getByText("body")).toBeInTheDocument();
  });
});

interface Row {
  readonly id: string;
  readonly name: string;
  readonly count: number;
}

const rows: readonly Row[] = [
  { id: "a", name: "Build", count: 2 },
  { id: "b", name: "Review", count: 5 },
];

const columns = [
  { key: "name", header: "Name", render: (row: Row) => row.name },
  { key: "count", header: "Count", render: (row: Row) => row.count, numeric: true },
];

describe("DataTable", () => {
  it("is named by its label and has one header per column", () => {
    render(<DataTable label="Agents" columns={columns} rows={rows} rowKey={(row) => row.id} />);
    const table = screen.getByRole("table", { name: "Agents" });
    expect(within(table).getAllByRole("columnheader")).toHaveLength(2);
    expect(within(table).getByRole("columnheader", { name: "Name" })).toBeInTheDocument();
  });

  it("renders a row per item and a cell per column", () => {
    render(<DataTable label="Agents" columns={columns} rows={rows} rowKey={(row) => row.id} />);
    const table = screen.getByRole("table", { name: "Agents" });
    expect(within(table).getAllByRole("row")).toHaveLength(3);
    expect(within(table).getByRole("cell", { name: "Review" })).toBeInTheDocument();
  });

  it("marks each cell with its header for the phone layout", () => {
    render(<DataTable label="Agents" columns={columns} rows={rows} rowKey={(row) => row.id} />);
    expect(screen.getByRole("cell", { name: "5" })).toHaveAttribute("data-label", "Count");
  });

  it("shows the empty content in place of the body when there are no rows", () => {
    render(<DataTable label="Agents" columns={columns} rows={[]} rowKey={(row) => row.id} empty="No agents yet" />);
    expect(screen.getByText("No agents yet")).toBeInTheDocument();
    expect(screen.getAllByRole("row")).toHaveLength(2);
    expect(screen.getByText("No agents yet").closest("td")).toHaveAttribute("colspan", String(columns.length));
  });

  it("hides the empty content when there are rows", () => {
    render(<DataTable label="Agents" columns={columns} rows={rows} rowKey={(row) => row.id} empty="No agents yet" />);
    expect(screen.queryByText("No agents yet")).not.toBeInTheDocument();
  });
});
