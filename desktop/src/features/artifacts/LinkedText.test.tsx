import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { LinkedText } from "./LinkedText";

describe("LinkedText", () => {
  it("shows plain text unchanged", () => {
    renderWithStore(<LinkedText text="no references here" />, testStore());
    expect(screen.getByText("no references here")).toBeInTheDocument();
  });

  it("shows each @wiki: reference as a wiki chip among the text", () => {
    renderWithStore(<LinkedText text="see @wiki:local/notes and @wiki:wp-3f9a0c1d2e4b." />, testStore({ api: fakeApi() }));
    expect(screen.getByRole("button", { name: "@wiki:local/notes" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "@wiki:wp-3f9a0c1d2e4b" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "@wiki:local/notes" }).parentElement).toHaveTextContent("see @wiki:local/notes and");
  });

  it("leaves [[wikilinks]] in a message as text", () => {
    renderWithStore(<LinkedText text="[[notes]]" />, testStore());
    expect(screen.queryByRole("button")).toBeNull();
    expect(screen.getByText("[[notes]]")).toBeInTheDocument();
  });
});
