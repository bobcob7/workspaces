import { afterEach, describe, expect, it } from "vitest";
import { hasOpenOverlay } from "./openOverlay";

const mount = (
  role: string,
  attrs: Record<string, string> = {},
  parentStyle = "",
  parentAttrs: Record<string, string> = {},
): HTMLElement => {
  const parent = document.createElement("div");
  parent.setAttribute("style", parentStyle);
  for (const [name, value] of Object.entries(parentAttrs)) {
    parent.setAttribute(name, value);
  }
  const el = document.createElement("div");
  el.setAttribute("role", role);
  for (const [name, value] of Object.entries(attrs)) {
    el.setAttribute(name, value);
  }
  parent.append(el);
  document.body.append(parent);
  return parent;
};

afterEach(() => {
  document.body.replaceChildren();
});

describe("hasOpenOverlay", () => {
  it("is false with nothing mounted", () => {
    expect(hasOpenOverlay()).toBe(false);
  });

  it("counts an open dialog and an open menu", () => {
    mount("dialog");
    expect(hasOpenOverlay()).toBe(true);
    document.body.replaceChildren();
    mount("menu");
    expect(hasOpenOverlay()).toBe(true);
  });

  it("ignores a hidden docked drawer (visibility: hidden)", () => {
    mount("dialog", { style: "visibility: hidden" });
    expect(hasOpenOverlay()).toBe(false);
  });

  it("ignores one inside a visibility: hidden parent", () => {
    mount("dialog", {}, "visibility: hidden");
    expect(hasOpenOverlay()).toBe(false);
  });

  it("ignores display: none and aria-hidden", () => {
    mount("dialog", { style: "display: none" });
    mount("menu", {}, "display: none");
    mount("dialog", { "aria-hidden": "true" });
    expect(hasOpenOverlay()).toBe(false);
  });

  it("ignores an open dialog inside an aria-hidden ancestor", () => {
    mount("dialog", {}, "", { "aria-hidden": "true" });
    expect(hasOpenOverlay()).toBe(false);
  });

  it("still counts an open one next to a hidden one", () => {
    mount("dialog", { style: "visibility: hidden" });
    mount("dialog");
    expect(hasOpenOverlay()).toBe(true);
  });
});
