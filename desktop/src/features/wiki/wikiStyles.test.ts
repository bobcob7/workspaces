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

const pixelsOf = (declarations: Readonly<Record<string, string>>, property: string): number => {
  const value = declarations[property];
  return value === undefined ? Number.NaN : Number.parseFloat(value);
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
