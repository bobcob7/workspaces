import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { WikiGraphNode, WikiGraphResult } from "../../api";
import { fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import styles from "./WikiGraph.module.css";
import { WikiGraph } from "./WikiGraph";
import { wikiPageGraphChosen } from "./wikiSlice";

const node = (id: string, title: string, overrides: Partial<WikiGraphNode> = {}): WikiGraphNode => ({
  id,
  scope: "local",
  path: title.toLowerCase(),
  title,
  tags: [],
  degree: 1,
  missing: false,
  ...overrides,
});

const graph = (overrides: Partial<WikiGraphResult> = {}): WikiGraphResult => ({
  nodes: [node("wp-1", "Architecture"), node("wp-2", "Release"), node("wp-3", "Ideas", { scope: "repo:github.com/acme/app" })],
  edges: [
    { from: "wp-1", to: "wp-2", kind: "wikilink", count: 1 },
    { from: "wp-2", to: "missing:local/Old", kind: "wikilink", count: 1 },
  ],
  truncated: false,
  warnings: [],
  ...overrides,
});

const graphApi = (value: WikiGraphResult) => fakeApi({ wikiGraph: vi.fn(async () => value) });

const classesOf = (element: Element): string[] => (element.getAttribute("class") ?? "").split(" ");

/** The drawing, once the graph has loaded: its nodes are named inside it, not in the text list. */
const drawing = async (): Promise<HTMLElement> => {
  await waitFor(() => expect(document.querySelector(`svg.${styles.svg}`)).not.toBeNull());
  return document.querySelector(`svg.${styles.svg}`) as HTMLElement;
};

/** Picks an option of an MUI select by its label. */
const choose = (label: string, option: string): void => {
  fireEvent.mouseDown(screen.getByRole("combobox", { name: label }));
  fireEvent.click(screen.getByRole("option", { name: option }));
};

describe("WikiGraph", () => {
  it("draws the whole-wiki graph when no page is the root", async () => {
    renderWithStore(<WikiGraph />, testStore({ api: graphApi(graph()) }));
    expect(await screen.findByRole("heading", { name: "Whole-wiki graph" })).toBeInTheDocument();
    expect(screen.queryByLabelText("Depth")).toBeNull();
  });

  it("asks for the graph of the root page at the chosen depth", async () => {
    const api = graphApi(graph());
    const store = testStore({ api });
    renderWithStore(<WikiGraph />, store);
    store.dispatch(wikiPageGraphChosen("wp-1"));
    await waitFor(() => expect(api.wikiGraph).toHaveBeenCalledWith(null, "wp-1", 1, null, null));
    expect(await screen.findByRole("heading", { name: "Page graph" })).toBeInTheDocument();
  });

  it("asks again at a new depth", async () => {
    const api = graphApi(graph());
    const store = testStore({ api });
    renderWithStore(<WikiGraph />, store);
    store.dispatch(wikiPageGraphChosen("wp-1"));
    await screen.findByRole("heading", { name: "Page graph" });
    choose("Depth", "3");
    await waitFor(() => expect(api.wikiGraph).toHaveBeenCalledWith(null, "wp-1", 3, null, null));
  });

  it("shows the whole wiki or the root page in the Graph of select", async () => {
    const store = testStore({ api: graphApi(graph()) });
    renderWithStore(<WikiGraph />, store);
    store.dispatch(wikiPageGraphChosen("wp-1"));
    await screen.findByRole("heading", { name: "Page graph" });
    expect(screen.getByRole("combobox", { name: "Graph of" })).toHaveTextContent("Architecture");
    choose("Graph of", "Whole wiki");
    expect(store.getState().wiki.graphRoot).toBeNull();
    expect(screen.queryByRole("combobox", { name: "Depth" })).toBeNull();
  });

  it("draws a node for each page, named by its title", async () => {
    renderWithStore(<WikiGraph />, testStore({ api: graphApi(graph()) }));
    const svg = await drawing();
    expect(within(svg).getByRole("button", { name: "Architecture" })).toBeInTheDocument();
    expect(within(svg).getByRole("button", { name: "Release" })).toBeInTheDocument();
  });

  it("draws a missing target as a node that cannot be opened", async () => {
    const value = graph({ nodes: [node("wp-1", "Architecture"), node("missing:local/Old", "Old", { missing: true })] });
    renderWithStore(<WikiGraph />, testStore({ api: graphApi(value) }));
    const svg = await drawing();
    expect(within(svg).queryByRole("button", { name: "Old" })).toBeNull();
    expect(within(svg).getByText("Old")).toBeInTheDocument();
    expect(svg.querySelector(`.${styles.missing}`)).not.toBeNull();
  });

  it("opens a page when its node is clicked", async () => {
    const store = testStore({ api: graphApi(graph()) });
    renderWithStore(<WikiGraph />, store);
    fireEvent.click(within(await drawing()).getByRole("button", { name: "Release" }));
    expect(store.getState().wiki.selected).toBe("wp-2");
    expect(store.getState().wiki.mode).toBe("read");
  });

  it("does not open a missing target when it is clicked", async () => {
    const value = graph({ nodes: [node("wp-1", "Architecture"), node("missing:local/Old", "Old", { missing: true })] });
    const store = testStore({ api: graphApi(value) });
    renderWithStore(<WikiGraph />, store);
    fireEvent.click(within(await drawing()).getByText("Old"));
    expect(store.getState().wiki.selected).toBeNull();
  });

  it("opens a page when its node is activated from the keyboard", async () => {
    const store = testStore({ api: graphApi(graph()) });
    renderWithStore(<WikiGraph />, store);
    fireEvent.keyDown(within(await drawing()).getByRole("button", { name: "Release" }), { key: "Enter" });
    expect(store.getState().wiki.selected).toBe("wp-2");
  });

  it("opens a page when its node is activated with the space bar", async () => {
    const store = testStore({ api: graphApi(graph()) });
    renderWithStore(<WikiGraph />, store);
    fireEvent.keyDown(within(await drawing()).getByRole("button", { name: "Release" }), { key: " " });
    expect(store.getState().wiki.selected).toBe("wp-2");
  });

  it("lists every page with its scope and link count as the text alternative", async () => {
    const store = testStore({ api: graphApi(graph()) });
    renderWithStore(<WikiGraph />, store);
    const list = await screen.findByRole("list", { name: "Graph pages" });
    const items = within(list).getAllByRole("listitem");
    expect(items.map((item) => item.querySelector("button, span")?.textContent)).toEqual(["Architecture", "Release", "Ideas"]);
    expect(items.map((item) => item.querySelector("span:last-child")?.textContent)).toEqual([
      "local · 1 link",
      "local · 2 links",
      "repo:github.com/acme/app · 0 links",
    ]);
    fireEvent.click(within(list).getByRole("button", { name: "Release" }));
    expect(store.getState().wiki.selected).toBe("wp-2");
  });

  it("names each scope kind in the legend, with its shape", async () => {
    renderWithStore(<WikiGraph />, testStore({ api: graphApi(graph()) }));
    const legend = await screen.findByLabelText("Legend");
    for (const word of ["Repo", "Project", "Local", "Global"]) {
      expect(within(legend).getByText(word)).toBeInTheDocument();
    }
  });

  it("colours each node by its scope kind", async () => {
    const value = graph({
      nodes: [
        node("wp-1", "Repo page", { scope: "repo:github.com/acme/app" }),
        node("wp-2", "Project page", { scope: "project:alpha" }),
        node("wp-3", "Local page", { scope: "local" }),
        node("wp-4", "Global page", { scope: "global" }),
      ],
      edges: [],
    });
    renderWithStore(<WikiGraph />, testStore({ api: graphApi(value) }));
    const svg = await drawing();
    const repo = within(svg).getByRole("button", { name: "Repo page" });
    const project = within(svg).getByRole("button", { name: "Project page" });
    const local = within(svg).getByRole("button", { name: "Local page" });
    const global = within(svg).getByRole("button", { name: "Global page" });
    expect(repo).toHaveAttribute("data-kind", "repo");
    expect(project).toHaveAttribute("data-kind", "project");
    expect(local).toHaveAttribute("data-kind", "local");
    expect(global).toHaveAttribute("data-kind", "global");
    expect(classesOf(repo)).toContain(styles.repo);
    expect(classesOf(project)).toContain(styles.project);
    expect(classesOf(local)).toContain(styles.local);
    expect(classesOf(global)).toContain(styles.global);
    const classes = new Set([repo, project, local, global].map((element) => element.getAttribute("class")));
    expect(classes.size).toBe(4);
  });

  it("says how many pages a truncated graph shows", async () => {
    renderWithStore(<WikiGraph />, testStore({ api: graphApi(graph({ truncated: true })) }));
    expect(await screen.findByText("Showing the 3 most linked pages")).toBeInTheDocument();
  });

  it("does not say a complete graph is truncated", async () => {
    renderWithStore(<WikiGraph />, testStore({ api: graphApi(graph()) }));
    await screen.findByRole("heading", { name: "Whole-wiki graph" });
    expect(screen.queryByText(/most linked pages/)).toBeNull();
  });

  it("says so when there are no pages", async () => {
    renderWithStore(<WikiGraph />, testStore({ api: graphApi(graph({ nodes: [], edges: [] })) }));
    expect(await screen.findByText("No pages to graph.")).toBeInTheDocument();
  });

  it("zooms in and back to the natural size, never smaller", async () => {
    const { container } = renderWithStore(<WikiGraph />, testStore({ api: graphApi(graph()) }));
    await screen.findByRole("heading", { name: "Whole-wiki graph" });
    const drawnWidth = () => container.querySelector(`svg.${styles.svg}`)?.getAttribute("width");
    expect(drawnWidth()).toBe("800");
    fireEvent.click(screen.getByRole("button", { name: "Zoom in" }));
    expect(drawnWidth()).toBe("1000");
    fireEvent.click(screen.getByRole("button", { name: "Zoom out" }));
    fireEvent.click(screen.getByRole("button", { name: "Zoom out" }));
    expect(drawnWidth()).toBe("800");
    fireEvent.click(screen.getByRole("button", { name: "Zoom in" }));
    fireEvent.click(screen.getByRole("button", { name: "Reset zoom" }));
    expect(drawnWidth()).toBe("800");
  });

  it("draws the graph as an SVG with a viewBox at its natural size", async () => {
    const { container } = renderWithStore(<WikiGraph />, testStore({ api: graphApi(graph()) }));
    await screen.findByRole("heading", { name: "Whole-wiki graph" });
    const svg = container.querySelector(`svg.${styles.svg}`);
    expect(svg?.getAttribute("viewBox")).toBe("0 0 800 600");
    expect(svg?.getAttribute("height")).toBe("600");
    expect(container.querySelectorAll('svg g[role="button"]')).toHaveLength(3);
  });

  it("scrolls the drawing inside its own container", async () => {
    const { container } = renderWithStore(<WikiGraph />, testStore({ api: graphApi(graph()) }));
    await screen.findByRole("heading", { name: "Whole-wiki graph" });
    expect(container.querySelector(`svg.${styles.svg}`)?.parentElement).toHaveClass(styles.viewport ?? "");
  });

  it("gives each node a 40px touch target around its dot", async () => {
    const { container } = renderWithStore(<WikiGraph />, testStore({ api: graphApi(graph()) }));
    await screen.findByRole("heading", { name: "Whole-wiki graph" });
    const targets = container.querySelectorAll(`svg g circle.${styles.hit}`);
    expect(targets).toHaveLength(3);
    targets.forEach((target) => expect(target.getAttribute("r")).toBe("20"));
  });

  it("shows the error when the graph cannot load", async () => {
    const failure = { code: "wiki_unreachable", message: "global is offline" };
    renderWithStore(<WikiGraph />, testStore({ api: fakeApi({ wikiGraph: vi.fn(async () => Promise.reject(failure)) }) }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Couldn't load the graph");
    expect(screen.getByText("global is offline")).toBeInTheDocument();
  });
});

describe("WikiGraph drawing bounds", () => {
  /** The widest label per character the test allows: a generous bound for the 11px label font. */
  const LABEL_CHAR_WIDTH = 7;
  const HIT_RADIUS = 20;
  const NODE_RADIUS = 8;

  it("keeps every node's hit area and label inside the 800x600 viewBox", async () => {
    const titles = Array.from({ length: 12 }, (_, index) => node(`wp-${index + 1}`, `Release notes for the quarterly platform review ${index + 1}`));
    renderWithStore(<WikiGraph />, testStore({ api: graphApi(graph({ nodes: titles })) }));
    await screen.findByRole("heading", { name: "Whole-wiki graph" });
    const svg = document.querySelector(`svg.${styles.svg}`);
    const [, , width = 0, height = 0] = (svg?.getAttribute("viewBox") ?? "").split(" ").map(Number);
    const placed = Array.from(document.querySelectorAll("g[data-kind]"));
    expect(placed).toHaveLength(titles.length);
    const centerX = (element: Element): number => Number(element.querySelector("circle")?.getAttribute("cx"));
    expect(placed.some((element) => centerX(element) > width / 2)).toBe(true);
    for (const element of placed) {
      const center = element.querySelector("circle");
      const x = Number(center?.getAttribute("cx"));
      const y = Number(center?.getAttribute("cy"));
      const label = element.querySelector("text");
      const labelWidth = (label?.textContent ?? "").length * LABEL_CHAR_WIDTH;
      const labelStart = label?.getAttribute("text-anchor") === "end" ? x - NODE_RADIUS - 4 - labelWidth : x + NODE_RADIUS + 4;
      expect(x - HIT_RADIUS).toBeGreaterThanOrEqual(0);
      expect(x + HIT_RADIUS).toBeLessThanOrEqual(width);
      expect(y - HIT_RADIUS).toBeGreaterThanOrEqual(0);
      expect(y + HIT_RADIUS).toBeLessThanOrEqual(height);
      expect(labelStart).toBeGreaterThanOrEqual(0);
      expect(labelStart + labelWidth).toBeLessThanOrEqual(width);
    }
  });
});
