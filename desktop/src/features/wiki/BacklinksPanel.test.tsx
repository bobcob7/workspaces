import { fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { WikiBacklink, WikiOutgoingLink, WikiPageSummary } from "../../api";
import { testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { BacklinksPanel } from "./BacklinksPanel";

const summary = (id: string, title: string, scope: string): WikiPageSummary => ({
  id,
  scope,
  path: title.toLowerCase(),
  ref: `@wiki:${scope}/${title.toLowerCase()}`,
  title,
  tags: [],
  updated_at: "2026-11-30T12:00:00Z",
  etag: "e",
  stale: false,
});

const backlink = (page: WikiPageSummary, text: string, line: number): WikiBacklink => ({ page, kind: "wikilink", text, line });

const repoPage = summary("wp-a1", "Architecture", "repo:github.com/acme/app");
const infraPage = summary("wp-b2", "Runbooks", "project:infra");

const outgoingBroken: WikiOutgoingLink = {
  kind: "wikilink",
  text: "[[Missing page]]",
  line: 5,
  fragment: null,
  status: "broken",
  reason: "not_found",
  target: null,
};

describe("BacklinksPanel", () => {
  it("says so when no page links here", () => {
    renderWithStore(<BacklinksPanel backlinks={[]} outgoing={[]} />, testStore());
    expect(screen.getByText("No pages link here.")).toBeInTheDocument();
  });

  it("groups backlinks under the scope of the linking page", () => {
    const backlinks = [backlink(repoPage, "[[Release]]", 3), backlink(infraPage, "[[Runbooks]]", 7)];
    renderWithStore(<BacklinksPanel backlinks={backlinks} outgoing={[]} />, testStore());
    const repoGroup = screen.getByRole("group", { name: "repo:github.com/acme/app" });
    expect(within(repoGroup).getByRole("button", { name: "Architecture" })).toBeInTheDocument();
    expect(within(repoGroup).queryByRole("button", { name: "Runbooks" })).toBeNull();
    const infraGroup = screen.getByRole("group", { name: "project:infra" });
    expect(within(infraGroup).getByRole("button", { name: "Runbooks" })).toBeInTheDocument();
  });

  it("puts two backlinks from one scope in the same group", () => {
    const backlinks = [backlink(repoPage, "[[A]]", 3), backlink(infraPage, "[[B]]", 4), backlink(summary("wp-c3", "Release", "repo:github.com/acme/app"), "[[C]]", 9)];
    renderWithStore(<BacklinksPanel backlinks={backlinks} outgoing={[]} />, testStore());
    expect(screen.getAllByRole("group")).toHaveLength(2);
    expect(within(screen.getByRole("group", { name: "repo:github.com/acme/app" })).getAllByRole("listitem")).toHaveLength(2);
  });

  it("shows the linking text and line of each backlink", () => {
    renderWithStore(<BacklinksPanel backlinks={[backlink(repoPage, "[[Release]]", 12)]} outgoing={[]} />, testStore());
    expect(screen.getByText("[[Release]]")).toBeInTheDocument();
    expect(screen.getByText("line 12")).toBeInTheDocument();
  });

  it("lists the page's broken outgoing links", () => {
    renderWithStore(<BacklinksPanel backlinks={[]} outgoing={[outgoingBroken]} />, testStore());
    const broken = screen.getByRole("region", { name: "Broken links" });
    expect(within(broken).getByText("[[Missing page]]")).toBeInTheDocument();
    expect(within(broken).getByText("line 5")).toBeInTheDocument();
  });

  it("does not list resolved outgoing links as broken", () => {
    renderWithStore(<BacklinksPanel backlinks={[]} outgoing={[{ ...outgoingBroken, status: "ok" }]} />, testStore());
    expect(screen.queryByRole("region", { name: "Broken links" })).toBeNull();
  });

  it("opens the linking page when its title is pressed", () => {
    const store = testStore();
    renderWithStore(<BacklinksPanel backlinks={[backlink(repoPage, "[[Release]]", 3)]} outgoing={[]} />, store);
    fireEvent.click(screen.getByRole("button", { name: "Architecture" }));
    expect(store.getState().wiki.selected).toBe("wp-a1");
    expect(store.getState().wiki.mode).toBe("read");
  });
});
