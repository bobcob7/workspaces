import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { WikiPageSummary } from "../../api";
import { fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { wikiReducer } from "../wiki/wikiSlice";
import { LinkedText } from "./LinkedText";

const wikiPage = (id: string, path: string, title: string): WikiPageSummary => ({
  id,
  scope: "local",
  path,
  ref: `@wiki:local/${path}`,
  title,
  tags: [],
  updated_at: "2026-11-30T12:00:00Z",
  etag: "e",
  stale: false,
});

describe("LinkedText", () => {
  it("shows plain text unchanged", () => {
    renderWithStore(<LinkedText text="no references here" />, testStore());
    expect(screen.getByText("no references here")).toBeInTheDocument();
  });

  it("shows each @wiki: reference as a wiki chip among the text, named by its page title", () => {
    const pages = [wikiPage("wp-111111111111", "notes", "Notes"), wikiPage("wp-3f9a0c1d2e4b", "plans", "Plans")];
    const wiki = { ...wikiReducer(undefined, { type: "@@test/init" }), pagesByScope: { local: pages } };
    renderWithStore(
      <LinkedText text="see @wiki:local/notes and @wiki:wp-3f9a0c1d2e4b." />,
      testStore({ api: fakeApi(), state: { wiki } }),
    );
    expect(screen.getByRole("button", { name: "Open wiki page Notes" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Open wiki page Plans" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /@wiki:|wp-/ })).toBeNull();
    expect(screen.getByRole("button", { name: "Open wiki page Notes" }).parentElement).toHaveTextContent("see Open wiki page Notes and");
  });

  it("leaves [[wikilinks]] in a message as text", () => {
    renderWithStore(<LinkedText text="[[notes]]" />, testStore());
    expect(screen.queryByRole("button")).toBeNull();
    expect(screen.getByText("[[notes]]")).toBeInTheDocument();
  });
});
