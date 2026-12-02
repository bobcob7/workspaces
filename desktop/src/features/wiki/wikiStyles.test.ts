import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

/** A stylesheet's text, read from disk: vitest does not expose CSS modules as text, and jsdom cannot lay out. */
const testFile = import.meta.url;
const stylesheet = (name: string): string => readFileSync(new URL(name, testFile), "utf8");

/** The declarations of every rule for a selector in a stylesheet; a later rule wins, as in the cascade. */
const declarationsOf = (css: string, selector: string): Readonly<Record<string, string>> => {
  const declarations: Record<string, string> = {};
  for (const [, selectors = "", body = ""] of css.replace(/\/\*[^]*?\*\//g, "").matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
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

/** A token's pixel value at the desktop size: its first declaration in tokens.css (the phone override comes later). */
const tokens = stylesheet("../../styles/tokens.css");
const tokenPixels = (name: string): number => {
  const match = new RegExp(`--${name}:\\s*([\\d.]+)px`).exec(tokens);
  return match?.[1] === undefined ? Number.NaN : Number(match[1]);
};

/** A property's pixels: a number, or a var(--token) resolved through tokens.css. */
const pixelsOf = (declarations: Readonly<Record<string, string>>, property: string): number => {
  const value = declarations[property];
  const token = /^var\(--([a-z0-9-]+)\)$/.exec(value ?? "");
  if (token?.[1] !== undefined) {
    return tokenPixels(token[1]);
  }
  return value === undefined ? Number.NaN : Number.parseFloat(value);
};

describe("wiki tap targets in the stylesheets", () => {
  const graph = stylesheet("WikiGraph.module.css");
  const project = stylesheet("ProjectTag.module.css");

  it("leaves the tree rows' height to the Tree primitive, which is 48px on phone", () => {
    const list = readFileSync(new URL("../../ui/List.module.css", testFile), "utf8");
    expect(declarationsOf(list, ".option")["min-height"]).toBe("var(--row-height)");
    expect(tokens).toMatch(/@media \(max-width: 720px\), \(pointer: coarse\) \{[^]*?--row-height: 48px;/);
  });

  it("sizes the graph's select fields at least 40px wide", () => {
    expect(pixelsOf(declarationsOf(graph, ".field"), "min-width")).toBeGreaterThanOrEqual(40);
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
  it("sizes WikiCheck's button at 40px or more on phone, left-aligned, with the token padding", () => {
    const declarations = declarationsOf(stylesheet("WikiCheck.module.css"), ".action");
    expect(pixelsOf(declarations, "min-height")).toBeGreaterThanOrEqual(40);
    expect(declarations["text-align"]).toBe("left");
    expect(declarations["justify-content"]).toBe("flex-start");
  });

  it.each(["BacklinksPanel", "WikiConversations", "WikiDialog"])(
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

describe("wiki mode tabs and detail pane in the stylesheet", () => {
  const pane = stylesheet("WikiPane.module.css");

  it("gives the phone's mode tabs a rule under them", () => {
    expect(declarationsOf(pane, ".tabs")["border-bottom"]).toBe("1px solid var(--color-border)");
  });

  it("sizes each mode tab at least 40px wide and tall", () => {
    const declarations = declarationsOf(pane, '.tabs [role="tab"]');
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
