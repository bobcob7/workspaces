import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import mermaid from "mermaid";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { MermaidDiagram, maxMermaidSource, svgDataUri } from "./MermaidDiagram";
import styles from "./MermaidDiagram.module.css";

vi.mock("mermaid", () => ({
  default: {
    initialize: vi.fn(),
    render: vi.fn(async () => ({ svg: "<svg>ok</svg>" })),
  },
}));

const decode = (dataUri: string): string => {
  const [, base64 = ""] = dataUri.split(",");
  return new TextDecoder().decode(Uint8Array.from(atob(base64), (char) => char.charCodeAt(0)));
};

describe("MermaidDiagram", () => {
  beforeEach(() => {
    vi.mocked(mermaid.initialize).mockClear();
    vi.mocked(mermaid.render).mockClear();
    vi.mocked(mermaid.render).mockResolvedValue({ svg: "<svg>ok</svg>" } as never);
  });

  it("draws the diagram as an SVG image", async () => {
    render(<MermaidDiagram code="flowchart LR" />);
    const image = await screen.findByRole("img", { name: /^Diagram/ });
    expect(image.getAttribute("src")?.startsWith("data:image/svg+xml;base64,")).toBe(true);
    expect(decode(image.getAttribute("src") ?? "")).toBe("<svg>ok</svg>");
  });

  it("sizes the image to the SVG's viewBox", async () => {
    vi.mocked(mermaid.render).mockResolvedValueOnce({ svg: '<svg viewBox="0 0 320 180"><g/></svg>' } as never);
    render(<MermaidDiagram code="flowchart LR" />);
    const image = await screen.findByRole("img", { name: /^Diagram/ });
    expect(image.style.width).toBe("320px");
    expect(image.style.height).toBe("180px");
  });

  it("leaves the size to the SVG when it has no viewBox", async () => {
    render(<MermaidDiagram code="flowchart LR" />);
    const image = await screen.findByRole("img", { name: /^Diagram/ });
    expect(image.style.width).toBe("");
    expect(image.style.height).toBe("");
  });

  it("draws the image in a box that scrolls sideways", async () => {
    render(<MermaidDiagram code="flowchart LR" />);
    const image = await screen.findByRole("img", { name: /^Diagram/ });
    expect(image.parentElement).toHaveClass(styles.frame ?? "");
  });

  it("initializes mermaid in strict mode with HTML labels off", async () => {
    render(<MermaidDiagram code="flowchart LR" />);
    await screen.findByRole("img", { name: /^Diagram/ });
    expect(mermaid.initialize).toHaveBeenCalledWith(
      expect.objectContaining({ securityLevel: "strict", startOnLoad: false, flowchart: { htmlLabels: false } }),
    );
  });

  it("shows the source and the message when drawing fails", async () => {
    vi.mocked(mermaid.render).mockRejectedValueOnce(new Error("Parse error on line 1"));
    const { container } = render(<MermaidDiagram code="flowchrt LR" />);
    expect(await screen.findByRole("alert")).toHaveTextContent("Parse error on line 1");
    expect(container.querySelector("pre")).toHaveTextContent("flowchrt LR");
  });

  it("shows a diagram over the size limit as code, without drawing it", () => {
    const code = "x".repeat(maxMermaidSource + 1);
    const { container } = render(<MermaidDiagram code={code} />);
    expect(container.querySelector("pre")?.textContent).toBe(code);
    expect(mermaid.render).not.toHaveBeenCalled();
  });

  it("draws a diagram at exactly the size limit", async () => {
    render(<MermaidDiagram code={"x".repeat(maxMermaidSource)} />);
    expect(await screen.findByRole("img", { name: /^Diagram/ })).toBeInTheDocument();
  });
});

describe("svgDataUri", () => {
  it("encodes non-ASCII text so it decodes to the same SVG", () => {
    expect(decode(svgDataUri("<svg>café → ok</svg>"))).toBe("<svg>café → ok</svg>");
  });

  describe("theme and text alternative", () => {
    afterEach(() => {
      delete document.documentElement.dataset.theme;
    });

    it("draws with the dark Mermaid theme when the app is dark", async () => {
      document.documentElement.dataset.theme = "dark";
      render(<MermaidDiagram code="flowchart LR" />);
      await screen.findByRole("img", { name: /^Diagram/ });
      expect(mermaid.initialize).toHaveBeenLastCalledWith(expect.objectContaining({ theme: "dark" }));
    });

    it("redraws with the matching theme when the app theme changes", async () => {
      document.documentElement.dataset.theme = "light";
      render(<MermaidDiagram code="flowchart LR" />);
      await screen.findByRole("img", { name: /^Diagram/ });
      expect(mermaid.initialize).toHaveBeenLastCalledWith(expect.objectContaining({ theme: "default" }));
      document.documentElement.dataset.theme = "dark";
      await waitFor(() => expect(mermaid.initialize).toHaveBeenLastCalledWith(expect.objectContaining({ theme: "dark" })));
      await waitFor(() => expect(mermaid.render).toHaveBeenCalledTimes(2));
    });

    it("names the diagram by its first line and keeps the source behind Show source", async () => {
      render(<MermaidDiagram code={"flowchart LR\n  A --> B"} />);
      const image = await screen.findByRole("img", { name: "Diagram: flowchart LR" });
      expect(image).toBeInTheDocument();
      expect(screen.getByText("flowchart LR", { selector: "figcaption" })).toBeInTheDocument();
      fireEvent.click(screen.getByRole("button", { name: "Show source" }));
      expect(screen.getByText(/A --> B/)).toBeInTheDocument();
    });
  });
});
