import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

/** A stylesheet's text, read from disk: vitest does not expose CSS modules as text, and jsdom cannot lay out. */
const testFile = import.meta.url;
const stylesheet = (name: string): string => readFileSync(new URL(name, testFile), "utf8");

/** The declarations of every rule for a selector in a stylesheet; a later rule wins, as in the cascade. */
const declarationsOf = (css: string, selector: string): Readonly<Record<string, string>> => {
  const declarations: Record<string, string> = {};
  for (const [, selectors = "", body = ""] of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
    if (!selectors.split(",").map((item) => item.trim()).includes(selector)) {
      continue;
    }
    for (const declaration of body.split(";")) {
      const [property, value] = declaration.split(":").map((part) => part.trim());
      if (property !== undefined && property !== "" && value !== undefined) {
        declarations[property] = value;
      }
    }
  }
  return declarations;
};

/** A design token's base value: the first definition in tokens.css, before any phone or touch override. */
const tokenValue = (name: string): string => {
  const tokens = readFileSync(new URL("../../styles/tokens.css", testFile), "utf8");
  return new RegExp(`${name}:\\s*([^;]+);`).exec(tokens)?.[1] ?? "";
};

const pixelsOf = (declarations: Readonly<Record<string, string>>, property: string): number => {
  const value = declarations[property];
  if (value === undefined) {
    return Number.NaN;
  }
  const token = /^var\((--[\w-]+)\)$/.exec(value);
  return Number.parseFloat(token?.[1] === undefined ? value : tokenValue(token[1]));
};

describe("wiki tap targets in the stylesheets", () => {
  const tree = stylesheet("WikiTree.module.css");
  const graph = stylesheet("WikiGraph.module.css");
  const project = stylesheet("ProjectTag.module.css");

  it.each([".toggle", ".folder"])("sizes the tree's %s at least 40px wide and tall", (selector) => {
    const declarations = declarationsOf(tree, selector);
    expect(pixelsOf(declarations, "min-width")).toBeGreaterThanOrEqual(40);
    expect(pixelsOf(declarations, "min-height")).toBeGreaterThanOrEqual(40);
  });

  it("sizes the graph's depth select at least 40px wide and tall", () => {
    const declarations = declarationsOf(graph, ".select");
    expect(pixelsOf(declarations, "min-width")).toBeGreaterThanOrEqual(40);
    expect(pixelsOf(declarations, "min-height")).toBeGreaterThanOrEqual(40);
  });

  it("sizes the project name input at least 40px high", () => {
    expect(pixelsOf(declarationsOf(project, ".projectName input"), "min-height")).toBeGreaterThanOrEqual(40);
  });
});

describe("wiki graph legibility in the stylesheet", () => {
  const graph = stylesheet("WikiGraph.module.css");

  it("draws labels at least 11px", () => {
    expect(pixelsOf(declarationsOf(graph, ".label"), "font-size")).toBeGreaterThanOrEqual(11);
  });

  it("gives each node a transparent hit area", () => {
    expect(declarationsOf(graph, ".hit").fill).toBe("transparent");
  });

  it("scrolls the drawing in its own container", () => {
    expect(declarationsOf(graph, ".viewport").overflow).toBe("auto");
  });
});

describe("wiki diagram sizing in the stylesheet", () => {
  it("scrolls a wide diagram inside its own box", () => {
    expect(declarationsOf(stylesheet("MermaidDiagram.module.css"), ".frame")["overflow-x"]).toBe("auto");
  });
});

describe("wiki link buttons on the phone", () => {
  it.each(["BacklinksPanel", "WikiCheck", "WikiConversations", "WikiDialog"])(
    "sizes %s's button at least 40px high, with its text left-aligned and the shared padding",
    (name) => {
      const declarations = declarationsOf(stylesheet(`${name}.module.css`), ".action");
      expect(pixelsOf(declarations, "min-height")).toBeGreaterThanOrEqual(40);
      expect(declarations["text-align"]).toBe("left");
      expect(declarations["justify-content"]).toBe("flex-start");
      expect(["0 8px", "0 var(--space-2)"]).toContain(declarations.padding);
    },
  );
});

describe("wiki mode switcher and detail pane in the stylesheet", () => {
  const pane = stylesheet("WikiPane.module.css");

  it("wraps the mode switcher instead of scrolling it sideways", () => {
    expect(declarationsOf(pane, ".switcher")["flex-wrap"]).toBe("wrap");
  });

  it("sizes each mode button at least 40px wide and tall", () => {
    const declarations = declarationsOf(pane, ".modeButton");
    expect(pixelsOf(declarations, "min-width")).toBeGreaterThanOrEqual(40);
    expect(pixelsOf(declarations, "min-height")).toBeGreaterThanOrEqual(40);
  });

  it("scrolls the detail pane in its own container", () => {
    const declarations = declarationsOf(pane, ".pane");
    expect(declarations["overflow-y"]).toBe("auto");
    expect(declarations["min-height"]).toBe("0");
  });
});

describe("wiki tag pills in the stylesheet", () => {
  it("gives a tag pill the same height as the scope chip", () => {
    const page = stylesheet("WikiPageView.module.css");
    expect(declarationsOf(page, ".tag").height).toBe("24px");
    expect(declarationsOf(page, ".scope").height).toBe("24px");
  });
});
