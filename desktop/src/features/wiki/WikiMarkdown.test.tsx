import { fireEvent, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import mermaid from "mermaid";
import { api } from "../../api";
import type { WikiOutgoingLink, WikiPageSummary } from "../../api";
import { testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { WikiMarkdown } from "./WikiMarkdown";

vi.mock("mermaid", () => ({
  default: {
    initialize: vi.fn(),
    render: vi.fn(async () => ({ svg: "<svg>flow</svg>" })),
  },
}));

const deploy: WikiPageSummary = {
  id: "wp-3f9a0c1d2e4b",
  scope: "project:infra",
  path: "runbooks/deploy",
  ref: "@wiki:project:infra/runbooks/deploy",
  title: "Deploy runbook",
  tags: [],
  updated_at: "2026-11-30T12:00:00Z",
  etag: "e",
  stale: false,
};

const outgoing: readonly WikiOutgoingLink[] = [
  { kind: "wikilink", text: "[[runbooks/deploy|Deploy]]", line: 1, fragment: null, status: "ok", reason: null, target: deploy },
  { kind: "wikilink", text: "[[Old steps]]", line: 2, fragment: null, status: "broken", reason: "not_found", target: null },
  { kind: "markdown", text: "[Go testing](wiki:global/go/testing)", line: 3, fragment: null, status: "unknown", reason: "scope_unavailable", target: null },
];

describe("WikiMarkdown", () => {
  it("renders headings and text", () => {
    renderWithStore(<WikiMarkdown source={"# Runbook\n\nBody text."} outgoing={[]} />, testStore());
    expect(screen.getByRole("heading", { name: "Runbook" })).toBeInTheDocument();
    expect(screen.getByText("Body text.")).toBeInTheDocument();
  });

  it("drops raw HTML instead of rendering it", () => {
    const { container } = renderWithStore(<WikiMarkdown source={"before <b>bold</b> after"} outgoing={[]} />, testStore());
    expect(container.querySelector("b")).toBeNull();
    expect(container.textContent).not.toContain("<b>");
    expect(container).toHaveTextContent("before");
  });

  it("opens a linked page in the app, not in the browser", () => {
    const openExternal = vi.spyOn(api, "openExternal").mockResolvedValue(undefined);
    const store = testStore();
    renderWithStore(<WikiMarkdown source="See [[runbooks/deploy|Deploy]]." outgoing={outgoing} />, store);
    fireEvent.click(screen.getByRole("link", { name: "Deploy" }));
    expect(store.getState().wiki.selected).toBe("wp-3f9a0c1d2e4b");
    expect(store.getState().ui.section).toBe("wiki");
    expect(openExternal).not.toHaveBeenCalled();
  });

  it("shows a broken link as a broken span", () => {
    const { container } = renderWithStore(<WikiMarkdown source="Look at [[Old steps]]." outgoing={outgoing} />, testStore());
    expect(container.querySelector("span.broken")).toHaveTextContent("[[Old steps]]");
  });

  it("shows a link to an unavailable scope as its text", () => {
    renderWithStore(<WikiMarkdown source="[Go testing](wiki:global/go/testing)" outgoing={outgoing} />, testStore());
    expect(screen.queryByRole("link", { name: "Go testing" })).toBeNull();
    expect(screen.getByText("Go testing")).toBeInTheDocument();
  });

  it("does not link a hand-written ws-wiki link, nor open it in the browser", () => {
    const openExternal = vi.spyOn(api, "openExternal").mockResolvedValue(undefined);
    const { container } = renderWithStore(<WikiMarkdown source="[x](ws-wiki:wp-3f9a0c1d2e4b)" outgoing={[]} />, testStore());
    expect(container.querySelector("a")).toBeNull();
    expect(screen.queryByRole("link")).toBeNull();
    const text = screen.getByText("x");
    expect(text.tagName).toBe("SPAN");
    fireEvent.click(text);
    expect(openExternal).not.toHaveBeenCalled();
  });

  it("opens an external link in the browser", async () => {
    const openExternal = vi.spyOn(api, "openExternal").mockResolvedValue(undefined);
    renderWithStore(<WikiMarkdown source="[docs](https://example.com/docs)" outgoing={[]} />, testStore());
    fireEvent.click(screen.getByRole("link", { name: "docs" }));
    await waitFor(() => expect(openExternal).toHaveBeenCalledWith("https://example.com/docs"));
  });

  it("does not load an image, and shows its alt text and URL", () => {
    const { container } = renderWithStore(<WikiMarkdown source="![logo](https://example.com/logo.png)" outgoing={[]} />, testStore());
    expect(container.querySelector("img")).toBeNull();
    expect(screen.getByText("[image: logo](https://example.com/logo.png)")).toBeInTheDocument();
  });

  it("draws a Mermaid block as a diagram", async () => {
    renderWithStore(<WikiMarkdown source={"```mermaid\nflowchart LR\n  A --> B\n```"} outgoing={[]} />, testStore());
    expect(await screen.findByRole("img", { name: /^Diagram/ })).toBeInTheDocument();
    expect(mermaid.render).toHaveBeenCalledWith(expect.any(String), "flowchart LR\n  A --> B");
  });
});
