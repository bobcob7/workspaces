import { useState } from "react";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { InlineEditor } from "./InlineEditor";
import { InlinePanel } from "./InlinePanel";

describe("InlinePanel", () => {
  it("renders nothing while closed", () => {
    const { container } = render(
      <InlinePanel open={false} title="Add repo" submitLabel="Add" onSubmit={vi.fn()} onCancel={vi.fn()}>
        <input aria-label="URL" />
      </InlinePanel>,
    );
    expect(container).toBeEmptyDOMElement();
  });

  it("submits on Enter in a single-line field", async () => {
    const user = userEvent.setup();
    const onSubmit = vi.fn();
    render(
      <InlinePanel open title="Add repo" submitLabel="Add" onSubmit={onSubmit} onCancel={vi.fn()}>
        <label>
          URL <input />
        </label>
      </InlinePanel>,
    );
    await user.type(screen.getByLabelText("URL"), "https://example.com/r.git{Enter}");
    expect(onSubmit).toHaveBeenCalledTimes(1);
  });

  it("cancels on Esc", async () => {
    const user = userEvent.setup();
    const onCancel = vi.fn();
    const onSubmit = vi.fn();
    render(
      <InlinePanel open title="Add repo" submitLabel="Add" onSubmit={onSubmit} onCancel={onCancel}>
        <input aria-label="URL" />
      </InlinePanel>,
    );
    await user.click(screen.getByLabelText("URL"));
    await user.keyboard("{Escape}");
    expect(onCancel).toHaveBeenCalledTimes(1);
    expect(onSubmit).not.toHaveBeenCalled();
  });

  it("blocks Esc and disables Cancel while busy", async () => {
    const user = userEvent.setup();
    const onCancel = vi.fn();
    render(
      <InlinePanel open busy title="Add repo" submitLabel="Add" onSubmit={vi.fn()} onCancel={onCancel}>
        <input aria-label="URL" />
      </InlinePanel>,
    );
    await user.click(screen.getByLabelText("URL"));
    await user.keyboard("{Escape}");
    expect(onCancel).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "Cancel" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Add" })).toBeDisabled();
    expect(screen.getByRole("progressbar")).toBeInTheDocument();
  });

  it("shows the error as an alert above the footer", () => {
    render(
      <InlinePanel open title="Add repo" submitLabel="Add" error="Clone failed" onSubmit={vi.fn()} onCancel={vi.fn()}>
        <input aria-label="URL" />
      </InlinePanel>,
    );
    expect(screen.getByRole("alert")).toHaveTextContent("Clone failed");
  });

  it("names the form by its title", () => {
    render(
      <InlinePanel open title="Move page" submitLabel="Move" onSubmit={vi.fn()} onCancel={vi.fn()}>
        <input aria-label="Parent" />
      </InlinePanel>,
    );
    expect(screen.getByRole("form", { name: "Move page" })).toBeInTheDocument();
  });
});

describe("InlineEditor", () => {
  it("saves on Enter with the typed text", async () => {
    const user = userEvent.setup();
    const onSave = vi.fn().mockResolvedValue(undefined);
    render(<InlineEditor value="fix-login" label="Name" onSave={onSave} />);
    const field = screen.getByRole("textbox", { name: "Name" });
    await user.clear(field);
    await user.type(field, "fix-auth{Enter}");
    expect(onSave).toHaveBeenCalledWith("fix-auth");
  });

  it("reverts on Esc, calls onCancel and does not save", async () => {
    const user = userEvent.setup();
    const onSave = vi.fn().mockResolvedValue(undefined);
    const onCancel = vi.fn();
    render(<InlineEditor value="fix-login" label="Name" onSave={onSave} onCancel={onCancel} />);
    const field = screen.getByRole("textbox", { name: "Name" });
    await user.clear(field);
    await user.type(field, "changed");
    await user.keyboard("{Escape}");
    expect(field).toHaveValue("fix-login");
    expect(onCancel).toHaveBeenCalledTimes(1);
    expect(onSave).not.toHaveBeenCalled();
  });

  it("saves when the field loses focus", async () => {
    const user = userEvent.setup();
    const onSave = vi.fn().mockResolvedValue(undefined);
    render(
      <>
        <InlineEditor value="old" label="Name" onSave={onSave} />
        <button type="button">Elsewhere</button>
      </>,
    );
    const field = screen.getByRole("textbox", { name: "Name" });
    await user.clear(field);
    await user.type(field, "new");
    await user.click(screen.getByRole("button", { name: "Elsewhere" }));
    expect(onSave).toHaveBeenCalledWith("new");
  });

  it("does not save when validate fails and marks the field aria-invalid", async () => {
    const user = userEvent.setup();
    const onSave = vi.fn().mockResolvedValue(undefined);
    render(
      <InlineEditor
        value="abc"
        label="Name"
        onSave={onSave}
        validate={(v) => (v.trim() === "" ? "Enter a name." : null)}
      />,
    );
    const field = screen.getByRole("textbox", { name: "Name" });
    await user.clear(field);
    await user.keyboard("{Enter}");
    expect(onSave).not.toHaveBeenCalled();
    expect(field).toHaveAttribute("aria-invalid", "true");
    expect(screen.getByText("Enter a name.")).toBeInTheDocument();
  });

  it("keeps edit mode with the error text when the save is rejected", async () => {
    const user = userEvent.setup();
    const onSave = vi.fn().mockRejectedValue(new Error("Name is taken"));
    render(<InlineEditor value="old" label="Name" onSave={onSave} />);
    const field = screen.getByRole("textbox", { name: "Name" });
    await user.clear(field);
    await user.type(field, "taken{Enter}");
    expect(await screen.findByText("Name is taken")).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Name" })).toHaveValue("taken");
    expect(screen.getByRole("textbox", { name: "Name" })).toHaveAttribute("aria-invalid", "true");
  });

  it("shows Saved after a successful save once the parent takes the new value", async () => {
    const user = userEvent.setup();
    const Parent = () => {
      const [value, setValue] = useState("old");
      return (
        <InlineEditor
          value={value}
          label="Name"
          onSave={async (v) => {
            setValue(v);
          }}
        />
      );
    };
    render(<Parent />);
    const field = screen.getByRole("textbox", { name: "Name" });
    await user.clear(field);
    await user.type(field, "new{Enter}");
    expect(await screen.findByText("Saved")).toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole("textbox", { name: "Name" })).toHaveValue("new"));
  });

  it("in multiline, Enter adds a line and Mod+Enter saves", async () => {
    const user = userEvent.setup();
    const onSave = vi.fn().mockResolvedValue(undefined);
    render(<InlineEditor value="line" label="Note" multiline onSave={onSave} />);
    const field = screen.getByRole("textbox", { name: "Note" });
    await user.click(field);
    await user.keyboard("{End}{Enter}");
    expect(onSave).not.toHaveBeenCalled();
    await user.keyboard("more{Control>}{Enter}{/Control}");
    expect(onSave).toHaveBeenCalledWith("line\nmore");
  });
});
